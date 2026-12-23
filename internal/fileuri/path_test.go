package fileuri

import (
	"net/url"
	"path/filepath"
	"runtime"
	"testing"
)

// FromPath uses the native filepath model, not a caller-selected OS. The
// Windows branch is executed only by Windows tests, not by host cross-compilation.
func TestFromPathWorkspaceAndDocument(t *testing.T) {
	workspace := "/fixture space % # café"
	want := "file:///fixture%20space%20%25%20%23%20caf%C3%A9"
	if runtime.GOOS == "windows" {
		workspace = `C:\fixture space % # café`
		want = "file:///C:/fixture%20space%20%25%20%23%20caf%C3%A9"
	}
	rootURI := FromPath(workspace)
	documentURI := FromPath(filepath.Join(workspace, "a #.go"))
	if rootURI != want || documentURI != want+"/a%20%23.go" {
		t.Fatalf("native URI encoding: root=%q document=%q", rootURI, documentURI)
	}
	key, err := RetainedRoot(workspace)
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := RetainedURIPath(rootURI)
	if err != nil || admitted != key {
		t.Fatalf("workspace canonical admission: key=%q admitted=%q err=%v", key, admitted, err)
	}
	relative, err := RetainedRelative(workspace, documentURI)
	if err != nil || relative != "a #.go" {
		t.Fatalf("document canonical admission: relative=%q err=%v", relative, err)
	}
}

func TestFromPath(t *testing.T) {
	cases := map[string]string{
		"/space % # café.go": "file:///space%20%25%20%23%20caf%C3%A9.go",
	}
	if runtime.GOOS == "windows" {
		cases = map[string]string{
			`C:\space % # café.go`:  "file:///C:/space%20%25%20%23%20caf%C3%A9.go",
			`D:\src\nested\main.go`: "file:///D:/src/nested/main.go",
			`C:/src/main.go`:        "file:///C:/src/main.go",
		}
	} else {
		cases[`/literal\name.go`] = "file:///literal%5Cname.go"
	}
	for path, want := range cases {
		if got := FromPath(path); got != want {
			t.Errorf("FromPath(%q) = %q; want %q", path, got, want)
		}
	}
	// The encoder must not promote an unqualified drive or network path into a
	// qualified local drive URI. Admission remains the caller's responsibility.
	for _, path := range []string{`C:relative.go`, `\\server\share\main.go`, "relative.go"} {
		want := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
		if got := FromPath(path); got != want {
			t.Errorf("nonlocal/unqualified path rewritten: %q => %q", path, got)
		}
	}
}
