package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/presentation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedprojectiontestfixture"
)

func TestOfflineSavedNativeReferenceJSONProcess(t *testing.T) {
	binary := buildOfflineCLI(t, "lsp-trace", "./cmd/lsp-trace")
	for _, status := range []string{"FAILED", "UNSUPPORTED", "AMBIGUOUS", "RESOLVED"} {
		t.Run(status, func(t *testing.T) {
			store := privateNativeStore(t)
			root, err := publication.OpenRoot(store)
			if err != nil {
				t.Fatal(err)
			}
			raw := retainedprojectiontestfixture.TraceNativeReferenceFixture(t, root, status)
			if err := root.Close(); err != nil {
				t.Fatal(err)
			}
			parent := filepath.Join(t.TempDir(), "saved-native.json")
			if err := os.WriteFile(parent, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if (status == "FAILED" || status == "UNSUPPORTED") && !strings.Contains(string(raw), retainedprojectiontestfixture.NativeReferenceMarker) {
				t.Fatal("retained cause control missing")
			}
			var prior string
			for _, command := range []string{"inspect", "render"} {
				args := []string{command, parent, "--artifact-store", store}
				if command == "inspect" {
					args = append(args, "--json")
				} else {
					args = append(args, "--format", "json")
				}
				out, stderr, err := offlineCommand(t, binary, args...)
				if err != nil {
					t.Fatalf("saved JSON: %v %s", err, stderr)
				}
				if strings.Contains(out, retainedprojectiontestfixture.NativeReferenceMarker) {
					t.Fatal("whole CLI JSON leaked provider cause marker")
				}
				var report presentation.NativeInspection
				if err := json.Unmarshal([]byte(out), &report); err != nil {
					t.Fatal(err)
				}
				if len(report.References) != 1 || string(report.References[0].BindingResolution) != status {
					t.Fatalf("reference status: %+v", report.References)
				}
				ref := report.References[0]
				tree, stderr, err := offlineCommand(t, binary, command, parent, "--artifact-store", store)
				if err != nil {
					t.Fatalf("saved tree: %v %s", err, stderr)
				}
				for _, want := range []string{"reference locations: OBSERVED_NONEMPTY", "source-symbol bindings: bound=", "request=" + ref.RequestID, "ordinal=0", "binding_resolution=" + status, "binding_requests=" + strings.Join(ref.BindingRequests, ",")} {
					if !strings.Contains(tree, want) {
						t.Fatalf("tree/JSON mismatch: missing %q in %s", want, tree)
					}
				}
				if strings.Contains(tree, retainedprojectiontestfixture.NativeReferenceMarker) {
					t.Fatal("tree leaked provider cause")
				}
				if ref.RequestID == "" || len(ref.BindingRequests) == 0 || ref.SourceURI == "" || ref.TargetNodeID == "" || len(report.Evidence) == 0 {
					t.Fatal("lost occurrence/binding coordinates")
				}
				if status == "RESOLVED" {
					if ref.BoundSourceNodeID == "" || ref.GapClass != "" {
						t.Fatal("lost successful reference")
					}
				} else if ref.GapClass != "REFERENCES_UNAVAILABLE" {
					t.Fatal("missing bounded gap class")
				}
				if prior != "" && prior != out {
					t.Fatal("inspect/render admitted JSON differ")
				}
				prior = out
			}
			after, err := os.ReadFile(parent)
			if err != nil || string(after) != string(raw) {
				t.Fatal("retained original changed", err)
			}
		})
	}
}
