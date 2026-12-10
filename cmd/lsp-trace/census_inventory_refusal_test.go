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

func TestRefusal53BridgeMapping(t *testing.T) {
	d := sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoverySource, Currency: sessionruntime.PrivateDiscoveryRetainedBytes, Requested: 16777232, Remaining: 8302352, AmountsAvailable: true, CleanupUncertain: true}
	d.RetainedSpend = sessionruntime.PrivateDiscoveryRetainedSpend{Initial: d.Remaining + 21, Remaining: d.Remaining, SlicePreDispatch: 4, Frame: 5, SelectedResultCopy: 2, SemanticDecode: 7, Other: 3}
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
	for _, secret := range []string{"URI", "path", "source.go", "opaque", "error_text"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("ASSERT_NO_RAW_LEAKAGE")
		}
	}
	if _, e := censusInventoryDiscoveryDiagnostic(sessionruntime.PrivateDiscoveryRefusal{Stage: 255}); e == nil {
		t.Fatal("ASSERT_BRIDGE_VALIDATES")
	}
}
