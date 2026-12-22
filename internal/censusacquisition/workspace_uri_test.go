package censusacquisition

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/source"
)

func TestWorkspaceSourceFilesCanonicalLocalURI(t *testing.T) {
	workspace := t.TempDir()
	name := "space % # café.go"
	files := workspaceSourceFiles(workspace, []source.Record{{Name: name, Inclusion: source.Included}}, source.LanguageID)
	if len(files) != 1 {
		t.Fatalf("files: %+v", files)
	}
	uri := files[0].URI
	if !strings.Contains(uri, "space%20%25%20%23%20caf%C3%A9.go") {
		t.Fatalf("escaping lost: %s", uri)
	}
	rel, err := canonicalWorkspaceRelativePath(workspace, uri)
	if err != nil || rel != name {
		t.Fatalf("local URI roundtrip: %q %v (%s)", rel, err, uri)
	}
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Host != "" || parsed.Opaque != "" {
		t.Fatalf("not local: %s: %v", uri, err)
	}
	if runtime.GOOS == "windows" {
		if !strings.HasPrefix(uri, "file:///"+filepath.VolumeName(workspace)+"/") || strings.Contains(uri, "%5C") {
			t.Fatalf("drive URI: %s", uri)
		}
		for _, bad := range []string{"file://host/C:/source/a.go", "file:////host/share/a.go", "file:///C:relative.go", "file:///source/a.go"} {
			if _, err := canonicalWorkspaceRelativePath(workspace, bad); err == nil {
				t.Fatalf("invalid local drive URI admitted: %s", bad)
			}
		}
	}
	for _, bad := range []string{uri + "?q=1", uri + "#fragment", strings.Replace(uri, "file:///", "file://host/", 1)} {
		if _, err := canonicalWorkspaceRelativePath(workspace, bad); err == nil {
			t.Fatalf("nonlocal/noncanonical URI admitted: %s", bad)
		}
	}
	if fileuri.FromPath(workspace) != (&url.URL{Scheme: "file", Path: strings.TrimSuffix(parsed.Path, "/"+name)}).String() {
		t.Fatal("initialization and document URI roots disagree")
	}
}
