//go:build darwin || linux

package applicationinventory

import (
	"context"
	"testing"
)

func TestUntimedHandoffRejectsMetadataWithoutBinding(t *testing.T) {
	// The former Linux-only predicate admitted this absent-lifetime tuple.
	// It is not a retained handoff and must not authorize either platform.
	h := durableInventoryHead{NativePrep: &nativePrepHead{OperationOnly: true}}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, ctx := range []context.Context{nil, canceled, context.Background()} {
		if (DurableStore{}).verifyUntimedHandoffBinding(ctx, h, "") {
			t.Fatal("metadata without retained binding accepted")
		}
	}
}
