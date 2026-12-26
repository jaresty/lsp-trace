package graphprovenance

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/sessionruntime"
)

// A source digest/length and notification metadata do not determine original
// serialization charges. This is a persisted-admission decision guard, not a
// wire importer: both variants must pass the existing original-byte admission.
func TestNativeSupplyChargeNotDerivableFromContentIdentity(t *testing.T) {
	original, _ := mixedAcquisitionFixture(t)
	in := acquisition.ReplayInput{Request: original.Request, Policy: original.Policy, Records: original.Requests}
	changed := in
	changed.Records = append([]acquisition.RequestRecord(nil), in.Records...)
	delta := 0
	for i, rec := range changed.Records {
		if rec.Method != "source/prepareDocument" || rec.Outcome != "SUCCESS" {
			continue
		}
		var supply acquisition.Supply
		if err := json.Unmarshal(rec.Response, &supply); err != nil {
			t.Fatal(err)
		}
		var observed sessionruntime.DocumentSupply
		if err := json.Unmarshal(supply.Observation, &observed); err != nil {
			t.Fatal(err)
		}
		// JSON's f and \u0066 spell the same character. Content and all source
		// identity/version facts remain unchanged; only notification spelling differs.
		replacement := bytes.Replace(observed.Params, []byte("func A"), []byte(`\u0066unc A`), 1)
		if bytes.Equal(replacement, observed.Params) {
			t.Fatal("fixture notification text not found")
		}
		observed.Params = replacement
		raw, err := json.Marshal(observed)
		if err != nil {
			t.Fatal(err)
		}
		supply.Observation = raw
		response, err := json.Marshal(supply)
		if err != nil {
			t.Fatal(err)
		}
		delta = len(response) - len(rec.Response)
		if delta == 0 {
			t.Fatal("counterexample requires different serialization charges")
		}
		changed.Records[i].Response = response
		changed.Records[i].EvidenceBytes += delta
		for j := i + 1; j < len(changed.Records); j++ {
			changed.Records[j].Before.EvidenceBytes += delta
		}
		break
	}
	if delta == 0 {
		t.Fatal("missing successful supply observation")
	}
	a, err := acquisition.AdmitNativeReplay(in, AdmitManagedReplaySupply)
	if err != nil {
		t.Fatal(err)
	}
	b, err := acquisition.AdmitNativeReplay(changed, AdmitManagedReplaySupply)
	if err != nil {
		t.Fatal(err)
	}
	first, second := a.NativeSupplyObservations(), b.NativeSupplyObservations()
	if len(first) == 0 || len(first) != len(second) {
		t.Fatal("source occurrence count changed")
	}
	chargeDifference := second[0].EvidenceBytes - first[0].EvidenceBytes
	for i := range first {
		first[i].EvidenceBytes = 0
		second[i].EvidenceBytes = 0
	}
	if !reflect.DeepEqual(first, second) || chargeDifference != delta {
		t.Fatal("non-charge metadata changed")
	}
	left, err := acquisition.ReplayNative(a)
	if err != nil {
		t.Fatal(err)
	}
	right, err := acquisition.ReplayNative(b)
	if err != nil {
		t.Fatal(err)
	}
	if right.Result.Usage.EvidenceBytes-left.Result.Usage.EvidenceBytes != delta {
		t.Fatal("original serialization charge was lost")
	}
	left.Result.Requests = nil
	right.Result.Requests = nil
	left.Result.Supplies = nil
	right.Result.Supplies = nil
	left.Result.Usage.EvidenceBytes = 0
	right.Result.Usage.EvidenceBytes = 0
	x, _ := json.Marshal(left.Result)
	y, _ := json.Marshal(right.Result)
	if !bytes.Equal(x, y) || !reflect.DeepEqual(left.Siblings, right.Siblings) {
		t.Fatal("non-accounting semantic projections changed")
	}
	t.Logf("ASSERT_SOURCE_IDENTITY_DOES_NOT_DETERMINE_ORIGINAL_CHARGE: delta=%d; both original admissions and native replays accepted", delta)
}
