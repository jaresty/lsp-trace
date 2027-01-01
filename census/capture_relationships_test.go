package census

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/sourceposition"
)

const relationDefinition = "textDocument/definition"
const relationReferences = "textDocument/references"
const relationRange = `{"start":{"line":2,"character":5},"end":{"line":2,"character":8}}`
const relationLocation = `{"uri":$URI,"range":` + relationRange + `}`
const relationCaps = `{"definitionProvider":true,"referencesProvider":true,"callHierarchyProvider":true,"documentSymbolProvider":true}`

func relationshipList(t *testing.T, d Dependencies, m string, q CaptureRelationshipsRequest) CaptureRelationships {
	t.Helper()
	out, err := ListCaptureRelationships(context.Background(), m, d, q)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func relationshipComponent(t *testing.T, row CaptureRelationship, role string, ordinal int) CaptureRelationshipComponent {
	t.Helper()
	for _, c := range row.Components {
		if c.Role == role && c.Ordinal == ordinal {
			return c
		}
	}
	t.Fatalf("missing component %s/%d: %+v", role, ordinal, row)
	return CaptureRelationshipComponent{}
}
func TestCaptureRelationshipsLocations(t *testing.T) {
	for _, tc := range []struct {
		name, method, wire, variant string
		count                       int
	}{
		{"single", relationDefinition, relationLocation, "Location", 1},
		{"duplicates", relationDefinition, "[" + relationLocation + "," + relationLocation + "]", "Location[]", 2},
		{"references", relationReferences, "[" + relationLocation + "]", "Location[]", 1},
		{"links", relationDefinition, `[{"targetUri":$URI,"targetRange":{"start":{"line":2,"character":0},"end":{"line":2,"character":13}},"targetSelectionRange":` + relationRange + `,"originSelectionRange":{"start":{"line":1,"character":14},"end":{"line":1,"character":17}}}]`, "LocationLink[]", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, m, root := captureSymbolFixture(t, symbolBody, `{"definitionProvider":true,"referencesProvider":true}`, true, map[string]string{tc.method: tc.wire})
			if e := os.Remove(filepath.Join(root, "x.go")); e != nil {
				t.Fatal(e)
			}
			out := relationshipList(t, d, m, CaptureRelationshipsRequest{})
			if len(out.Occurrences) != tc.count || len(out.Availability) != 4 {
				t.Fatalf("P1 independent facets: %+v", out)
			}
			seen := map[string]bool{}
			for _, row := range out.Occurrences {
				if row.Variant != tc.variant || row.Query.URI == "" || row.Query.Position == nil || row.Query.Item != nil {
					t.Fatalf("P2 query/variant: %+v", row)
				}
				if tc.method == relationReferences && (row.Query.IncludeDeclaration == nil || !*row.Query.IncludeDeclaration) {
					t.Fatal("P2 includeDeclaration lost")
				}
				if seen[row.Occurrence] {
					t.Fatal("P3 duplicate row token")
				}
				seen[row.Occurrence] = true
				inspected, e := InspectCaptureRelationship(context.Background(), m, d, row.Occurrence)
				if e != nil || !reflect.DeepEqual(inspected.Relationship, row) {
					t.Fatal("P3 inspect exact row", e)
				}
				for _, c := range row.Components {
					if c.Symbol != nil || !c.Readable {
						t.Fatalf("P2 location fabricated symbol or unreadable: %+v", c)
					}
					page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "relationship", Relationship: c.Token}})
					if e != nil || page.Relationship == nil || page.Relationship.Component.Token != c.Token || page.Source == nil || len(page.Parts) != 1 {
						t.Fatal("P4 source composition", e)
					}
					want := "run"
					if c.Role == "target" {
						want = "func run() {}"
					}
					if page.Parts[0].Text != want {
						t.Fatalf("P4 exact role text %s %q", c.Role, page.Parts[0].Text)
					}
					replay, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: page.Replay, Size: 9})
					if e != nil || replay.Revision != page.Revision || !reflect.DeepEqual(replay.Relationship, page.Relationship) {
						t.Fatal("P4 replay provenance", e)
					}
				}
			}
			zero := relationshipList(t, d, m, CaptureRelationshipsRequest{Method: "incoming"})
			if len(zero.Occurrences) != 0 || !reflect.DeepEqual(zero.Availability, out.Availability) {
				t.Fatal("P1 zero filter lost availability")
			}
		})
	}
}

func TestCaptureRelationshipsDirection(t *testing.T) {
	responses := symbolResponses()
	// The original query's Path is x.go; the exact prepared item is in y.go.
	responses[symbolPrepare] = "[" + strings.ReplaceAll(symbolWire("main", 1, 5, 9, true), "$URI", "$OTHER") + "]"
	site := `{"start":{"line":1,"character":14},"end":{"line":1,"character":17}}`
	responses[symbolIncoming] = `[{"from":` + symbolWire("main", 1, 5, 9, true) + `,"fromRanges":[` + site + `,` + site + `]}]`
	responses[symbolOutgoing] = `[{"to":` + symbolWire("run", 2, 5, 8, true) + `,"fromRanges":[` + site + `]}]`
	d, m, root := captureSymbolFixtureFiles(t, symbolBody, relationCaps, true, responses, map[string]string{"y.go": symbolBody})
	for _, name := range []string{"x.go", "y.go"} {
		if e := os.Remove(filepath.Join(root, name)); e != nil {
			t.Fatal(e)
		}
	}
	out := relationshipList(t, d, m, CaptureRelationshipsRequest{})
	if len(out.Occurrences) != 2 {
		t.Fatalf("P2 direction rows %d", len(out.Occurrences))
	}
	symbols := symbolList(t, d, m, CaptureSymbolsRequest{})
	for _, row := range out.Occurrences {
		caller := relationshipComponent(t, row, "caller", 0)
		callee := relationshipComponent(t, row, "callee", 0)
		site0 := relationshipComponent(t, row, "call-site", 0)
		// Attempt path binds the dispatched item source; Query retains the explicit seed index.
		if row.Locator.Path != "y.go" || row.Locator.Query != 0 || row.Query.Item == nil || row.Query.Item.Path != "y.go" {
			t.Fatalf("P2 prepared endpoint: %+v", row.Query)
		}
		if row.Locator.Method == symbolIncoming {
			if caller.Path != "x.go" || callee.Path != "y.go" || site0.Path != "x.go" {
				t.Fatal("P2 incoming reversed or site wrong URI")
			}
			site1 := relationshipComponent(t, row, "call-site", 1)
			if site1.Token == site0.Token || *site1.Range != *site0.Range {
				t.Fatal("P3 duplicate sites merged")
			}
		} else if caller.Path != "y.go" || callee.Path != "x.go" || site0.Path != "y.go" {
			t.Fatal("P2 outgoing reversed or used attempt path")
		}
		for _, c := range []CaptureRelationshipComponent{caller, callee} {
			found := false
			for _, s := range symbols.Occurrences {
				if c.Symbol != nil && c.Symbol.Occurrence == s.Occurrence && c.Symbol.Subject == s.Subject && s.Subject != "" {
					found = true
				}
			}
			if !found {
				t.Fatal("P2 existing subject/occurrence not preserved")
			}
		}
		page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "relationship", Relationship: site0.Token}})
		if e != nil || page.Parts[0].Text != "run" || page.Relationship.Component.Path != site0.Path {
			t.Fatal("P4 call site shared reader", e)
		}
	}
}

func TestCaptureRelationshipsAvailability(t *testing.T) {
	for _, tc := range []struct {
		name, caps, wire, want, support string
		planned                         bool
	}{
		{"null", `{"definitionProvider":true}`, "null", "null", "supported", true},
		{"empty", `{"definitionProvider":true}`, "[]", "empty-array", "supported", true},
		{"error", `{"definitionProvider":true}`, "RPC_ERROR", "absent", "supported", true},
		{"unsupported", `{"definitionProvider":false}`, "[]", "absent", "unsupported", true},
		{"unknown", `{"definitionProvider":null}`, "[]", "absent", "unknown", true},
		{"unadvertised", `{}`, "[]", "absent", "unadvertised", true},
		{"no-plan", `{"definitionProvider":true}`, "[]", "", "supported", false},
		{"malformed", `{"definitionProvider":true}`, `[{"uri":$URI}]`, "malformed", "supported", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, m, _ := captureSymbolFixture(t, symbolBody, tc.caps, tc.planned, map[string]string{relationDefinition: tc.wire})
			out := relationshipList(t, d, m, CaptureRelationshipsRequest{})
			av := out.Availability[0]
			if av.Support != tc.support {
				t.Fatalf("P1 support %q", av.Support)
			}
			if !tc.planned {
				if len(av.Attempts) != 1 || av.Attempts[0].Attempted || av.Attempts[0].Reason != "no-query-plan" || av.Attempts[0].RawResult != "absent" {
					t.Fatal("P1 no-plan became empty success")
				}
				return
			}
			if len(av.Attempts) != 1 || av.Attempts[0].RawResult != tc.want {
				t.Fatalf("P1 raw result: %+v", av)
			}
			if tc.want == "null" || tc.want == "empty-array" {
				if av.Attempts[0].Outcome != "empty" {
					t.Fatal("P1 original outcome changed")
				}
			}
			if tc.want == "malformed" && (len(out.Occurrences) != 1 || len(out.Occurrences[0].Diagnostics) == 0) {
				t.Fatal("P1 malformed observation hidden")
			}
			if tc.name == "error" && av.Attempts[0].Error == "" {
				t.Fatal("P1 RPC error lost")
			}
		})
	}
}

func TestCaptureRelationshipsTokensAndFailures(t *testing.T) {
	d, m, root := captureSymbolFixture(t, symbolBody, `{"definitionProvider":true}`, true, map[string]string{relationDefinition: relationLocation})
	all := relationshipList(t, d, m, CaptureRelationshipsRequest{})
	row := all.Occurrences[0]
	c := row.Components[0]
	for _, q := range []CaptureRelationshipsRequest{{Method: "bogus"}, {Method: relationDefinition}, {Attempt: "missing"}} {
		if _, e := ListCaptureRelationships(context.Background(), m, d, q); e == nil {
			t.Fatal("P1 invalid filter accepted")
		}
	}
	if _, e := InspectCaptureRelationship(context.Background(), m, d, c.Token); e == nil {
		t.Fatal("P3 component accepted as row")
	}
	for _, bad := range []string{row.Occurrence + "=", base64.RawURLEncoding.EncodeToString([]byte(`{}`))} {
		if _, e := InspectCaptureRelationship(context.Background(), m, d, bad); e == nil {
			t.Fatal("P3 noncanonical token accepted")
		}
	}
	token, e := decodeCaptureRelationshipToken(row.Occurrence)
	if e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*captureRelationshipToken){func(v *captureRelationshipToken) { v.Evidence.Bytes++ }, func(v *captureRelationshipToken) { v.AttemptID = "missing" }, func(v *captureRelationshipToken) { v.ResultPath[0].Index = 99 }} {
		changed := token
		changed.ResultPath = append([]CaptureSymbolStep(nil), token.ResultPath...)
		mutate(&changed)
		if _, e := InspectCaptureRelationship(context.Background(), m, d, encodeCaptureRelationshipToken(changed)); e == nil {
			t.Fatal("P3 stale token accepted")
		}
	}
	d2, m2, _ := captureSymbolFixture(t, symbolBody, `{"definitionProvider":true}`, true, map[string]string{relationDefinition: relationLocation})
	if _, e := InspectCaptureRelationship(context.Background(), m2, d2, row.Occurrence); e == nil {
		t.Fatal("P3 crosscapture accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p, e := ReadCaptureReading(ctx, m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "relationship", Relationship: c.Token}}); e == nil || len(p.Parts) != 0 {
		t.Fatal("P4 canceled page succeeded")
	}
	t.Setenv("PATH", "")
	unavailable := relationshipList(t, d, m, CaptureRelationshipsRequest{})
	if len(unavailable.Occurrences) != 1 || unavailable.Occurrences[0].Components[0].Readable {
		t.Fatal("P4 missing Git lost observation or produced readable source")
	}
	if _, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "relationship", Relationship: c.Token}}); e == nil || !strings.Contains(e.Error(), "git") {
		t.Fatal("P4 missing Git cause", e)
	}
	_ = root
}

func TestCaptureRelationshipsHostileWire(t *testing.T) {
	for _, wire := range []string{
		`[{"from":` + symbolWire("main", 1, 5, 9, true) + `,"to":` + symbolWire("run", 2, 5, 8, true) + `,"fromRanges":[]}]`,
		`[{"from":` + symbolWire("main", 1, 5, 9, true) + `,"fromRanges":[],"fromRanges":[]}]`,
		`[{"from":` + symbolWire("main", 1, 5, 9, true) + `,"fromRanges":[{"start":{"line":1,"line":2,"character":0},"end":{"line":1,"character":1}}]}]`,
	} {
		t.Run(wire[:20], func(t *testing.T) {
			responses := symbolResponses()
			responses[symbolIncoming] = wire
			d, m, _ := captureSymbolFixture(t, symbolBody, relationCaps, true, responses)
			out := relationshipList(t, d, m, CaptureRelationshipsRequest{Method: "incoming"})
			if len(out.Occurrences) != 1 || len(out.Occurrences[0].Diagnostics) == 0 {
				t.Fatal("P2 hostile wrapper not retained/diagnosed")
			}
			for _, c := range out.Occurrences[0].Components {
				if c.Readable {
					t.Fatal("P4 malformed interpreted wrapper lent source authority")
				}
			}
		})
	}
}

func TestCaptureRelationshipsPrivateQualification(t *testing.T) {
	d, m, _ := captureSymbolFixture(t, symbolBody, `{"definitionProvider":true}`, true, map[string]string{relationDefinition: relationLocation})
	view, e := InspectCapture(context.Background(), m, d)
	if e != nil {
		t.Fatal(e)
	}
	// Private consumer controls: these do not relax or establish public replay admission.
	for _, tc := range []struct {
		name   string
		change func(*CaptureInspection)
		cause  string
	}{
		{"digest", func(v *CaptureInspection) { v.Invocation.Sources[0].Git.Digest = "sha256:" + strings.Repeat("0", 64) }, "digest/length mismatch"},
		{"length", func(v *CaptureInspection) { v.Invocation.Sources[0].Git.ByteLength++ }, "digest/length mismatch"},
		{"encoding", func(v *CaptureInspection) { v.State.Encoding = "unknown" }, "unsupported replay-established"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(view)
			var v CaptureInspection
			if e := json.Unmarshal(raw, &v); e != nil {
				t.Fatal(e)
			}
			tc.change(&v)
			out, e := listCaptureRelationshipsView(context.Background(), v, CaptureRelationshipsRequest{})
			if e != nil {
				t.Fatal(e)
			}
			c := out.Occurrences[0].Components[0]
			if c.Readable || !strings.Contains(strings.Join(c.Limitations, ";"), tc.cause) {
				t.Fatalf("P4 %s expected specific cause: %+v", tc.name, c)
			}
		})
	}
	// A cutoff with no retained relationship attempts cannot become an empty success.
	view.State.Attempts = nil
	view.State.Phase = "querying"
	view.State.ContextStop = provider.CaptureContextStop("canceled")
	out, e := listCaptureRelationshipsView(context.Background(), view, CaptureRelationshipsRequest{})
	if e != nil || out.Phase != "querying" || out.ContextStop != view.State.ContextStop {
		t.Fatal("P1 cutoff context lost", e)
	}
	for _, av := range out.Availability {
		if av.Observation != "no-attempt-retained" || len(av.Attempts) != 0 {
			t.Fatal("P1 cutoff manufactured successful empty")
		}
	}
}

func TestCaptureRelationshipsSourceBoundaries(t *testing.T) {
	for _, tc := range []struct{ name, wire, cause string }{
		{"foreign", `{"uri":"file:///foreign/x.go","range":` + relationRange + `}`, "exactly one selected"},
		{"bounds", `{"uri":$URI,"range":{"start":{"line":999,"character":0},"end":{"line":999,"character":1}}}`, ""},
		{"containment", `[{"targetUri":$URI,"targetRange":{"start":{"line":2,"character":0},"end":{"line":2,"character":1}},"targetSelectionRange":` + relationRange + `}]`, "outside reported extent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, m, _ := captureSymbolFixture(t, symbolBody, `{"definitionProvider":true}`, true, map[string]string{relationDefinition: tc.wire})
			out := relationshipList(t, d, m, CaptureRelationshipsRequest{})
			if len(out.Occurrences) != 1 {
				t.Fatal("P2 limited observation missing")
			}
			for _, c := range out.Occurrences[0].Components {
				if c.Readable || c.Symbol != nil || len(c.Limitations) == 0 || !strings.Contains(strings.Join(c.Limitations, ";"), tc.cause) {
					t.Fatalf("P4 unavailable component %+v", c)
				}
				if p, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "relationship", Relationship: c.Token}}); e == nil || len(p.Parts) != 0 {
					t.Fatal("P4 unavailable source returned page")
				}
			}
		})
	}
	d, m, root := captureSymbolFixture(t, symbolBody, `{"definitionProvider":true}`, true, map[string]string{relationDefinition: relationLocation})
	c := relationshipList(t, d, m, CaptureRelationshipsRequest{}).Occurrences[0].Components[0]
	page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "relationship", Relationship: c.Token}})
	if e != nil {
		t.Fatal(e)
	}
	changed := CaptureReadingSelection{Mode: "relationship", Relationship: c.Token + "x"}
	if _, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: page.Replay, Selection: &changed}); e == nil {
		t.Fatal("P3 changed selection accepted")
	}
	cursor, e := decodeCaptureReadingCursor(page.Replay)
	if e != nil {
		t.Fatal(e)
	}
	cursor.Revision = strings.Repeat("0", 64)
	if _, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: encodeCaptureReadingCursor(cursor)}); e == nil {
		t.Fatal("P3 stale reading revision accepted")
	}
	blob := filepath.Join(root, ".git", "objects", c.Source.Blob[:2], c.Source.Blob[2:])
	saved, e := os.ReadFile(blob)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(blob); e != nil {
		t.Fatal(e)
	}
	unavailable := relationshipList(t, d, m, CaptureRelationshipsRequest{}).Occurrences[0].Components[0]
	if unavailable.Readable || !strings.Contains(strings.Join(unavailable.Limitations, ";"), "capturegit: missing blob object") {
		t.Fatalf("P4 missing blob specific cause: %+v", unavailable)
	}
	if p, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: page.Replay}); e == nil || !strings.Contains(e.Error(), "capturegit: missing blob object") || len(p.Parts) != 0 {
		t.Fatal("P4 fresh replay ignored missing blob", e)
	}
	if e = os.WriteFile(blob, saved, 0600); e != nil {
		t.Fatal(e)
	}
	restored, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: page.Replay})
	if e != nil || !reflect.DeepEqual(restored, page) {
		t.Fatal("P4 restored source/replay changed", e)
	}
}

func TestCaptureRelationshipsSelfCallAndConflicts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		callStart uint32
		conflict  bool
	}{
		{"nested-compatible", 0, false},
		{"crossing-conflict", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responses := symbolResponses()
			mainCall := symbolWire("main", 1, 5, 9, true)
			if tc.callStart == 1 {
				// Change only the outer range; keep the exact selection at [1:5,1:9].
				mainCall = strings.Replace(mainCall, `"range":{"start":{"line":1,"character":0}`, `"range":{"start":{"line":1,"character":1}`, 1)
			}
			responses[symbolPrepare] = "[" + mainCall + "]"
			responses[symbolIncoming] = "[]"
			responses[symbolOutgoing] = `[{"to":` + mainCall + `,"fromRanges":[]},{"to":` + mainCall + `,"fromRanges":[]}]`
			// [1:0,1:20] is nested in [1:0,1:21], but crosses [1:1,1:21].
			// All extents are source-valid and contain the same exact selection.
			responses[symbolDoc] = strings.Replace(responses[symbolDoc], `"character":21}`, `"character":20}`, 1)
			d, m, _ := captureSymbolFixture(t, symbolBody, relationCaps, true, responses)
			out := relationshipList(t, d, m, CaptureRelationshipsRequest{})
			if len(out.Occurrences) != 2 || out.Occurrences[0].Occurrence == out.Occurrences[1].Occurrence {
				t.Fatal("P2 duplicated selfcall lost")
			}
			callRange := sourceposition.Range{Start: sourceposition.Position{Line: 1, Character: tc.callStart}, End: sourceposition.Position{Line: 1, Character: 21}}
			docRange := sourceposition.Range{Start: sourceposition.Position{Line: 1}, End: sourceposition.Position{Line: 1, Character: 20}}
			selection := sourceposition.Range{Start: sourceposition.Position{Line: 1, Character: 5}, End: sourceposition.Position{Line: 1, Character: 9}}
			subject := ""
			for _, row := range out.Occurrences {
				if row.Locator.Method != symbolOutgoing {
					t.Fatal("P2 manufactured reverse observation")
				}
				for _, role := range []string{"caller", "callee"} {
					c := relationshipComponent(t, row, role, 0)
					if c.Symbol == nil || c.Symbol.Subject == "" {
						t.Fatalf("P2 missing exact subject: %+v", c)
					}
					if subject == "" {
						subject = c.Symbol.Subject
					}
					if c.Symbol.Subject != subject || (len(c.Symbol.Conflicts) != 0) != tc.conflict {
						t.Fatalf("P2 exact subject/conflict lost for %s: %+v", role, c.Symbol)
					}
					if tc.conflict && !reflect.DeepEqual(c.Symbol.Conflicts, []string{"same subject has non-nested reported outer extents; no canonical extent"}) {
						t.Fatalf("P2 wrong conflict kind for %s: %v", role, c.Symbol.Conflicts)
					}
					if !c.Readable || !c.Symbol.Readable || c.Range == nil || *c.Range != callRange || c.SelectionRange == nil || *c.SelectionRange != selection {
						t.Fatalf("P4 original component range/readability lost for %s: %+v", role, c)
					}
					page, err := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "relationship", Relationship: c.Token}})
					if err != nil || len(page.Parts) != 1 || page.Parts[0].Text != "func main() { run() }"[tc.callStart:] {
						t.Fatalf("P4 original component reading lost for %s: %+v, %v", role, page, err)
					}
				}
			}
			// Inspect the original observations, not a manufactured canonical extent.
			counts := map[string]int{}
			for _, s := range symbolList(t, d, m, CaptureSymbolsRequest{}).Occurrences {
				if s.Name != "main" {
					continue
				}
				want := callRange
				if s.Locator.Method == symbolDoc {
					want = docRange
				}
				if s.Subject != subject || !s.Readable || s.Range == nil || *s.Range != want || s.SelectionRange == nil || *s.SelectionRange != selection || (len(s.Conflicts) != 0) != tc.conflict {
					t.Fatalf("P2 original symbol extent/selection/conflict lost: %+v", s)
				}
				counts[s.Locator.Method]++
			}
			if !reflect.DeepEqual(counts, map[string]int{symbolDoc: 1, symbolPrepare: 1, symbolOutgoing: 2}) {
				t.Fatalf("P2 original main observations lost: %v", counts)
			}
		})
	}
}

func TestCaptureRelationshipsPrivateCoordinates(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     []byte
		encoding string
		end      uint32
		cause    string
	}{
		{"invalid-utf8", []byte{'x', '\n', 0xff}, "utf-16", 1, "UTF-8"},
		{"split-code-unit", []byte("😀"), "utf-16", 1, ""},
		{"utf8-mid-codepoint", []byte("😀"), "utf-8", 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Selected-source unit control; no fabricated provider admission.
			d, m, _ := sourceFixture(t, tc.body, false)
			v, e := InspectCapture(context.Background(), m, d)
			if e != nil {
				t.Fatal(e)
			}
			c := CaptureRelationshipComponent{URI: v.Invocation.Sources[0].File.URI, Range: &sourceposition.Range{End: sourceposition.Position{Character: tc.end}}, Encoding: tc.encoding}
			qualifyCaptureRelationshipComponent(context.Background(), v, &c)
			if c.Readable || len(c.Limitations) == 0 || !strings.Contains(strings.Join(c.Limitations, ";"), tc.cause) {
				t.Fatalf("P4 invalid source coordinate accepted: %+v", c)
			}
		})
	}
}

func TestCaptureRelationshipSelectionContract(t *testing.T) {
	var s CaptureReadingSelection
	if err := json.Unmarshal([]byte(`{"Mode":"relationship","Source":null,"Relationship":"component"}`), &s); err != nil {
		t.Fatal(err)
	}
	if !validCaptureReadingSelection(s) {
		t.Fatal("P4 relationship component selection must compose shared reading")
	}
}
