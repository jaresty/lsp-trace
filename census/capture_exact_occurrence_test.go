package census

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/publication"
)

// The oracle deliberately remains the eager unfiltered listing. DeepEqual tests
// nil/empty slices, ordered multiplicity and every provenance/qualification field.
func exactOccurrenceOracle(t *testing.T, view CaptureInspection) []CaptureSymbol {
	t.Helper()
	scope := capturegit.NewReadScope(context.Background())
	defer scope.Close()
	all, err := listCaptureSymbolsView(context.Background(), view, CaptureSymbolsRequest{}, scope)
	if err != nil {
		t.Fatal(err)
	}
	return all.Occurrences
}

func exactOccurrenceFixture(t *testing.T) (Dependencies, CaptureInspection) {
	t.Helper()
	doc, call := symbolWire("main", 1, 5, 9, false), symbolWire("main", 1, 5, 9, true)
	nested := strings.Replace(doc, `"character":21`, `"character":12`, 1)
	crossing := strings.Replace(doc, `"character":0`, `"character":4`, 1)
	parent := strings.TrimSuffix(doc, "}") + `,"children":[` + nested + `]}`
	responses := map[string]string{
		symbolDoc:      "[" + parent + "," + doc + "," + crossing + "]",
		symbolPrepare:  "[" + call + "]",
		symbolIncoming: `[{"from":` + call + `,"fromRanges":[]}]`,
		symbolOutgoing: `[{"to":` + call + `,"fromRanges":[]},{"to":` + strings.ReplaceAll(call, "$URI", "$OTHER") + `,"fromRanges":[]}]`,
	}
	d, m, _ := captureSymbolFixtureFiles(t, symbolBody, relationCaps, true, responses, map[string]string{"y.go": symbolBody + "// B\n"})
	view, err := InspectCapture(context.Background(), m, d)
	if err != nil {
		t.Fatal(err)
	}
	return d, view
}

func TestCaptureExactOccurrenceClosure(t *testing.T) {
	d, view := exactOccurrenceFixture(t)
	oracle := exactOccurrenceOracle(t, view)
	if len(oracle) != 12 || len(oracle[0].Supporting) != 7 || len(oracle[0].Conflicts) != 1 {
		t.Fatalf("fixture lacks repeated/nested/crossing original extents: %+v", oracle)
	}
	ctx := context.Background()
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	for _, want := range oracle {
		got, body, err := ReadCaptureOccurrenceReferenceForInventoryRead(ctx, *view.Manifest.Evidence, d, want.Occurrence, false, scope)
		wantBody, bodyErr := readCaptureSourceScopeView(ctx, view, CaptureSourceRequest{Path: want.Path, Encoding: want.Encoding, Range: *want.Range}, false, scope)
		if err != nil || bodyErr != nil || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(body, wantBody) {
			t.Fatalf("P1 exact selected symbol/body differs from eager oracle: %v / %v\ngot=%+v\nwant=%+v", err, bodyErr, got, want)
		}
	}
	// Listing and projection remain eager and unchanged after exact reads.
	if got := exactOccurrenceOracle(t, view); !reflect.DeepEqual(got, oracle) {
		t.Fatal("P1 exact read mutated eager evidence")
	}
	t.Log("P1 exact symbol/body oracle preserved")
}

func TestCaptureExactOccurrenceUnrelatedFault(t *testing.T) {
	d, view := exactOccurrenceFixture(t)
	oracle := exactOccurrenceOracle(t, view)
	var a, b CaptureSymbol
	for _, row := range oracle {
		if row.Path == "x.go" && a.Occurrence == "" {
			a = row
		}
		if row.Path == "y.go" && b.Occurrence == "" {
			b = row
		}
	}
	if a.Source == nil || b.Source == nil || a.Source.Blob == b.Source.Blob {
		t.Fatal("distinct source fixture required")
	}
	blob := filepath.Join(b.Repository.CommonDir, "objects", b.Source.Blob[:2], b.Source.Blob[2:])
	saved, err := os.ReadFile(blob)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(blob); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := os.WriteFile(blob, saved, 0600); e != nil {
			t.Error(e)
		}
	})
	ctx := context.Background()
	got, _, err := ReadCaptureOccurrenceReference(ctx, *view.Manifest.Evidence, d, a.Occurrence, false)
	if err != nil || !reflect.DeepEqual(got, a) {
		t.Fatal("P2 cold A changed due to B fault", err)
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	for i := 0; i < 2; i++ {
		before := scope.Stats()
		got, _, err = ReadCaptureOccurrenceReferenceForInventoryRead(ctx, *view.Manifest.Evidence, d, a.Occurrence, false, scope)
		after := scope.Stats()
		wantMisses := uint64(0)
		if i == 0 {
			wantMisses = 1
		}
		// Failed B resolutions cannot seed cache entries. Their attempts would
		// therefore be extra misses even though the eager reader also returns A.
		if err != nil || !reflect.DeepEqual(got, a) || after.Misses-before.Misses != wantMisses || after.Bindings != 1 {
			t.Fatalf("P2 unrelated B resolved: read=%d err=%v before=%+v after=%+v", i, err, before, after)
		}
	}
	fresh := capturegit.NewReadScope(ctx)
	defer fresh.Close()
	got, body, err := ReadCaptureOccurrenceReferenceForInventoryRead(ctx, *view.Manifest.Evidence, d, b.Occurrence, false, fresh)
	if err == nil || got.Readable || body.Text != "" || fresh.Stats().Misses == 0 {
		t.Fatal("P2 selected B fault hidden", err)
	}
	full := exactOccurrenceOracle(t, view)
	for i, row := range full {
		if row.Path == "x.go" && !reflect.DeepEqual(row, oracle[i]) {
			t.Fatal("P2 eager A changed")
		}
		if row.Path == "y.go" && (row.Readable || row.SourceResolution != "unavailable") {
			t.Fatal("P2 eager B lost fault disposition")
		}
	}
	if len(full) != len(oracle) {
		t.Fatal("P2 eager listing dropped B")
	}
	t.Log("P2 unrelated B resolution absent; selected B and eager faults retained")
}

// Consumer-level counterfactuals intentionally vary a private view, not retained
// replay evidence. They exercise exact URI matching and the same metadata rules
// as eager qualification without inventing normalized-URI admission.
func TestCaptureExactOccurrenceBindingContexts(t *testing.T) {
	_, original := exactOccurrenceFixture(t)
	ctx := context.Background()
	for _, mode := range []string{"alias", "alternate-selection", "other-name-kind", "conflicting-retained-source", "unresolved", "ambiguous", "missing-source", "missing-repository", "missing-state", "missing-invocation"} {
		t.Run(mode, func(t *testing.T) {
			view := original
			inv, state := *view.Invocation, *view.State
			inv.Sources = append([]provider.CaptureSource(nil), inv.Sources...)
			state.Attempts = append([]provider.CaptureAttempt(nil), state.Attempts...)
			view.Invocation, view.State = &inv, &state
			uri := inv.Sources[0].File.URI
			doc := symbolWire("main", 1, 5, 9, false)
			call := strings.ReplaceAll(symbolWire("main", 1, 5, 9, true), "$URI", strconv.Quote(uri))
			params, _ := json.Marshal(map[string]any{"textDocument": map[string]string{"uri": uri}})
			state.Attempts = []provider.CaptureAttempt{
				{ID: "doc", Method: symbolDoc, Attempted: true, Params: params, Result: []byte("[" + doc + "]")},
				{ID: "call", Method: symbolPrepare, Attempted: true, Result: []byte("[" + call + "]")},
			}
			switch mode {
			case "alias":
				alias := inv.Sources[0]
				alias.File.URI = "file:///explicit-retained-alias.go"
				inv.Sources = append(inv.Sources, alias)
				state.Attempts[1].Result = []byte(strings.ReplaceAll("["+call+"]", strconv.Quote(uri), strconv.Quote(alias.File.URI)))
			case "alternate-selection":
				state.Attempts[1].Result = []byte(strings.ReplaceAll("["+call+"]", `"character":5`, `"character":6`))
			case "other-name-kind":
				state.Attempts[1].Result = []byte(strings.ReplaceAll(strings.ReplaceAll("["+call+"]", `"main"`, `"different"`), `"kind":12`, `"kind":13`))
			case "conflicting-retained-source":
				// Change the second retained binding, not its URI/path identity. The
				// resolver will reject mismatched committed bytes; it must not be
				// mistaken for the selected source merely due to matching digest.
				copy := *inv.Sources[0].Git
				copy.Path = inv.Sources[1].File.Path
				inv.Sources[1].Git = &copy
				state.Attempts[1].Result = []byte(strings.ReplaceAll("["+call+"]", strconv.Quote(uri), strconv.Quote(inv.Sources[1].File.URI)))
			case "unresolved":
				inv.Sources[0].File.URI = "file:///not-the-observed-uri.go"
			case "ambiguous":
				inv.Sources = append(inv.Sources, inv.Sources[0])
			case "missing-source":
				inv.Sources[0].Git = nil
			case "missing-repository":
				inv.GitBefore.Repository = nil
			case "missing-state":
				view.State = nil
			case "missing-invocation":
				view.Invocation = nil
			}
			oracle := exactOccurrenceOracle(t, view)
			scope := capturegit.NewReadScope(ctx)
			defer scope.Close()
			for _, want := range oracle {
				got, err := inspectCaptureOccurrenceView(ctx, view, want.Occurrence, scope)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("P1 binding context differs: %v\ngot=%+v\nwant=%+v", err, got, want)
				}
			}
			if mode == "alias" && (len(oracle[0].Supporting) != 2 || !oracle[0].Readable) {
				t.Fatal("P1 explicit alias fixture did not correlate")
			}
			if mode == "alternate-selection" && !strings.Contains(oracle[0].Correspondence, "ambiguous-name") {
				t.Fatal("P1 alternate selection fixture did not affect correspondence")
			}
		})
	}
	t.Log("P1 exact binding contexts preserve eager correspondence and diagnostics")
}

func TestCaptureExactOccurrenceEqualBytesAndSupport(t *testing.T) {
	for _, supportOnly := range []bool{false, true} {
		t.Run(strconv.FormatBool(supportOnly), func(t *testing.T) {
			responses := symbolResponses()
			responses[symbolOutgoing] = `[{"to":` + strings.ReplaceAll(symbolWire("main", 1, 5, 9, true), "$URI", "$OTHER") + `,"fromRanges":[]}]`
			d, m, _ := captureSymbolFixtureConfigured(t, symbolBody, relationCaps, true, responses, map[string]string{"y.go": symbolBody}, func(s *provider.Scope, p *provider.CapturePlan) {
				if supportOnly {
					s.Roots = []string{"x.go"}
					p.ExplorationRoots = []string{"."}
					p.DownDepth = 2
				}
			})
			ctx := context.Background()
			view, err := InspectCapture(ctx, m, d)
			if err != nil {
				t.Fatal(err)
			}
			var a, b CaptureSymbol
			for _, row := range exactOccurrenceOracle(t, view) {
				if row.Path == "x.go" && a.Occurrence == "" {
					a = row
				}
				if row.Path == "y.go" && b.Occurrence == "" {
					b = row
				}
			}
			if a.Source == nil || b.Source == nil || !b.Readable || a.Source.Blob != b.Source.Blob || *a.Source == *b.Source {
				t.Fatalf("equal-byte distinct-binding/support fixture missing: a=%+v b=%+v", a, b)
			}
			scope := capturegit.NewReadScope(ctx)
			defer scope.Close()
			if _, _, err := ReadCaptureOccurrenceReferenceForInventoryRead(ctx, *view.Manifest.Evidence, d, a.Occurrence, false, scope); err != nil || scope.Stats().Bindings != 1 {
				t.Fatal("P2 equal payload collapsed binding closure", err, scope.Stats())
			}
			got, body, err := ReadCaptureOccurrenceReferenceForInventoryRead(ctx, *view.Manifest.Evidence, d, b.Occurrence, supportOnly, scope)
			if err != nil || !reflect.DeepEqual(got, b) || body.Text != "func main() { run() }" || scope.Stats().Bindings != 2 {
				t.Fatal("P4 explicit selected/support body", err, scope.Stats())
			}
			if supportOnly {
				if b.SourceResolution != "verified-support-source" {
					t.Fatal("support role not retained")
				}
				if _, _, err := ReadCaptureOccurrenceReferenceForInventoryRead(ctx, *view.Manifest.Evidence, d, b.Occurrence, false, scope); err == nil {
					t.Fatal("P4 warm support promoted to selected")
				}
				inv, state := *view.Invocation, *view.State
				state.SupportSources = nil
				view.Invocation, view.State = &inv, &state
				removed, err := inspectCaptureOccurrenceView(ctx, view, b.Occurrence, scope)
				if err != nil || removed.Readable || removed.SourceResolution != "foreign-or-unselected" {
					t.Fatal("P4 removed support reused cached authority", err, removed)
				}
			}
		})
	}
	t.Log("P2 complete binding separates equal payloads")
	t.Log("P4 explicit support and membership survive cache hits")
}

func TestCaptureExactOccurrenceDecodeContext(t *testing.T) {
	_, original := exactOccurrenceFixture(t)
	uri := strconv.Quote(original.Invocation.Sources[0].File.URI)
	doc := symbolWire("main", 1, 5, 9, false)
	call := strings.ReplaceAll(symbolWire("main", 1, 5, 9, true), "$URI", uri)
	flat := `{"name":"main","kind":12,"location":{"uri":` + uri + `,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":21}}}}`
	cases := []struct {
		name, method, result string
		readable             bool
	}{
		{"ancestor", symbolDoc, "[" + strings.TrimSuffix(strings.Replace(doc, `"kind":12`, `"kind":"bad"`, 1), "}") + `,"children":[` + doc + `]}]`, false},
		{"duplicate-children", symbolDoc, "[" + strings.TrimSuffix(doc, "}") + `,"children":[],"children":[` + doc + `]}]`, false},
		{"mixed-array", symbolDoc, "[" + doc + "," + flat + "]", false},
		{"wrapper", symbolIncoming, `[{"from":` + call + `,"fromRanges":[],"fromRanges":[]}]`, false},
		{"wrapper-range", symbolIncoming, `[{"from":` + call + `,"fromRanges":[{"start":null,"end":{"line":1,"character":0,"character":0}}]}]`, false},
		{"opaque", symbolDoc, "[" + strings.TrimSuffix(doc, "}") + `,"extension":{"kind":1,"kind":2}}]`, true},
		{"malformed-unselected", symbolPrepare, "[" + call + ",42]", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view := original
			state := *view.State
			view.State = &state
			params := []byte(`{"textDocument":{"uri":` + uri + `}}`)
			state.Attempts = []provider.CaptureAttempt{{ID: "context", Method: tc.method, Params: params, Attempted: true, Result: []byte(tc.result)}}
			oracle := exactOccurrenceOracle(t, view)
			if len(oracle) == 0 {
				t.Fatal("decode fixture empty")
			}
			scope := capturegit.NewReadScope(context.Background())
			defer scope.Close()
			for i, want := range oracle {
				got, err := inspectCaptureOccurrenceView(context.Background(), view, want.Occurrence, scope)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("P3 full decode context lost: %v got=%+v want=%+v", err, got, want)
				}
				if (tc.name != "malformed-unselected" || i == 0) && got.Readable != tc.readable {
					t.Fatal("P3 inherited/local decode qualification changed")
				}
			}
		})
	}
	t.Log("P3 complete malformed ancestor/wrapper and opaque-field policy retained")
}

func TestCaptureExactOccurrenceIntegrityAndScope(t *testing.T) {
	d, view := exactOccurrenceFixture(t)
	ctx := context.Background()
	want := exactOccurrenceOracle(t, view)[0]
	ref := *view.Manifest.Evidence
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	if _, _, err := ReadCaptureOccurrenceReferenceForInventoryRead(ctx, ref, d, want.Occurrence, false, scope); err != nil {
		t.Fatal(err)
	}
	if scope.Err() != nil {
		t.Fatal("P4 reader closed caller-owned scope")
	}
	for _, mode := range []string{"noncanonical", "foreign", "missing"} {
		token := want.Occurrence
		c, err := decodeCaptureOccurrence(token)
		if err != nil {
			t.Fatal(err)
		}
		switch mode {
		case "noncanonical":
			token += "="
		case "foreign":
			c.Evidence.Bytes++
			token = encodeCaptureOccurrence(c)
		case "missing":
			c.AttemptID = "absent"
			token = encodeCaptureOccurrence(c)
		}
		before := scope.Stats()
		if _, _, err = ReadCaptureOccurrenceReferenceForInventoryRead(ctx, ref, d, token, false, scope); err == nil || scope.Stats().Requests != before.Requests {
			t.Fatal("P3 invalid occurrence resolved bytes", mode, err)
		}
	}
	raw, err := publication.ReadObjectExactContext(ctx, d.Artifacts, CaptureArtifactPrefix, ref)
	if err != nil {
		t.Fatal(err)
	}
	var carrier CaptureCarrier
	if err = json.Unmarshal(raw, &carrier); err != nil {
		t.Fatal(err)
	}
	if len(carrier.Originals.Observations) == 0 {
		t.Fatal("missing global observation fixture")
	}
	unrelated := -1
	for i, attempt := range view.State.Attempts {
		if attempt.Path == "y.go" && attempt.Method == symbolDoc {
			unrelated = i
			break
		}
	}
	if unrelated < 0 {
		t.Fatal("missing unrelated B document original")
	}
	bad := d
	bad.Objects = &readingObjects{Objects: d.Objects, corrupt: carrier.Originals.Observations[unrelated].Params}
	for _, scoped := range []bool{false, true} {
		var body CaptureSourceRange
		if scoped {
			_, body, err = ReadCaptureOccurrenceReferenceForInventoryRead(ctx, ref, bad, want.Occurrence, false, scope)
		} else {
			_, body, err = ReadCaptureOccurrenceReference(ctx, ref, bad, want.Occurrence, false)
		}
		if err == nil || body.Text != "" {
			t.Fatal("P3 unrelated global original bypassed", scoped, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err = ReadCaptureOccurrenceReferenceForInventoryRead(canceled, ref, d, want.Occurrence, false, scope); !errors.Is(err, context.Canceled) {
		t.Fatal("P3 canceled read", err)
	}
	origin, cancelOrigin := context.WithCancel(ctx)
	canceledScope := capturegit.NewReadScope(origin)
	cancelOrigin()
	defer canceledScope.Close()
	if _, err = inspectCaptureOccurrenceView(ctx, view, want.Occurrence, canceledScope); err == nil {
		t.Fatal("P4 helper bypassed canceled scope")
	}
	scope.Close()
	if _, err = inspectCaptureOccurrenceView(ctx, view, want.Occurrence, scope); err == nil {
		t.Fatal("P4 helper bypassed closed scope")
	}
	if scope.Stats().Retained != 0 {
		t.Fatal("P4 closed scope retained bytes")
	}
	t.Log("P3 global originals and canonical token checks retained")
	t.Log("P4 caller ownership, cancellation and cleanup retained")
}
