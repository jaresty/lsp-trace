package retainedoperation

import (
	"encoding/json"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	rp "lsp-trace/internal/retainedprojection"
	mixedfixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/sourceobject"
	"os"
	"testing"
)

func TestMixedReferenceActualEmptyAndUnavailableEvidence(t *testing.T) {
	for _, kind := range []string{"empty-file", "successful-empty-methods", "unavailable-source"} {
		t.Run(kind, func(t *testing.T) {
			path := t.TempDir()
			if err := os.Chmod(path, 0700); err != nil {
				t.Fatal(err)
			}
			root, err := publication.OpenRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			_, ref := mixedfixture.MixedReferenceParentOptions(t, mixedfixture.MixedReferenceOptions{Notification: kind != "unavailable-source", EmptySource: kind == "empty-file", MissingCapture: kind == "unavailable-source", EmptyMethods: kind == "successful-empty-methods"}, root)
			raw, err := ExportNativeReference(t.Context(), root, ref, MixedRetentionLimits{})
			if err != nil {
				t.Fatal(err)
			}
			m, err := rm.CheckMetadataV2(raw)
			if err != nil {
				t.Fatal(err)
			}
			store, err := sourceobject.NewUnbounded(root)
			if err != nil {
				t.Fatal(err)
			}
			spy := &mixedSpy{store: store}
			input, _ := json.Marshal(ri.MixedRequest{Mode: ri.MixedMode, Manifest: string(raw), Validation: "SEMANTIC", Body: "OMIT", Selections: []ri.MixedSelection{}})
			output, failure := NewInspectHydratedHandlerWithMixed(nil, spy)(t.Context(), operation.Request{Name: operation.InspectHydrated, Input: input, ArtifactStore: root})
			if failure != nil || spy.gets != 0 {
				t.Fatal("metadata source lookup", failure, spy.gets)
			}
			var view rp.MixedResult
			if err := json.Unmarshal(output.Artifact, &view); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "empty-file":
				found := false
				for _, o := range m.Observations {
					if o.Source != nil {
						found = true
						if o.Source.ByteLength != 0 {
							t.Fatal("not actual empty source")
						}
						got, err := store.Get(*o.Source)
						if err != nil || len(got.Bytes) != 0 {
							t.Fatal("empty identity unavailable", err)
						}
					}
				}
				if !found {
					t.Fatal("empty source conflated with unavailable")
				}
			case "successful-empty-methods":
				seen := map[string]bool{}
				for _, o := range m.Outcomes {
					if o.Kind == "METHOD" && (o.Method == "textDocument/definition" || o.Method == "textDocument/references") {
						if o.Status != "SUCCESS_EMPTY" {
							t.Fatal("wrong empty observation", o.Status)
						}
						seen[o.Method] = true
					}
				}
				if len(seen) != 2 {
					t.Fatal("empty D/R observations missing", seen)
				}
				for _, b := range m.Bindings {
					if b.Kind == "D" || b.Kind == "R" {
						t.Fatal("invented relation from empty response")
					}
				}
			case "unavailable-source":
				for _, o := range m.Observations {
					if o.Source != nil {
						t.Fatal("invented source identity")
					}
				}
				for _, row := range view.Rows {
					if row.Binding.URI != "" && row.State != "UNAVAILABLE" && row.State != "AMBIGUOUS" {
						t.Fatal("unavailable source claimed available", row.State)
					}
				}
			}
		})
	}
}
