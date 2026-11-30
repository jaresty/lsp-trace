//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"lsp-trace/internal/managedprocess"
	"testing"
	"time"
)

func TestRetainedOriginalV3QuarantinePure(t *testing.T) {
	p := InventoryLinuxConfigV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, PreparationH: 8 << 20}
	for _, policy := range []string{"", InventoryOriginalRetentionPolicyV3} {
		p.OriginalRetention = policy
		if !p.Valid() || retainedBatchSchemaForPolicyV2(policy) == "" {
			t.Fatal("P5 supported policy refused", policy)
		}
	}
	p.OriginalRetention = InventoryOriginalRetentionPolicyV2
	if p.Valid() {
		t.Fatal("P4 candidate issuance admitted")
	}
	if _, _, ok := InventoryRetainedBatchQuoteForPolicyV3(1, &p); ok {
		t.Fatal("P4 candidate batch quote")
	}
	if _, _, ok := InventoryRetainedHistoryQuoteForPolicyV3(1, 1, 1, &p); ok {
		t.Fatal("P4 candidate history quote")
	}
	if _, _, ok := InventoryRetainedInspectionQuoteForPolicyV3(1, 1, 1, &p); ok {
		t.Fatal("P4 candidate inspection quote")
	}
	if retainedBatchSchemaForPolicyV2(p.OriginalRetention) != "" || InventoryRetainedPrefixSchemaV2(retainedBatchSchemaOriginalsV2) != "" || retainedOriginalSchemaForBatchV3(retainedBatchSchemaOriginalsV2) != "" {
		t.Fatal("P4 candidate schema dispatch")
	}
	_, b := originalFramesV3Fixture(t)
	b.Policy = p.OriginalRetention
	if b.valid() {
		t.Fatal("P4 candidate writer binding")
	}
	if e := verifyRetainedHistoryV1(context.Background(), nil, nil, retainedConfigV1{LinuxPolicy: &p}, nil); e != ErrInventoryUnsupportedRetentionPolicy {
		t.Fatal("P4 explicit policy read refusal", e)
	}
	if e := validateRetainedFamiliesV1(context.Background(), nil, InventoryRetainedBatchEvidenceV1{Schema: retainedBatchSchemaOriginalsV2}, retainedCursorV1{}, time.Time{}, "", 0, nil); e != ErrInventoryUnsupportedRetentionPolicy {
		t.Fatal("P4 explicit schema read refusal", e)
	}
	if InventoryRetainedPrefixSchemaV2("lsp-trace.inventory-retained-batch.v1") != "lsp-trace.inventory-retained-prefix.v1" {
		t.Fatal("P5 legacy schema")
	}
}
