// Command platformguard inventories platform-specific mechanisms in tracked Go source.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Shared detection data, not host-dependent implementation. These include the
// historical/reserved names recognized by Go's go/build filename rules.
var knownOS = words("aix android darwin dragonfly freebsd hurd illumos ios js linux nacl netbsd openbsd plan9 solaris wasip1 windows zos")
var knownArch = words("386 amd64 amd64p32 arm armbe arm64 arm64be loong64 mips mipsle mips64 mips64le mips64p32 mips64p32le ppc ppc64 ppc64le riscv riscv64 s390 s390x sparc sparc64 wasm")

func words(s string) map[string]bool {
	m := make(map[string]bool)
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

type finding struct {
	Path                    string
	Line, Column            int
	Category, Class, Detail string
}

func (f finding) String() string {
	return fmt.Sprintf("%s:%d:%d %s %s %s", f.Path, f.Line, f.Column, f.Category, f.Class, f.Detail)
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// Exit codes: 0 clean, 1 findings, 2 operational failure (possibly with findings).
// Explicit files replace discovery, are relative to root unless absolute, and
// must stay inside root. This permits testing untracked checker source.
func run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errOut, "platformguard: usage: platformguard ROOT [FILE.go ...]")
		return 2
	}
	root, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintln(errOut, "platformguard:", err)
		return 2
	}
	logicalRoot := root
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		fmt.Fprintln(errOut, "platformguard:", err)
		return 2
	}
	paths := args[1:]
	if len(paths) == 0 {
		// An explicit top-level root avoids silently scanning a Git subdirectory.
		cmd := exec.Command("git", "-C", root, "rev-parse", "--show-toplevel")
		top, e := cmd.Output()
		if e != nil {
			fmt.Fprintln(errOut, "platformguard: git root:", e)
			return 2
		}
		canonical, e := filepath.EvalSymlinks(strings.TrimSpace(string(top)))
		if e != nil || canonical != root {
			fmt.Fprintln(errOut, "platformguard: ROOT must be the Git worktree root")
			return 2
		}
		cmd = exec.Command("git", "-C", root, "ls-files", "-z")
		data, e := cmd.Output()
		if e != nil {
			fmt.Fprintln(errOut, "platformguard: git ls-files:", e)
			return 2
		}
		for _, p := range bytes.Split(data, []byte{0}) {
			if len(p) > 0 {
				paths = append(paths, string(p))
			}
		}
	}
	var findings []finding
	var errors []string
	seen := make(map[string]bool)
	for _, p := range paths {
		if filepath.Ext(p) != ".go" {
			continue
		}
		full := p
		if !filepath.IsAbs(full) {
			full = filepath.Join(root, p)
		} else if rel, e := filepath.Rel(logicalRoot, full); e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			full = filepath.Join(root, rel)
		}
		full = filepath.Clean(full)
		rel, e := filepath.Rel(root, full)
		if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			errors = append(errors, fmt.Sprintf("%s: path escapes ROOT", p))
			continue
		}
		if seen[rel] {
			continue
		}
		seen[rel] = true
		display := filepath.ToSlash(rel)
		// Refuse symlinks rather than following tracked pointers outside the inventory.
		info, e := os.Lstat(full)
		if e != nil {
			errors = append(errors, fmt.Sprintf("%s: %v", display, e))
			continue
		}
		resolved, e := filepath.EvalSymlinks(full)
		if e != nil || !info.Mode().IsRegular() || resolved != full {
			errors = append(errors, display+": not a regular, symlink-free source path")
			continue
		}
		src, e := os.ReadFile(full)
		if e != nil {
			errors = append(errors, fmt.Sprintf("%s: %v", display, e))
			continue
		}
		fs, es := inspect(display, src)
		findings = append(findings, fs...)
		errors = append(errors, es...)
	}
	sort.Slice(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		if a.Category != b.Category {
			return a.Category < b.Category
		}
		return a.Detail < b.Detail
	})
	for _, f := range findings {
		if _, e := fmt.Fprintln(out, f.String()); e != nil {
			errors = append(errors, "write findings: "+e.Error())
			break
		}
	}
	sort.Strings(errors)
	for _, e := range errors {
		fmt.Fprintln(errOut, "platformguard:", e)
	}
	if len(errors) > 0 {
		return 2
	}
	if len(findings) > 0 {
		return 1
	}
	return 0
}

func inspect(path string, src []byte) ([]finding, []string) {
	var findings []finding
	var errors []string
	class := "production"
	if strings.HasSuffix(path, "_test.go") {
		class = "test-review"
	}
	fset := token.NewFileSet()
	add := func(pos token.Pos, category, detail string) {
		line, column := 1, 1
		if pos.IsValid() {
			p := fset.PositionFor(pos, false)
			line, column = p.Line, p.Column
		}
		findings = append(findings, finding{path, line, column, category, class, detail})
	}
	// go/build examines the name before its first dot, not merely the final .go.
	base, _, _ := strings.Cut(filepath.Base(path), ".")
	base = strings.TrimSuffix(base, "_test")
	// The first component must precede an underscore: linux.go is not a suffix.
	if i := strings.IndexByte(base, '_'); i >= 0 {
		parts := strings.Split(base[i+1:], "_")
		last := parts[len(parts)-1]
		if knownArch[last] {
			add(token.NoPos, "filename-goarch", last)
			if len(parts) > 1 && knownOS[parts[len(parts)-2]] {
				add(token.NoPos, "filename-goos", parts[len(parts)-2])
			}
		} else if knownOS[last] {
			add(token.NoPos, "filename-goos", last)
		}
	}
	// Object resolution is deliberately enabled: unresolved identifiers can bind
	// to imports, whereas local declarations (including shadowing) have Obj set.
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments|parser.AllErrors)
	if err != nil {
		errors = append(errors, path+": parse: "+err.Error())
	}
	if file == nil {
		return findings, errors
	}
	modern := 0
	for _, group := range file.Comments {
		for _, comment := range group.List {
			text := comment.Text
			kind := ""
			if constraint.IsGoBuild(text) {
				kind = "go:build"
			} else if constraint.IsPlusBuild(text) {
				kind = "+build"
			}
			if kind == "" {
				continue
			}
			position := fset.PositionFor(comment.Pos(), false)
			bad := func(message string) {
				errors = append(errors, fmt.Sprintf("%s:%d:%d constraint: %s", path, position.Line, position.Column, message))
			}
			if comment.Pos() > file.Package {
				bad("build directive after package clause")
			}
			if kind == "go:build" {
				modern++
				if modern > 1 {
					bad("multiple //go:build directives")
				}
			}
			expr, e := constraint.Parse(text)
			if e != nil {
				bad(e.Error())
				continue
			}
			// Legacy parsing deliberately turns invalid terms into the tag "ignore";
			// validate the original terms separately so malformed constraints fail closed.
			if kind == "+build" {
				for _, word := range strings.Fields(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(text, "//")), "+build"))) {
					for _, term := range strings.Split(word, ",") {
						term = strings.TrimPrefix(term, "!")
						if !validTag(term) {
							bad("invalid legacy build term")
							break
						}
					}
				}
			}
			tags := make(map[string]bool)
			visitTags(expr, func(tag string) {
				if knownOS[tag] || knownArch[tag] || tag == "unix" || tag == "cgo" {
					tags[tag] = true
				}
			})
			var names []string
			for tag := range tags {
				names = append(names, tag)
			}
			sort.Strings(names)
			if len(names) > 0 {
				add(comment.Pos(), "build-constraint", kind+": "+strings.Join(names, ","))
			}
		}
	}
	aliases := make(map[string]bool)
	dot := false
	for _, imp := range file.Imports {
		name, e := strconv.Unquote(imp.Path.Value)
		if e != nil {
			errors = append(errors, path+": invalid import literal")
			continue
		}
		switch {
		case name == "golang.org/x/sys/unix" || strings.HasPrefix(name, "golang.org/x/sys/unix/"):
			add(imp.Path.Pos(), "import-xsys-unix", name)
		case name == "golang.org/x/sys/windows" || strings.HasPrefix(name, "golang.org/x/sys/windows/"):
			add(imp.Path.Pos(), "import-xsys-windows", name)
		case name == "golang.org/x/sys/plan9" || strings.HasPrefix(name, "golang.org/x/sys/plan9/"):
			add(imp.Path.Pos(), "import-xsys-plan9", name)
		case name == "syscall/js":
			add(imp.Path.Pos(), "import-syscall-js", name)
		case name == "C" || name == "runtime/cgo":
			add(imp.Path.Pos(), "import-cgo", name)
		}
		if name == "runtime" {
			alias := "runtime"
			if imp.Name != nil {
				alias = imp.Name.Name
			}
			if alias == "." {
				dot = true
			} else if alias != "_" {
				aliases[alias] = true
			}
		}
	}
	// Dot imports require reference binding: a keyed struct field called GOOS
	// is not a use of runtime.GOOS, but a map key can be. A synthetic importer
	// supplies only the two runtime constants, without loading any dependencies.
	uses := make(map[*ast.Ident]types.Object)
	var runtimePackage *types.Package
	if dot && err == nil {
		runtimePackage = types.NewPackage("runtime", "runtime")
		for _, name := range []string{"GOOS", "GOARCH"} {
			runtimePackage.Scope().Insert(types.NewConst(token.NoPos, runtimePackage, name, types.Typ[types.String], constant.MakeString("")))
		}
		runtimePackage.MarkComplete()
		config := types.Config{Importer: bindingImporter{runtimePackage}, Error: func(error) {}}
		// This is name binding, not package type validation. Other imports are
		// intentionally opaque; syntax errors have already failed closed above.
		_, _ = config.Check("platformguard/input", fset, []*ast.File{file}, &types.Info{Uses: uses})
	}
	nonRefs := map[*ast.Ident]bool{file.Name: true}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			nonRefs[n.Sel] = true
		case *ast.Field:
			for _, name := range n.Names {
				nonRefs[name] = true
			}
		case *ast.ImportSpec:
			if n.Name != nil {
				nonRefs[n.Name] = true
			}
		}
		return true
	})
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := n.X.(*ast.Ident); ok && id.Obj == nil && aliases[id.Name] && (n.Sel.Name == "GOOS" || n.Sel.Name == "GOARCH") {
				add(n.Pos(), "runtime-"+strings.ToLower(n.Sel.Name), "runtime."+n.Sel.Name)
			}
		case *ast.Ident:
			if dot && runtimePackage != nil && !nonRefs[n] && n.Obj == nil && (n.Name == "GOOS" || n.Name == "GOARCH") {
				object := uses[n]
				if object == nil {
					pos := fset.PositionFor(n.Pos(), false)
					errors = append(errors, fmt.Sprintf("%s:%d:%d unresolved dot-runtime reference/key %s (dependencies are not loaded)", path, pos.Line, pos.Column, n.Name))
				} else if object.Pkg() == runtimePackage {
					add(n.Pos(), "runtime-"+strings.ToLower(n.Name), "runtime."+n.Name)
				}
			}
		}
		return true
	})
	return findings, errors
}

type bindingImporter struct{ runtime *types.Package }

func (b bindingImporter) Import(path string) (*types.Package, error) {
	if path == "runtime" {
		return b.runtime, nil
	}
	p := types.NewPackage(path, filepath.Base(path))
	p.MarkComplete()
	return p, nil
}

func validTag(tag string) bool {
	if tag == "" {
		return false
	}
	for _, c := range tag {
		if !(unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '.') {
			return false
		}
	}
	return true
}
func visitTags(expr constraint.Expr, f func(string)) {
	switch x := expr.(type) {
	case *constraint.TagExpr:
		f(x.Tag)
	case *constraint.NotExpr:
		visitTags(x.X, f)
	case *constraint.AndExpr:
		visitTags(x.X, f)
		visitTags(x.Y, f)
	case *constraint.OrExpr:
		visitTags(x.X, f)
		visitTags(x.Y, f)
	}
}
