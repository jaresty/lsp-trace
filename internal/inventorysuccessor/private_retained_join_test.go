package inventorysuccessor

import (
	"encoding/json"
	"errors"
	qt "lsp-trace/internal/adr0011querytarget"
	pa "lsp-trace/internal/programcadmission"
	"lsp-trace/sessionruntime"
	"reflect"
	"testing"
	"time"
)

// Metadata-only fixtures have no original runtime custody and are never executed
// as acquisitions. These assertions govern the selector, not native issuance.
func syntheticRetainedSelection(mode string) (*privateRetainedMixedInputV1, PrivateMixedInputRequestV2) {
	a := &privateDiscoveryOperationV2{binding: PrivateDiscoveryBindingV2{Revision: "revision"}}
	d := sessionruntime.PrivateDiscoveryGroupingQuery{URI: "file:///synthetic/a.go", Line: 1, Character: 5}
	r := &privateRetainedMixedInputV1{acquisition: a, index: 1, descriptor: d, occurrence: "query"}
	var kinds []pa.RelationKind
	switch mode {
	case "D", "CD":
		r.descriptor.Method = "textDocument/definition"
		kinds = []pa.RelationKind{pa.TypedResolvesToDefinition}
	case "R", "CR":
		r.descriptor.Method = "textDocument/references"
		kinds = []pa.RelationKind{pa.TypedReferencesSymbol}
	case "RD", "CRD":
		r.descriptor.Method = "textDocument/references"
		p := d
		p.Method = "textDocument/definition"
		r.peer = &p
		r.peerIndex = 2
		kinds = []pa.RelationKind{pa.TypedReferencesSymbol, pa.TypedResolvesToDefinition}
	case "C":
		r.descriptor.Method = "CALLS"
		r.index = 128
		kinds = []pa.RelationKind{pa.TypedCalls}
	}
	if mode[0] == 'C' {
		r.native = &privateRetainedNativeCallsV1{acquisition: a, summary: PrivateRetainedNativeSummaryV1{URI: d.URI}}
		if mode != "C" {
			kinds = append(kinds, pa.TypedCalls)
		}
	}
	q := PrivateMixedInputRequestV2{retained: r, URI: d.URI, Line: d.Line, Character: d.Character, OccurrenceID: r.occurrence, Revision: "revision", Privacy: "PRIVATE", OccurrencePolicy: "ordinal", CompositionPolicy: "identity", Kinds: kinds}
	return r, q
}

func TestRetainedJoinSelectionPure(t *testing.T) {
	for _, mode := range []string{"D", "R", "C", "CD", "CR", "RD", "CRD"} {
		t.Run(mode, func(t *testing.T) {
			r, q := syntheticRetainedSelection(mode)
			if !r.matches(q) {
				t.Fatal("ASSERT_SELECTION_EXACT", mode)
			}
			t.Log("ASSERT_SELECTION_EXACT: PASS")
			faults := []string{"query", "duplicate", "omit"}
			if r.native != nil {
				faults = append(faults, "foreign-native")
			}
			if r.peer != nil {
				faults = append(faults, "peer-query", "peer-kind", "peer-index")
			}
			for _, fault := range faults {
				t.Run(fault, func(t *testing.T) {
					r, q := syntheticRetainedSelection(mode)
					switch fault {
					case "query":
						q.Character++
					case "duplicate":
						q.Kinds = append(q.Kinds, q.Kinds[0])
					case "omit":
						q.Kinds = q.Kinds[:len(q.Kinds)-1]
					case "foreign-native":
						if r.native == nil {
							return
						}
						r.native.acquisition = &privateDiscoveryOperationV2{}
					case "peer-query":
						if r.peer == nil {
							return
						}
						r.peer.Character++
					case "peer-kind":
						if r.peer == nil {
							return
						}
						r.peer.Method = r.descriptor.Method
					case "peer-index":
						if r.peer == nil {
							return
						}
						r.peerIndex = r.index
					}
					if r.matches(q) {
						t.Fatal("ASSERT_SELECTION_REFUSAL", fault)
					}
					t.Log("ASSERT_SELECTION_REFUSAL: PASS")
				})
			}
		})
	}
}

func TestRetainedJoinTypedPure(t *testing.T) {
	for _, mode := range []string{"D", "R", "RD"} {
		t.Run(mode, func(t *testing.T) {
			r, q := syntheticRetainedSelection(mode)
			v := sessionruntime.PrivateGroupingOwnedView{Query: qt.Query{OccurrenceID: "query", URI: q.URI, Line: 1, Character: 5, Encoding: "utf-16", DocumentVersion: "1", SourceDigest: hashLabelV2("source"), SessionID: "synthetic", Generation: 1}, Target: qt.Candidate{SymbolID: hashLabelV2("original-declaration")}, Metadata: sessionruntime.SessionMetadata{ProviderName: "synthetic", ProviderVersion: "1", PositionEncoding: "utf-16"}, Revision: "revision"}
			for i, k := range q.Kinds {
				method := "textDocument/references"
				if k == pa.TypedResolvesToDefinition {
					method = "textDocument/definition"
				}
				p := sessionruntime.OwnedMethodPair{Method: method, SessionID: "synthetic", Generation: 1, Result: json.RawMessage(`[{"uri":"file:///synthetic/b.go","range":{"start":{"line":2,"character":1},"end":{"line":2,"character":2}}},{"uri":"file:///synthetic/b.go","range":{"start":{"line":2,"character":1},"end":{"line":2,"character":2}}}]`)}
				p.Key.ID = uint64(i + 2)
				v.Methods = append(v.Methods, p)
			}
			request := PrivateManagedGroupingRequest{Kinds: q.Kinds, Privacy: "PRIVATE", OccurrenceAdmissionPolicyID: "ordinal", CompositionPolicyID: "identity", Operation: PrivateManagedInputOperationV2{state: &privateManagedInputOperationV2{binding: PrivateManagedInputBindingV2{retained: r}}}}
			out, e := privateGroupingBuild(v, request, []byte(`{"synthetic":true}`))
			if e != nil || len(out.TypedInput.Occurrences) != 2*len(q.Kinds) {
				t.Fatal("ASSERT_TYPED_FAMILIES", e)
			}
			for _, o := range out.TypedInput.Occurrences {
				if o.Kind == pa.TypedReferencesSymbol && (o.To != v.Target.SymbolID || o.From == v.Target.SymbolID) {
					t.Fatal("ASSERT_TYPED_ORIENTATION")
				}
				if o.Kind == pa.TypedResolvesToDefinition && (o.From != v.Target.SymbolID || o.To == v.Target.SymbolID) {
					t.Fatal("ASSERT_TYPED_ORIENTATION")
				}
			}
			if len(out.Ledger) != 2*len(q.Kinds) || out.Ledger[0].Ordinal != 0 || out.Ledger[1].Ordinal != 1 || out.Ledger[0].Identity == out.Ledger[1].Identity {
				t.Fatal("ASSERT_TYPED_ORDINALS")
			}
			t.Log("ASSERT_TYPED_FAMILIES: PASS")
			t.Log("ASSERT_TYPED_ORIENTATION: PASS")
			t.Log("ASSERT_TYPED_ORDINALS: PASS")
			if r.peer != nil {
				t.Run("both-empty", func(t *testing.T) {
					empty := v
					empty.Methods = append([]sessionruntime.OwnedMethodPair(nil), v.Methods...)
					for i := range empty.Methods {
						empty.Methods[i].Result = json.RawMessage(`[]`)
					}
					if _, e := privateGroupingBuild(empty, request, []byte(`{"synthetic":true}`)); !errors.Is(e, ErrPrivateMixedInputEmptyV2) {
						t.Fatal("ASSERT_TYPED_EMPTY_REFUSAL", e)
					}
					t.Log("ASSERT_TYPED_EMPTY_REFUSAL: PASS")
				})
				for i := range v.Methods {
					t.Run(v.Methods[i].Method+"-empty", func(t *testing.T) {
						empty := v
						empty.Methods = append([]sessionruntime.OwnedMethodPair(nil), v.Methods...)
						empty.Methods[i].Result = json.RawMessage(`[]`)
						if _, e := privateGroupingBuild(empty, request, []byte(`{"synthetic":true}`)); !errors.Is(e, ErrPrivateMixedInputEmptyV2) {
							t.Fatal("ASSERT_TYPED_EMPTY_REFUSAL", e)
						}
						empty.Methods[i].Result = json.RawMessage(`{`)
						if _, e := privateGroupingBuild(empty, request, []byte(`{"synthetic":true}`)); e == nil || errors.Is(e, ErrPrivateMixedInputEmptyV2) {
							t.Fatal("ASSERT_TYPED_MALFORMED_REFUSAL", e)
						}
						t.Log("ASSERT_TYPED_EMPTY_REFUSAL: PASS")
					})
				}
			}
		})
	}
}

func TestRetainedJoinDispositionsPure(t *testing.T) {
	r, _ := syntheticRetainedSelection("CRD")
	for _, tc := range []struct {
		name, disposition string
		want              error
	}{
		{"empty", "OBSERVED_EMPTY", ErrPrivateMixedInputEmptyV2},
		{"missing", "", ErrPrivateMixedInputV2},
		{"malformed-disposition", "INVALID", ErrPrivateMixedInputV2},
		{"unavailable", "UNAVAILABLE", ErrPrivateMixedInputUnavailableV2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := PrivateManagedGroupingInput{Dispositions: map[string]string{"textDocument/references": tc.disposition, "textDocument/definition": "OBSERVED_NONEMPTY"}}
			err := r.joinedMethodDisposition(in)
			if !errors.Is(err, tc.want) {
				t.Fatal("ASSERT_JOIN_DISPOSITION", err)
			}
			t.Log("ASSERT_JOIN_DISPOSITION: PASS")
		})
	}
}

func TestRetainedJoinQuotePure(t *testing.T) {
	now := time.Unix(1000000000, 0)
	deadline := now.Add(time.Second)
	original, e := privateRetainedMixedQuoteV1(now, deadline)
	if e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"D", "R", "C", "CD", "CR", "RD", "CRD"} {
		t.Run(mode, func(t *testing.T) {
			r, q := syntheticRetainedSelection(mode)
			r.start.Deadline = deadline
			q.Start = r.start
			charge, e := privateSelectedMixedQuoteV1(q, now, sessionruntime.PrivateProviderWindowEnvelope{})
			if e != nil || !reflect.DeepEqual(charge, original) || charge.ProviderRequests != 0 || charge.ProviderMessages != 0 || charge.WireBytes != 0 {
				t.Fatal("ASSERT_JOIN_QUOTE", charge, e)
			}
			t.Log("ASSERT_JOIN_QUOTE: PASS")
		})
	}
}
