package main

import (
	"bytes"
	"lsp-trace/internal/censusresult"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestPrivateDiscoverySiteCLI(t *testing.T) {
	for _, tc := range []struct {
		site  sessionruntime.PrivateDiscoverySite
		label string
	}{
		{0, ""}, {sessionruntime.PrivateDiscoverySemanticDecode, "semantic_decode"}, {sessionruntime.PrivateDiscoverySlicePreDispatch, "slice_pre_dispatch"},
	} {
		d := sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoveryAccounting, Currency: sessionruntime.PrivateDiscoveryRetainedBytes, Requested: 2, Remaining: 1, AmountsAvailable: true, Site: tc.site}
		out, err := censusInventoryDiscoveryDiagnostic(d)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := marshalCensusCLIDiagnostic(out)
		if err != nil {
			t.Fatal(err)
		}
		got, err := censusresult.DecodeDiagnostic(raw)
		if err != nil || got.PrivateDiscoveryRefusal == nil || *got.PrivateDiscoveryRefusal != d {
			t.Fatalf("round trip: %v", err)
		}
		if tc.label == "" {
			if bytes.Contains(raw, []byte(`"site"`)) {
				t.Fatal("legacy record gained site")
			}
			continue
		}
		wire := []byte(`"` + tc.label + `"`)
		if !bytes.Contains(raw, wire) {
			t.Fatal("missing site label")
		}
		if _, err := censusresult.DecodeDiagnostic(bytes.Replace(raw, wire, []byte(`"arbitrary"`), 1)); err == nil {
			t.Fatal("accepted arbitrary site")
		}
	}
}

// Even with all slots populated and wide counters the complete CLI record stays bounded.
func TestSliceAttributionWideCLI(t *testing.T) {
	n := ^uint64(0) / 6
	fresh := sessionruntime.PrivateDiscoverySliceBucket{Charges: n, Bytes: n}
	cached := fresh
	cached.Hits = n
	d := sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoveryConsume}
	d.CleanupUncertain = true
	d.CleanupDiagnostic.FirstFailed = "manager_shutdown"
	d.CleanupDiagnostic.Helper.Disposition = "inspection_failed"
	d.CleanupDiagnostic.Helper.DeadlineAvailable = true
	d.CleanupDiagnostic.Helper.RemainingNS = -9223372036854775808
	d.RetainedSpend = sessionruntime.PrivateDiscoveryRetainedSpend{Initial: 6 * n, SlicePreDispatch: 6 * n, Slice: sessionruntime.PrivateDiscoverySliceSpend{DirectPrepare: cached, MixedPrepare: cached, MixedSymbols: cached, MixedOutgoing: fresh, MixedIncoming: fresh, Other: cached}}
	out, err := censusInventoryDiscoveryDiagnostic(d)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := marshalCensusCLIDiagnostic(out)
	if err != nil || len(raw) > 1536 {
		t.Fatalf("wide diagnostic: size=%d err=%v", len(raw), err)
	}
	got, err := censusresult.DecodeDiagnostic(raw)
	if err != nil || got.PrivateDiscoveryRefusal == nil || *got.PrivateDiscoveryRefusal != d {
		t.Fatalf("wide round trip: %v", err)
	}
	t.Logf("wide CLI diagnostic: %d bytes", len(raw))
}

func TestRefusal53BridgeMapping(t *testing.T) {
	d := sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoverySource, Currency: sessionruntime.PrivateDiscoveryRetainedBytes, Requested: 16777232, Remaining: 8302352, AmountsAvailable: true, CleanupUncertain: true}
	d.RetainedSpend = sessionruntime.PrivateDiscoveryRetainedSpend{Initial: d.Remaining + 21, Remaining: d.Remaining, SlicePreDispatch: 4, Frame: 5, SelectedResultCopy: 2, SemanticDecode: 7, Other: 3}
	d.RetainedSpend.Slice = sessionruntime.PrivateDiscoverySliceSpend{DirectPrepare: sessionruntime.PrivateDiscoverySliceBucket{Charges: 1, Bytes: 4}, MixedPrepare: sessionruntime.PrivateDiscoverySliceBucket{Hits: 2}}
	out, e := censusInventoryDiscoveryDiagnostic(d)
	if e != nil {
		t.Fatal("ASSERT_BRIDGE_MAPPING", e)
	}
	raw, e := marshalCensusCLIDiagnostic(out)
	if e != nil {
		t.Fatal(e)
	}
	got, e := censusresult.DecodeDiagnostic(raw)
	if e != nil || got.Stage != censusresult.StageDiscovery || got.Code != censusresult.CodeDiscoveryFailed || got.Retry || got.PrivateDiscoveryRefusal == nil || *got.PrivateDiscoveryRefusal != d {
		t.Fatal("ASSERT_BRIDGE_NO_RETRY", e)
	}
	for _, empty := range []string{`"slice":{}`, `"slice":null`} {
		if _, err := censusresult.DecodeDiagnostic(bytes.Replace(raw, []byte(`"slice":{"direct_prepare":{"charges":1,"bytes":4},"mixed_prepare":{"hits":2}}`), []byte(empty), 1)); err == nil {
			t.Fatalf("accepted explicit empty slice table: %s", empty)
		}
	}
	for _, bad := range []string{`"bytes":3`, `"bytes":18446744073709551615`, `"unknown":4`} {
		if _, err := censusresult.DecodeDiagnostic(bytes.Replace(raw, []byte(`"bytes":4`), []byte(bad), 1)); err == nil {
			t.Fatalf("accepted invalid slice diagnostic: %s", bad)
		}
	}
	for _, secret := range []string{"URI", "path", "source.go", "opaque", "error_text"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("ASSERT_NO_RAW_LEAKAGE")
		}
	}
	if _, e := censusInventoryDiscoveryDiagnostic(sessionruntime.PrivateDiscoveryRefusal{Stage: 255}); e == nil {
		t.Fatal("ASSERT_BRIDGE_VALIDATES")
	}
}
