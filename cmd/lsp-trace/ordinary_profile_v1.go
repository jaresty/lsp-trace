//go:build darwin || linux

package main

import (
	"errors"
	"github.com/BurntSushi/toml"
	"io"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/scopejob"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Private effect seams permit tests to count parsing/copy/concatenation without
// a provider, process or replacement preparation authority.
type ordinaryProfileEffectsV1 struct {
	parse func([]byte) (profileFile, error)
	clone func([]string) []string
	join  func(string, string) string
}

func ordinaryProfileErrorV1() error { return errors.New("ordinary profile preparation refused") }
func loadOrdinaryProfileV1(workspace string, account *managedprocess.OrdinaryLinuxPreparationV1, ambient func() []string) (resolvedProfile, []string, error) {
	return loadOrdinaryProfileEffectsV1(workspace, account, ambient, ordinaryProfileEffectsV1{parse: parseOrdinaryProfileV1, clone: func(s []string) []string { return append([]string(nil), s...) }, join: func(k, v string) string { return k + "=" + v }})
}
func loadOrdinaryProfileEffectsV1(workspace string, account *managedprocess.OrdinaryLinuxPreparationV1, ambient func() []string, fx ordinaryProfileEffectsV1) (resolvedProfile, []string, error) {
	bad := func() (resolvedProfile, []string, error) { return resolvedProfile{}, nil, ordinaryProfileErrorV1() }
	// One ambient acquisition and up to 256 scalar length checks are prepaid.
	// os.Environ is an operation, not a physical allocation bound. No Getenv or
	// LookupEnv is used later; configuration selection and substitutions share it.
	if ambient == nil || !account.ReserveH(1+256) {
		return bad()
	}
	snapshot := ambient()
	if len(snapshot) > 256 {
		return bad()
	}
	bytes := uint64(0)
	for _, s := range snapshot {
		if len(s) > 8192 {
			return bad()
		}
		bytes += uint64(len(s))
	}
	// Four input passes: NUL scan, delimiter scan, map-key hashing and the
	// later snapshot-only PATH lookup scan.
	if !account.ReserveH(4*bytes + 4*uint64(len(snapshot))) {
		return bad()
	}
	env := make(map[string]string, len(snapshot))
	for _, s := range snapshot {
		if strings.IndexByte(s, 0) >= 0 {
			return bad()
		}
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return bad()
		}
		if _, seen := env[k]; !seen {
			env[k] = v
		}
	}
	home := env["XDG_CONFIG_HOME"]
	if home == "" {
		home = env["HOME"]
		if home != "" {
			if len(home) > 4096-len("/.config") || !account.ReserveH(uint64(len(home)+len("/.config"))) {
				return bad()
			}
			home += "/.config"
		}
	}
	if len(workspace) > 4096 || len(home) > 4096 || !account.ReserveH(2*uint64(len(workspace)+len(home))+64) {
		return bad()
	}
	paths := []string{}
	if home != "" {
		paths = append(paths, filepath.Join(home, "lsp-trace", "config.toml"))
	}
	paths = append(paths, filepath.Join(workspace, ".lsp-trace.toml"))
	limit, ok := account.ReserveProfileReadV1()
	if !ok || limit > uint64(^uint64(0)>>1) {
		return bad()
	}
	var trusted serverProfile
	found := false
	for _, path := range paths {
		if len(path) > 4096 {
			return bad()
		}
		f, exists, e := readOrdinaryProfileV1(path, int64(limit), fx.parse)
		if e != nil {
			return bad()
		}
		if !exists {
			continue
		}
		// Association validation/sorting is separately funded from actual bounded
		// metadata before calling the legacy validator. No unknown-key sorting.
		n := uint64(len(f.FileAssociations))
		if n != 0 && n > (^uint64(0)-n)/n {
			return bad()
		}
		cost := n*n + n
		for k, v := range f.FileAssociations {
			add := 4 * uint64(len(k)+len(v))
			if add > ^uint64(0)-cost {
				return bad()
			}
			cost += add
		}
		if !account.ReserveH(cost) {
			return bad()
		}
		if _, e = scopejob.FreezeSelection([]string{"go"}, f.FileAssociations); e != nil {
			return bad()
		}
		for _, p := range f.Profiles {
			if !ordinaryProfileShapeV1(p) {
				return bad()
			}
		}
		if p, yes := f.Profiles["gopls"]; yes {
			if path == paths[len(paths)-1] {
				if p.Command != nil || p.Args != nil || p.Environment != nil || p.LanguageIDs != nil && (len(*p.LanguageIDs) != 1 || (*p.LanguageIDs)[0] != "go") {
					return bad()
				}
				continue // classification only; never merge workspace launch authority
			}
			if p.Command == nil || !filepath.IsAbs(*p.Command) || p.Environment != nil && len(*p.Environment) != 0 || p.LanguageIDs != nil && (len(*p.LanguageIDs) != 1 || (*p.LanguageIDs)[0] != "go") {
				return bad()
			}
			trusted = p
			found = true
		}
	}
	if !found {
		return bad()
	}
	resolved, e := resolveOrdinaryProfileV1(trusted, env, len(snapshot), account, fx)
	if e != nil {
		return bad()
	}
	// Prepay PATH splitting, candidate joins and bounded executable checks from
	// this snapshot, before the construction helper performs them. Absolute paths
	// do not consult ambient PATH. The descriptor concatenation is also prepaid.
	command := resolved.Command
	if command == "" {
		command = "gopls"
	}
	pathCost := uint64(2*len(command) + 4)
	if !strings.ContainsRune(command, '/') {
		path := env["PATH"]
		n := strings.Count(path, string(os.PathListSeparator)) + 1
		if len(path) > 8192 || n > 256 {
			return bad()
		}
		pathCost = uint64(2*(len(path)+n*(len(command)+3)) + 4*n)
	} else if !filepath.IsAbs(command) {
		// Prepay the bounded syscall cwd query and absolute normalization.
		// Do not use os.Getwd's longer-path fallback for this ordinary route.
		pathCost += uint64(2*(4096+len(command)) + 4)
	}
	if !account.ReserveH(pathCost + uint64(len(snapshot)+len(resolved.Environment))) {
		return bad()
	}
	return resolved, snapshot, nil
}
func readOrdinaryProfileV1(path string, limit int64, parse func([]byte) (profileFile, error)) (profileFile, bool, error) {
	bad := func() (profileFile, bool, error) { return profileFile{}, false, ordinaryProfileErrorV1() }
	if limit <= 0 || limit == int64(^uint64(0)>>1) || parse == nil {
		return bad()
	}
	before, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return profileFile{}, false, nil
	}
	if e != nil || !before.Mode().IsRegular() {
		return bad()
	}
	fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return bad()
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return bad()
	}
	// Read the SAME descriptor with a prepaid sentinel byte; never reopen the path
	// for parsing. Growth past the stat size cannot evade this cap.
	data, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(data)) > limit {
		return bad()
	}
	after, e := f.Stat()
	if e != nil || !after.Mode().IsRegular() || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return bad()
	}
	parsed, e := parse(data)
	return parsed, true, e
}
func parseOrdinaryProfileV1(data []byte) (profileFile, error) {
	var p profileFile
	m, e := toml.Decode(string(data), &p)
	if e != nil {
		return p, e
	}
	if len(m.Undecoded()) != 0 {
		return profileFile{}, ordinaryProfileErrorV1()
	}
	return p, nil
}
func ordinaryProfileShapeV1(p serverProfile) bool {
	if p.Command != nil && (len(*p.Command) > 4096 || strings.IndexByte(*p.Command, 0) >= 0) {
		return false
	}
	for _, x := range []struct {
		v    *[]string
		n, b int
	}{{p.Args, 128, 4096}, {p.Environment, 256, 8192}, {p.LanguageIDs, 16, 64}} {
		if x.v == nil {
			continue
		}
		if len(*x.v) > x.n {
			return false
		}
		for _, s := range *x.v {
			if len(s) > x.b || strings.IndexByte(s, 0) >= 0 {
				return false
			}
		}
	}
	return true
}
func resolveOrdinaryProfileV1(p serverProfile, env map[string]string, ambientCount int, a *managedprocess.OrdinaryLinuxPreparationV1, fx ordinaryProfileEffectsV1) (resolvedProfile, error) {
	bad := func() (resolvedProfile, error) { return resolvedProfile{}, ordinaryProfileErrorV1() }
	if !ordinaryProfileShapeV1(p) {
		return bad()
	}
	var args, decls []string
	if p.Args != nil {
		args = *p.Args
	}
	if p.Environment != nil {
		decls = *p.Environment
	}
	if len(decls) > 256-ambientCount {
		return bad()
	}
	// File passes fund declaration scans; actual resolved value bytes are checked
	// from the funded snapshot BEFORE concatenation and debit their own two passes.
	keys, values := [256]string{}, [256]string{}
	seen := map[string]bool{}
	cost := uint64(4*(len(args)+len(decls)) + 256)
	for _, s := range args {
		cost += 2 * uint64(len(s))
	}
	for i, d := range decls {
		key, reference := d, d
		if l, r, ok := strings.Cut(d, "="); ok {
			key, reference = l, r
		}
		if !environmentName.MatchString(key) || seen[key] {
			return bad()
		}
		seen[key] = true
		variable := reference
		if m := exactEnvironmentReference.FindStringSubmatch(reference); len(m) == 2 {
			variable = m[1]
		} else if reference != key {
			return bad()
		}
		value, ok := env[variable]
		if !ok || len(key)+1 > 8192 || len(value) > 8192-len(key)-1 {
			return bad()
		}
		keys[i], values[i] = key, value
		cost += 2 * uint64(len(key)+1+len(value))
	}
	if p.LanguageIDs != nil {
		for _, s := range *p.LanguageIDs {
			cost += 4 * uint64(len(s))
		}
	}
	if !a.ReserveH(cost) {
		return bad()
	}
	out := resolvedProfile{Args: fx.clone(args), SecretEnvNames: map[string]struct{}{}}
	if p.Command != nil {
		out.Command = *p.Command
	}
	if p.LanguageIDs != nil && len(*p.LanguageIDs) > 0 {
		policy, e := scopejob.FreezeSelection(*p.LanguageIDs, nil)
		if e != nil {
			return bad()
		}
		out.LanguageID = policy.DefaultLanguage
		out.LanguageIDs = fx.clone(policy.LanguageIDs)
	}
	for i := range decls {
		out.Environment = append(out.Environment, fx.join(keys[i], values[i]))
		out.SecretEnvNames[keys[i]] = struct{}{}
	}
	return out, nil
}
func ordinaryLookPathV1(command string, snapshot []string) (string, error) {
	if len(command) > 4096 {
		return "", ordinaryProfileErrorV1()
	}
	if strings.ContainsRune(command, '/') {
		if !filepath.IsAbs(command) {
			cwd, e := syscall.Getwd()
			if e != nil || len(cwd) > 4096 || len(cwd)+1+len(command) > 4096 {
				return "", ordinaryProfileErrorV1()
			}
			command = filepath.Join(cwd, command)
		}
		return exec.LookPath(command)
	}
	path := ""
	for _, entry := range snapshot {
		if k, v, ok := strings.Cut(entry, "="); ok && k == "PATH" {
			path = v
			break
		}
	}
	if len(path) > 8192 || strings.Count(path, string(os.PathListSeparator)) >= 256 {
		return "", ordinaryProfileErrorV1()
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		if len(dir)+1+len(command) > 4096 {
			return "", ordinaryProfileErrorV1()
		}
		candidate := filepath.Join(dir, command)
		if !strings.ContainsRune(candidate, '/') {
			candidate = "./" + candidate
		}
		if result, e := exec.LookPath(candidate); e == nil {
			if !filepath.IsAbs(result) {
				return "", exec.ErrDot
			}
			return result, nil
		}
	}
	return "", exec.ErrNotFound
}
