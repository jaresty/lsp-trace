package acquisitionops

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/operation"
	"testing"
)

func TestClassicManagedProducersRetired(t *testing.T) {
	for _, name := range []operation.Name{Slice, Incoming, IncomingV3} {
		for _, input := range []json.RawMessage{json.RawMessage("{}"), json.RawMessage(`{"session_id":"s","generation":1,"seed_manifest":` + validManifest + `}`)} {
			r := &forbiddenRuntime{}
			_, failure := NewExecutor(r).Execute(context.Background(), operation.Request{Name: name, Input: input})
			if failure == nil || failure.Code != operation.FailureNotImplemented || r.calls != 0 {
				t.Errorf("%s: classic producer not retired before runtime: %v calls=%d", name, failure, r.calls)
			}
		}
	}
}
