package censussourceplan

import (
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/fileuri"
)

func TestSharedPathIdentityNativeAndRetainedRoots(t *testing.T) {
	native := t.TempDir()
	roots := []struct{ root, uri string }{
		{native, fileuri.FromPath(filepath.Join(native, "A.go"))},
		{"/controlled", "file:///controlled/A.go"},
		{`C:\controlled`, "file:///C:/controlled/A.go"},
		{"/", "file:///A.go"},
		{`C:\`, "file:///C:/A.go"},
	}
	accepted, rejected := 0, 0
	for _, tc := range roots {
		t.Run(tc.root, func(t *testing.T) {
			// Retained interpretation is independent of the native workspace gate.
			rel, err := fileuri.RetainedRelative(tc.root, tc.uri)
			if err != nil || rel != "A.go" {
				t.Fatalf("retained %q = %q, %v", tc.root, rel, err)
			}
			got, err := canonicalWorkspaceRelativePath(tc.root, tc.uri)
			nativeGate := filepath.IsAbs(tc.root) && filepath.Clean(tc.root) == tc.root
			if nativeGate {
				accepted++
				if err != nil || got != "A.go" {
					t.Fatalf("native root %q = %q, %v", tc.root, got, err)
				}
			} else {
				rejected++
				if !errors.Is(err, ErrInvalidIdentity) {
					t.Fatalf("foreign retained root passed native gate: %q %v", tc.root, err)
				}
			}
		})
	}
	if accepted == 0 || rejected == 0 {
		t.Fatalf("vacuous native/retained split: accepted=%d rejected=%d", accepted, rejected)
	}
	for _, root := range []string{"relative", native + string(filepath.Separator) + ".", "C:/controlled"} {
		if _, err := canonicalWorkspaceRelativePath(root, "file:///controlled/A.go"); !errors.Is(err, ErrInvalidIdentity) {
			t.Fatalf("noncanonical root admitted: %q", root)
		}
	}
}

func TestSharedPathIdentityStrictNamespace(t *testing.T) {
	workspace := t.TempDir()
	base := fileuri.FromPath(workspace)
	for _, name := range []string{"space #percent%?é.go", "dir/A.go", "dir/a.go", "colon/part:name.go"} {
		file := source(workspace, name)
		plan, err := Build([]censusacquisition.SourceFile{file}, workspace, 1)
		if err != nil || len(plan.Files) != 1 || plan.Files[0] != file {
			t.Fatalf("encoded path %q: %+v %v", name, plan, err)
		}
	}
	exactRoot := filepath.Join(workspace, "CaseRoot")
	wrongCaseURI := fileuri.FromPath(filepath.Join(workspace, "caseroot", "A.go"))
	if _, err := canonicalWorkspaceRelativePath(exactRoot, wrongCaseURI); !errors.Is(err, ErrInvalidIdentity) {
		t.Fatalf("workspace case mismatch admitted: %v", err)
	}
	invalid := []string{
		base, base + "/", base + "/../A.go", base + "/./A.go", base + "//A.go",
		base + "/%41.go", base + "/dir%2FA.go", base + "/A.go?", base + "/A.go?x=1", base + "/A.go#x",
		base + "/%00/A.go", base + "/%FF/A.go", base + "/dir%5CA.go",
		"file://host" + strings.TrimPrefix(base, "file://") + "/A.go",
		"file:relative", "https:///A.go", "file:////server/share/A.go", "file:///C:relative/A.go",
		fileuri.FromPath(workspace + "-sibling" + string(filepath.Separator) + "A.go"),
	}
	for _, uri := range invalid {
		if _, err := canonicalWorkspaceRelativePath(workspace, uri); !errors.Is(err, ErrInvalidIdentity) {
			t.Errorf("namespace admitted %q: %v", uri, err)
		}
	}
	// Native POSIX Clean alone admits backslashes, NUL and invalid UTF-8. They
	// are intentionally not retained roots, even when URI and root agree.
	for _, suffix := range []string{`\alias`, "\x00alias", "\xffalias"} {
		root := "/controlled" + suffix
		uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(root) + "/A.go"}).String()
		if _, err := canonicalWorkspaceRelativePath(root, uri); !errors.Is(err, ErrInvalidIdentity) {
			t.Errorf("invalid retained root admitted %q", root)
		}
	}
}

func TestSharedPathIdentityExactOrdering(t *testing.T) {
	workspace := t.TempDir()
	files := []censusacquisition.SourceFile{source(workspace, "a.go"), source(workspace, "Z.go"), source(workspace, "A.go")}
	before := append([]censusacquisition.SourceFile(nil), files...)
	plan, err := Build(files, workspace, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []censusacquisition.SourceFile{files[2], files[1], files[0]}
	if !reflect.DeepEqual(plan.Files, want) || !reflect.DeepEqual(files, before) {
		t.Fatalf("exact order/input mutation: %+v %+v", plan.Files, files)
	}
	ordered, err := NewOrderedIdentity(workspace, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range plan.Files {
		if err := ordered.Append(file); err != nil {
			t.Fatal(err)
		}
	}
	identity, err := ordered.Finish()
	if err != nil || identity != plan.Identity {
		t.Fatalf("ordered identity %q != %q: %v", identity, plan.Identity, err)
	}
	if err := ordered.Append(plan.Files[0]); !errors.Is(err, ErrInvalidIdentity) {
		t.Fatalf("closed builder: %v", err)
	}
	for _, pair := range [][]censusacquisition.SourceFile{{files[0], files[0]}, {files[0], files[2]}} {
		x, err := NewOrderedIdentity(workspace, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := x.Append(pair[0]); err != nil {
			t.Fatal(err)
		}
		if err := x.Append(pair[1]); !errors.Is(err, ErrDuplicateIdentity) {
			t.Fatalf("duplicate/unsorted append: %v", err)
		}
	}
	if _, err := Build([]censusacquisition.SourceFile{files[0], files[0]}, workspace, 1); !errors.Is(err, ErrDuplicateIdentity) {
		t.Fatalf("exact duplicate: %v", err)
	}
	mismatch := files[0]
	mismatch.Path = "A.go"
	if _, err := Build([]censusacquisition.SourceFile{mismatch}, workspace, 1); !errors.Is(err, ErrInvalidIdentity) {
		t.Fatalf("URI case mismatch: %v", err)
	}
	changed := append([]censusacquisition.SourceFile(nil), files...)
	changed[0] = source(workspace, "b.go")
	other, err := Build(changed, workspace, 1)
	if err != nil || other.Identity == plan.Identity {
		t.Fatalf("identity did not bind exact members: %v", err)
	}
	files[0].Path = "caller-mutated.go"
	plan.Files[0].Path = "output-mutated.go"
	if plan.Partitions[0].Members[0] != want[0] || plan.Partitions[2].Members[0] != want[2] {
		t.Fatal("output copies alias input or files")
	}
}
