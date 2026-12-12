package sessionruntime

import (
	"errors"
	"lsp-trace/internal/discoveryfailure"
	"testing"
)

func TestIndexedConsumeSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name  string
		prior PrivateDiscoveryRefusalStage
		err   error
		want  acquisitionDiagnostic
	}{
		{"nil after window refusal", PrivateDiscoveryRead, nil, acquisitionDiagnostic{Outcome: "failed", Stage: PrivateDiscoveryRead}},
		{"opaque error", 0, errors.New("not for output"), acquisitionDiagnostic{Outcome: "failed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := privateDiscoveryWindow{indexedOrdinaryAckWait: true, preparedDirect: true}
			if tc.prior != 0 {
				w.recordRefusalLocked(PrivateDiscoveryRefusal{Stage: tc.prior})
			}
			w.snapshotConsume(tc.err)
			w.observeRPCFailure("textDocument/documentSymbol", discoveryfailure.RPCServer)
			first := w.refusalErrorFrom(tc.err, PrivateDiscoveryConsume, false)
			d, ok := PrivateDiscoveryRefusalFromError(w.refusalErrorFrom(first, PrivateDiscoveryCleanup, true))
			if !ok || d.Acquisition != tc.want || !d.CleanupUncertain || tc.prior != 0 && d.Stage != tc.prior {
				t.Fatalf("snapshot: %+v", d)
			}
		})
	}
}
