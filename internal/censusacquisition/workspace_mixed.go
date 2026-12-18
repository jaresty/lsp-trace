package censusacquisition

import (
	"errors"
	"fmt"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisitionmanifest"
	"reflect"
)

func validateMixedBatch(result ac.MixedExecutionResult, batch BatchRequest) error {
	if result.Policy != ac.MixedRelationPolicy || result.Request.Mode != ac.Slice || result.Request.Context.ID != batch.BatchID || result.Request.Context.SessionID != batch.Session.SessionID || result.Request.Context.Generation != batch.Session.Generation {
		return errors.New("mixed batch identity mismatch")
	}
	manifest := batch.AcquisitionManifest(acquisitionmanifest.Limits{})
	expected := append([]acquisitionmanifest.Target{manifest.Root}, manifest.RequiredTargets...)
	got := append([]ac.Target{result.Request.Root}, result.Request.RequiredTargets...)
	if len(got) != len(expected) || len(result.Targets) != len(expected) {
		return errors.New("mixed batch root accounting mismatch")
	}
	for i, want := range expected {
		if got[i].ID != want.ID || !reflect.DeepEqual(got[i].Locator, want.Locator) || got[i].DownDepth != batch.DownDepth || got[i].UpDepth != batch.UpDepth || !reflect.DeepEqual(result.Targets[i].Requested, got[i]) {
			return fmt.Errorf("mixed batch root %d substitution", i)
		}
	}
	return nil
}
