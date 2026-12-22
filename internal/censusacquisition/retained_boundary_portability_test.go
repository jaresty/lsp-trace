package censusacquisition

import (
	"context"
	"encoding/json"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/sourcepolicy"
	wa "lsp-trace/internal/workspaceacquisition"
	"testing"
)

// Synthetic V4 replay events, not a Windows-produced native carrier.
func TestRetainedV4BoundaryPortability(t *testing.T) {
	for _, tc := range []struct{ root, prefix string }{{"/synthetic", "file:///synthetic"}, {`C:\synthetic`, "file:///C:/synthetic"}} {
		p := &sourcepolicy.Policy{Workspace: tc.root, Mode: "RETAINED_MEMBERS", Allowed: []string{tc.prefix + "/a.go"}}
		n := wa.Namespace{SessionID: "synthetic", Generation: 1, PositionEncoding: "utf-16", CollectionEpoch: "synthetic-epoch"}
		for _, allowed := range []bool{false, true} {
			uri := tc.prefix + "/b.go"
			if allowed {
				uri = tc.prefix + "/a.go"
			}
			params, _ := json.Marshal(map[string]any{"textDocument": map[string]string{"uri": uri}})
			op := ac.ScheduledOperation{Context: ac.AcquisitionContext{SessionID: n.SessionID, Generation: n.Generation, PositionEncoding: n.PositionEncoding}, Method: "textDocument/definition", Params: params}
			event := MixedSourceBoundary{Scheduled: scheduledDTO(op), ID: ac.SourceBoundaryID(op.Context, n.CollectionEpoch, p.Digest(), uri, sourcepolicy.PolicyWithheld), UseID: "mixed-use:1", Epoch: n.CollectionEpoch, PolicySHA256: p.Digest(), URI: uri, Reason: sourcepolicy.PolicyWithheld}
			r := &mixedReplay{collection: MixedCollection{Version: MixedCollectionVersionV4, Namespace: n, ScopePolicy: p, SourceBoundaries: []MixedSourceBoundary{event}}, boundaries: []MixedSourceBoundary{event}}
			got, err := r.CheckSourceBoundary(context.Background(), op)
			if err != nil {
				t.Fatal(err)
			}
			if allowed {
				if got != nil {
					t.Fatal("permitted retained member withheld")
				}
			} else if got == nil || got.PolicySHA256 != p.Digest() || got.URI != uri || got.Reason != sourcepolicy.PolicyWithheld || got.NativeAttempts != 0 {
				t.Fatalf("retained boundary drift: %+v", got)
			}
			if !allowed {
				event.Reason = sourcepolicy.OutsideScope
				r.boundaryIndex = 0
				r.globalBoundary = 0
				r.useSequence = 0
				r.boundaries = []MixedSourceBoundary{event}
				r.collection.SourceBoundaries = []MixedSourceBoundary{event}
				if _, err := r.CheckSourceBoundary(context.Background(), op); err == nil {
					t.Fatal("substituted reason admitted")
				}
			}
		}
	}
}
