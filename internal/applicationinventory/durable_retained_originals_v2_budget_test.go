//go:build darwin || linux

package applicationinventory

import (
	"errors"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"reflect"
	"testing"
)

// TestRetainedOriginalsV2ExactCreationCapacity is archived at b0cacc1bd9d4bd6be7170149d660cbbad6f5a0f3.
// Its CI 46383401968 RED (source ab8e4831fe4bec21bddc58ab8a193e052a5b6ae1) stopped at intentional V2 admission refusal.
// Native RED: parent 01a1070d-1392-7797-8214-2c7836f6d572, agent ae29b61f-b1d9-40b,
// event c7f6ea13274be1822ca0cad35c609728dcb44fc3afd77069892afcbe8af9058b.
// TestRetainedOriginalV3ExactCapacityPure preserves the positive exact/H-minus-one/all-14 capacity contract.
func TestRetainedOriginalsV2CreationAdmissionRefused(t *testing.T) {
	base := enumerationTestConfig(t, 1)
	policy := is.InventoryLinuxConfigV1{
		OriginalRetention: is.InventoryOriginalRetentionPolicyV3,
		Version:           managedprocess.OrdinaryLinuxPolicyV1,
		Backend:           managedprocess.OrdinaryLinuxBackendV1,
		Target:            managedprocess.OrdinaryLinuxQualifiedTargetV1,
		ExportAttempts:    1,
		PreparationH:      8 << 20,
	}
	preparation, ok := is.InventoryLinuxPreparationVectorV1(policy.PreparationH)
	if !ok {
		t.Fatal("preparation quote")
	}
	limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 1, Vector: preparation}
	config, err := RetainedLinuxAcquisitionConfig(*base.Enumeration, 1<<40, limits, policy)
	if err != nil || !retainedLinuxConfigValid(config) || config.LinuxPolicy == nil || *config.LinuxPolicy != policy {
		t.Fatalf("supported V3 constructor control refused or changed policy: config=%+v err=%v", config, err)
	}

	// Change only retention policy: an unrelated invalid fixture must not satisfy refusal.
	policy.OriginalRetention = is.InventoryOriginalRetentionPolicyV2
	config, err = RetainedLinuxAcquisitionConfig(*base.Enumeration, 1<<40, limits, policy)
	if !errors.Is(err, ErrDurableInventory) {
		t.Fatalf("V2 creation admission must return ErrDurableInventory: %v", err)
	}
	if !reflect.DeepEqual(config, OwnedInventoryConfig{}) {
		t.Fatalf("V2 creation admission returned a nonzero config: %+v", config)
	}
}
