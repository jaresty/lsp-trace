package sessionruntime

import (
	"context"
	"crypto/sha256"
	"testing"
)

// Even an empty successful reply costs work to decode. A second attempt must
// not reset the window's budget or turn a refused read into an empty result.
func TestPartitionObservationCumulativeDebit(t *testing.T) {
	r := PrivateDirectionalRequestObservationV2{Method: "callHierarchy/outgoingCalls", RequestID: 9, Generation: 1, Params: []byte(`{}`), Result: []byte(`[]`)}
	r.Wire.RequestIDPrivate = 9
	r.Wire.GenerationPrivate = 1
	r.Wire.ResultSHA256Private = sha256.Sum256(r.Result)
	v := PrivateDirectionalEvidenceViewV2{Metadata: SessionMetadata{PositionEncoding: "utf-16"}, Requests: []PrivateDirectionalRequestObservationV2{r}}
	s := &privateDiscoveryOwnedMethods{generation: 1}
	n := uint64(len(r.Params) + len(r.Result) + 256)
	w := &privateDiscoveryWindow{ctx: context.Background(), remaining: PrivateDiscoveryLimits{Work: 32 * n, RetainedBytes: 16 * n}}
	if p, ok := w.observeSingletonOutgoing(s, v); !ok || p != nil || w.remaining.Work != 0 || w.remaining.RetainedBytes != 0 {
		t.Fatal("first attempt did not consume exact balances")
	}
	if p, ok := w.observeSingletonOutgoing(s, v); ok || p != nil || !w.failed {
		t.Fatal("depleted window admitted another attempt")
	}
}
