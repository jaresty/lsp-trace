package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

// The process executable is built from this checkout, not the installed CLI/MCP.
// Both fixtures are generated at their recorded addresses by
// provider.TestPortableRetainedProviderRecord's controlled document boundary.
func TestPortableProviderReplayCLI(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "lsp-trace.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("dev CLI build: %v %s", err, out)
	}
	for _, family := range []string{"posix", "drive"} {
		t.Run(family, func(t *testing.T) {
			f := offlineRelationshipRecordFixture(t, "inventory-provider-"+family+"-record.json")
			before, err := os.ReadFile(f.path)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []struct{ direction, name, title string }{{"callers", "B", "Callers of B"}, {"callees", "A", "Callees of A"}} {
				args := []string{"inspect", filepath.Dir(f.path), q.direction, q.name, "--file", "main.go"}
				out, diagnostic, err := offlineCommand(t, binary, args...)
				if err != nil {
					t.Fatalf("portable CLI %v: %v stdout=%s stderr=%s", args, err, out, diagnostic)
				}
				for _, want := range []string{q.title, "Retained graph relations", "Provider-reported observations", "current checkout correspondence not checked", "sites:", "main.go:"} {
					if !strings.Contains(out, want) {
						t.Fatalf("portable CLI missing %q: %s", want, out)
					}
				}
				t.Logf("%s %s --file main.go: exit=0\n%s", q.direction, q.name, out)
			}
			selection := filepath.Join(t.TempDir(), "selection.json")
			if err := os.WriteFile(selection, []byte(`{"Discovery":{"Name":"B","File":"main.go"}}`), 0600); err != nil {
				t.Fatal(err)
			}
			out, diagnostic, err := offlineCommand(t, binary, "inventory", "read", filepath.Dir(f.path), string(f.run), selection)
			if err != nil {
				t.Fatalf("canonical read: %v %s", err, diagnostic)
			}
			var view inv.View
			if err := json.Unmarshal([]byte(out), &view); err != nil {
				t.Fatal(err)
			}
			if view.Discovery == nil || view.Discovery.Matches != 1 || view.Discovery.Candidates[0].URI != f.record.Sources[0].URI || len(view.ReferenceContentVerified) != 0 {
				t.Fatalf("canonical exact identity/source hydration: %s", out)
			}
			after, err := os.ReadFile(f.path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("offline CLI changed inventory", err)
			}
			// The helper deleted every source object and configured an unusable provider.
			// Successful discovery and relations must require neither resource.
			for _, s := range f.batch.Reference.Sources {
				if _, err := os.Stat(filepath.Join(f.root, strings.TrimPrefix(s.Object.Digest, "sha256:"))); !os.IsNotExist(err) {
					t.Fatal("source object unexpectedly present", err)
				}
			}
		})
	}
}
