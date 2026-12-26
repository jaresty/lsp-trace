package source

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileURISharedEncoding(t *testing.T) {
	root := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Case.go", "space #percent%?é.go"} {
		absolute := filepath.Join(root, name)
		relative, err := filepath.Rel(cwd, absolute)
		if err != nil {
			t.Fatal(err)
		}
		// Do not use Join here: FileURI itself must clean this spelling.
		unclean := root + string(filepath.Separator) + "unused" + string(filepath.Separator) + ".." + string(filepath.Separator) + name
		var canonical string
		for _, input := range []string{absolute, relative, unclean} {
			got, err := FileURI(input)
			if err != nil {
				t.Fatalf("FileURI(%q): %v", input, err)
			}
			u, err := url.Parse(got)
			wantPath := filepath.ToSlash(absolute)
			if volume := filepath.VolumeName(absolute); len(volume) == 2 && volume[1] == ':' {
				wantPath = "/" + wantPath
			}
			if err != nil || u.Scheme != "file" || u.Host != "" || u.Path != wantPath || u.RawQuery != "" || u.Fragment != "" {
				t.Fatalf("encoding %q = %q, parsed=%+v err=%v", input, got, u, err)
			}
			if canonical != "" && got != canonical {
				t.Fatalf("Abs/Clean changed identity: %q != %q", got, canonical)
			}
			canonical = got
		}
		if strings.Contains(name, "#") && !strings.HasSuffix(canonical, "/space%20%23percent%25%3F%C3%A9.go") {
			t.Fatalf("special path escaping = %q", canonical)
		}
	}
}

func TestResolveTarget(t *testing.T) {
	workspace := t.TempDir()
	file := filepath.Join(workspace, "src", "main.go")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("package main\n"), 0600); err != nil {
		t.Fatal(err)
	}

	workspaceURI, targetURI, resolved, err := ResolveTarget(workspace, filepath.Join("src", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if resolved != file || !strings.HasPrefix(workspaceURI, "file://") || !strings.HasSuffix(targetURI, "/src/main.go") {
		t.Fatalf("ResolveTarget = %q, %q, %q", workspaceURI, targetURI, resolved)
	}

	_, _, absolute, err := ResolveTarget(workspace, file)
	if err != nil || absolute != file {
		t.Fatalf("absolute ResolveTarget = %q, %v", absolute, err)
	}
}

func TestResolveTargetRejectsInvalidBoundaries(t *testing.T) {
	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.go")
	if err := os.WriteFile(outside, []byte("package outside\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dirTarget := filepath.Join(workspace, "directory")
	if err := os.Mkdir(dirTarget, 0700); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		workspace string
		target    string
		want      string
		wantErr   error
	}{
		{name: "workspace file", workspace: outside, target: outside, want: "workspace is not a directory"},
		{name: "outside", workspace: workspace, target: outside, want: "outside workspace"},
		{name: "missing", workspace: workspace, target: "missing.go", wantErr: fs.ErrNotExist},
		{name: "directory target", workspace: workspace, target: "directory", want: "target is not a regular file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, err := ResolveTarget(tt.workspace, tt.target)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ResolveTarget error = %v, want errors.Is(%v)", err, tt.wantErr)
				}
				return
			}
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), tt.want) {
				t.Fatalf("ResolveTarget error = %v, want %q", err, tt.want)
			}
		})
	}
}
