package acquisitionops

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/retainedmanifest"
	"testing"
)

func TestMixedReferencePreflightBeforeProvider(t *testing.T) {
	var manifest Manifest
	if err := json.Unmarshal([]byte(validManifest), &manifest); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []operation.Name{Slice, Incoming, IncomingV3, SliceV3} {
		t.Run(string(mode), func(t *testing.T) {
			runtime := &forbiddenRuntime{}
			raw, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: retainedmanifest.VersionV2})
			_, failure := NewExecutor(runtime).Execute(context.Background(), operation.Request{Name: mode, Input: raw})
			if failure == nil || runtime.calls != 0 {
				t.Fatalf("pre-effect refusal: failure=%v calls=%d", failure, runtime.calls)
			}
		})
	}
}
