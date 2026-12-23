package presentation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedprojectiontestfixture"
)

func TestSavedNativeReferenceJSONCauseBoundary(t *testing.T) {
	for _, status := range []string{"FAILED", "UNSUPPORTED", "AMBIGUOUS", "RESOLVED"} {
		t.Run(status, func(t *testing.T) {
			root, err := publication.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			parent := retainedprojectiontestfixture.TraceNativeReferenceFixture(t, root, status)
			view, err := OpenTraceNative(context.Background(), root, parent, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(view.opened.Views.References) != 1 {
				t.Fatalf("reference fixture: %+v", view.opened.Views.References)
			}
			retained := view.opened.Views.References[0]
			if string(retained.BindingResolution) != status {
				t.Fatalf("observed resolution: %+v", retained)
			}
			if status == "FAILED" || status == "UNSUPPORTED" {
				if !strings.Contains(retained.Gap, retainedprojectiontestfixture.NativeReferenceMarker) || !strings.Contains(string(parent), retainedprojectiontestfixture.NativeReferenceMarker) {
					t.Fatal("original retained cause missing")
				}
			}
			tree, err := view.Tree(context.Background(), TraceV5Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(tree, "reference locations: OBSERVED_NONEMPTY") || !strings.Contains(tree, "source-symbol bindings: bound=") {
				t.Fatalf("reference observation/binding distinction missing: %s", tree)
			}
			if status != "RESOLVED" {
				for _, want := range []string{"ordinal=0", "binding_resolution=" + status, "request=" + retained.RequestID, "binding_requests=" + strings.Join(retained.BindingRequests, ","), "status: PARTIAL within requested scope"} {
					if !strings.Contains(tree, want) {
						t.Fatalf("missing %q: %s", want, tree)
					}
				}
			}
			if strings.Contains(tree, retainedprojectiontestfixture.NativeReferenceMarker) {
				t.Fatal("tree contains raw provider cause")
			}
			raw, err := view.JSON(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), retainedprojectiontestfixture.NativeReferenceMarker) {
				t.Fatal("whole saved JSON contains provider cause marker")
			}
			var report struct {
				References []struct {
					RequestID         string          `json:"request_id"`
					Ordinal           int             `json:"ordinal"`
					SourceURI         string          `json:"source_uri"`
					SourceRange       json.RawMessage `json:"source_range"`
					TargetNodeID      string          `json:"target_node_id"`
					BoundSourceNodeID string          `json:"bound_source_node_id"`
					BindingRequests   []string        `json:"binding_requests"`
					BindingResolution string          `json:"binding_resolution"`
					GapClass          string          `json:"gap_class"`
				} `json:"references"`
				Evidence []NativeEvidenceCoordinate `json:"evidence"`
			}
			if err := json.Unmarshal(raw, &report); err != nil {
				t.Fatal(err)
			}
			if len(report.References) != 1 {
				t.Fatal("reference projection missing")
			}
			got := report.References[0]
			wantRange, _ := json.Marshal(retained.SourceRange)
			if got.RequestID != retained.RequestID || got.Ordinal != retained.Ordinal || got.SourceURI != retained.SourceURI || string(got.SourceRange) != string(wantRange) || got.TargetNodeID != retained.TargetNodeID || got.BoundSourceNodeID != retained.BoundSourceNodeID || got.BindingResolution != status || len(got.BindingRequests) != len(retained.BindingRequests) {
				t.Fatalf("reference coordinates/status changed: %+v", got)
			}
			for i, id := range retained.BindingRequests {
				if got.BindingRequests[i] != id {
					t.Fatal("binding coordinate changed")
				}
			}
			if status == "RESOLVED" {
				if got.GapClass != "" || got.BoundSourceNodeID == "" {
					t.Fatal("successful binding lost")
				}
			} else if got.GapClass != "REFERENCES_UNAVAILABLE" {
				t.Fatalf("unbounded/missing classification: %q", got.GapClass)
			}
			for _, id := range append([]string{got.RequestID}, got.BindingRequests...) {
				found := false
				for _, e := range report.Evidence {
					if e.RequestID == id {
						found = true
						for _, original := range view.opened.Record.Operations {
							if original.Observation.ID == id {
								want, _ := json.Marshal(original.Protocol)
								got, _ := json.Marshal(e.Protocol)
								if string(got) != string(want) {
									t.Fatal("protocol coordinate changed")
								}
							}
						}
					}
				}
				if !found {
					t.Fatalf("missing evidence coordinate %s", id)
				}
			}
		})
	}
}
