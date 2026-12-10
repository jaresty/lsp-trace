package censusresult

import (
	"bytes"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestRefusal53DiagnosticDTO(t *testing.T) {
	ordinary, _ := NewDiagnostic(StageDiscovery, nil)
	raw, e := MarshalDiagnostic(ordinary)
	if e != nil || !ordinary.Retry || bytes.Contains(raw, []byte("private_discovery_refusal")) {
		t.Fatal("ASSERT_ORDINARY_UNCHANGED")
	}
	d := sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoverySource, Currency: sessionruntime.PrivateDiscoveryRetainedBytes, Requested: 16777232, Remaining: 8302352, AmountsAvailable: true, CleanupUncertain: true}
	out := ordinary
	out.Retry = false
	out.PrivateDiscoveryRefusal = &d
	raw, e = MarshalDiagnostic(out)
	if e != nil {
		t.Fatal("ASSERT_DETAILED_MARSHAL", e)
	}
	got, e := DecodeDiagnostic(raw)
	if e != nil || got.Retry || *got.PrivateDiscoveryRefusal != d {
		t.Fatal("ASSERT_CLOSED_ROUNDTRIP", e)
	}
	if bytes.Contains(raw, []byte(`"retained_spend"`)) {
		t.Fatal("legacy diagnostic gained accounting")
	}
	legacySize := len(raw)
	d.RetainedSpend = sessionruntime.PrivateDiscoveryRetainedSpend{Initial: d.Remaining + 15, Remaining: d.Remaining, SlicePreDispatch: 1, Frame: 2, SelectedResultCopy: 3, SemanticDecode: 4, Other: 5}
	raw, e = MarshalDiagnostic(out)
	if e != nil || !bytes.Contains(raw, []byte(`"selected_result_copy":3`)) {
		t.Fatalf("missing accounting: %v %s", e, raw)
	}
	got, e = DecodeDiagnostic(raw)
	if e != nil || *got.PrivateDiscoveryRefusal != d {
		t.Fatal("accounting roundtrip", e)
	}
	// Seven uint64 fields, at most 20 decimal digits each. Exercise a
	// wide-valued valid snapshot and bound the incremental wire footprint.
	wide := d
	n := ^uint64(0) / 6
	wide.Currency = sessionruntime.PrivateDiscoveryWork
	wide.RetainedSpend = sessionruntime.PrivateDiscoveryRetainedSpend{Initial: 6 * n, Remaining: n, SlicePreDispatch: n, Frame: n, SelectedResultCopy: n, SemanticDecode: n, Other: n}
	wideOut := out
	wideOut.PrivateDiscoveryRefusal = &wide
	if wire, err := MarshalDiagnostic(wideOut); err != nil || len(wire) > legacySize+320 {
		t.Fatalf("bounded accounting encoding: size=%d error=%v", len(wire), err)
	}
	for _, bad := range []string{`"other":4`, `"other":18446744073709551615`, `"unexpected_charge":5`} {
		if _, e := DecodeDiagnostic(bytes.Replace(raw, []byte(`"other":5`), []byte(bad), 1)); e == nil {
			t.Fatalf("accepted invalid totals: %s", bad)
		}
	}
	for _, change := range []func(*Diagnostic){func(x *Diagnostic) { x.Retry = true }, func(x *Diagnostic) { x.Stage = StageConfig }, func(x *Diagnostic) { x.Detail = "secret source URI" }, func(x *Diagnostic) { v := *x.PrivateDiscoveryRefusal; v.Stage = 255; x.PrivateDiscoveryRefusal = &v }, func(x *Diagnostic) {
		v := *x.PrivateDiscoveryRefusal
		v.AmountsAvailable = false
		x.PrivateDiscoveryRefusal = &v
	}} {
		bad := out
		change(&bad)
		if _, e := MarshalDiagnostic(bad); e == nil {
			t.Fatal("ASSERT_INVALID_DETAIL_REJECTED")
		}
	}
	unknown := sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoveryAllSupplied}
	out.PrivateDiscoveryRefusal = &unknown
	if _, e := MarshalDiagnostic(out); e != nil {
		t.Fatal("ASSERT_UNKNOWN_NOT_ZERO_BALANCE", e)
	}
}
