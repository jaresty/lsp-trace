package structure

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/sourceobject"
)

func TestCaptureProjectionRoots(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if len(out.Roots) != 4 {
		t.Fatalf("P2 seed denominator includes duplicates: %d", len(out.Roots))
	}
	for i, want := range []string{"ELIGIBLE", "ELIGIBLE", "ELIGIBLE", "UNRESOLVED"} {
		r := out.Roots[i]
		if r.Seed != i || r.Disposition != want || len(r.Traversals) != 2 {
			t.Fatalf("P2 seed %d: %+v", i, r)
		}
		if want == "ELIGIBLE" && (r.Subject == "" || r.ExtentOccurrence == "" || len(r.Candidates) == 0) {
			t.Fatalf("P2 exact root/extent missing: %+v", r)
		}
	}
	if out.Roots[0].Subject != out.Roots[2].Subject || !reflect.DeepEqual(out.Roots[0].Operations, out.Roots[2].Operations) {
		t.Fatal("P2 reused original operations must bind duplicate seed independently")
	}
	extra := captureNamed(t, out, "extra")
	support := captureNamed(t, out, "e")
	for _, r := range out.Roots {
		if r.Subject == extra.Subject || r.Subject == support.Subject {
			t.Fatal("P2 unseeded/support promoted")
		}
	}
	for _, o := range out.Occurrences {
		if o.Symbol.Subject == support.Subject && (!o.SupportSource || o.SelectedFile || len(o.Seeds) != 0) {
			t.Fatal("P2 support role lost")
		}
		if o.Symbol.Subject == extra.Subject && (!o.SelectedFile || o.SupportSource || len(o.Seeds) != 0) {
			t.Fatal("P2 selected-file is not explicit seed")
		}
	}
	if out.Plan == nil || out.Plan.DownDepth != 1 || len(out.SymbolAvailability) == 0 || len(out.RelationshipAvailability) == 0 || len(out.Anchors) == 0 || len(out.SupportSources) != 1 {
		t.Fatal("P2 acquisition bounds/availability missing")
	}
	unavailable := false
	frontier := false
	for _, av := range out.RelationshipAvailability {
		for _, a := range av.Attempts {
			if a.Error != "" {
				unavailable = true
			}
		}
	}
	for _, tr := range out.Traversals {
		if tr.Reason == "depth-frontier" {
			frontier = true
		}
	}
	if !unavailable || !frontier {
		t.Fatal("P2 unavailable channel/frontier was lost")
	}
}

func TestCaptureProjectionSelectors(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{conflict: true})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if out.Roots[0].Disposition != "CONFLICTING_EXTENT" || out.Roots[2].Disposition != "CONFLICTING_EXTENT" || out.Roots[0].ExtentOccurrence != "" {
		t.Fatal("P2 subject identity selected a conflicting outer extent")
	}
	if out.Disposition != "INSUFFICIENT" || out.Reason != "NO_ELIGIBLE_ROOTS" || out.Numerical == nil {
		t.Fatal("P2 no eligible roots must not erase actual math or create eligible groups")
	}
	a := captureNamed(t, out, "a")
	var tokens []string
	for _, o := range out.Occurrences {
		if o.Symbol.Subject == a.Subject {
			tokens = append(tokens, o.Symbol.Occurrence)
		}
	}
	if len(tokens) < 2 {
		t.Fatal("P2 conflict occurrence fixture")
	}
	for _, token := range tokens[:2] {
		explicit := captureDerived(t, d, ref, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{token}})
		if explicit.Numerical != nil || len(explicit.Communities) != 0 || len(explicit.Nodes) != 0 || len(explicit.Selections) != 1 || explicit.Selections[0].Subject != a.Subject {
			t.Fatal("P2 explicit occurrence created a partition or lost selected subject")
		}
		symbol, source, err := census.ReadCaptureOccurrenceReference(context.Background(), ref, d, token, false)
		if err != nil || source.Text == "" || *symbol.Range != explicit.Selections[0].Extent {
			t.Fatalf("P2 explicitly chosen conflicting extent unreadable: %v", err)
		}
	}
	support := captureNamed(t, out, "e")
	for _, request := range []CaptureRequest{
		{Mode: CaptureSubjects, Occurrences: []string{tokens[0], tokens[1]}},
		{Mode: CaptureSubjects, Occurrences: []string{tokens[0], tokens[0]}},
		{Mode: CaptureSubjects, Occurrences: []string{support.Occurrence}},
		{Mode: CaptureSubjects, Occurrences: []string{"fabricated"}},
		{Mode: CaptureSubjects},
		{Mode: CaptureCommunities, Occurrences: []string{tokens[0]}},
		{Mode: "legacy"},
	} {
		if got, err := DeriveCapture(context.Background(), ref, d, request); err == nil || got.Version != "" {
			t.Fatalf("P2 incompatible/duplicate/support selector accepted: %+v %v", request, err)
		}
	}
	rootFree := false
	for _, c := range out.Communities {
		if !c.DescriptionEligible {
			rootFree = true
			if len(c.Seeds) != 0 {
				t.Fatal("P2 root-free group received seeds")
			}
		}
	}
	if !rootFree {
		t.Fatal("P2 no root-free component disposition")
	}
}

func TestCaptureProjectionAmbiguityAndFlat(t *testing.T) {
	t.Run("ambiguous", func(t *testing.T) {
		d, ref, _, _ := projectionFixture(t, projectionOptions{ambiguous: true})
		out := captureDerived(t, d, ref, CaptureRequest{})
		if out.Roots[0].Disposition != "AMBIGUOUS" || len(out.Roots[0].Subjects) != 2 {
			t.Fatalf("P2 ambiguous root collapsed: %+v", out.Roots[0])
		}
		a := captureNamed(t, out, "a")
		if _, err := DeriveCapture(context.Background(), ref, d, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{a.Occurrence}}); err == nil {
			t.Fatal("P2 ambiguous source subject selected")
		}
	})
	t.Run("flat", func(t *testing.T) {
		d, ref, _, _ := projectionFixture(t, projectionOptions{flat: true, noPlan: true})
		out := captureDerived(t, d, ref, CaptureRequest{})
		if len(out.Roots) != 0 || out.Numerical != nil || out.Reason != "NO_ELIGIBLE_ENDPOINTS" || len(out.Occurrences) != 1 {
			t.Fatalf("P2 nil plan expanded file symbols: %s roots=%d", out.Reason, len(out.Roots))
		}
		if _, err := DeriveCapture(context.Background(), ref, d, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{out.Occurrences[0].Symbol.Occurrence}}); err == nil {
			t.Fatal("P2 flat occurrence selected")
		}
	})
}

func TestCaptureProjectionSupportOnly(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{supportOnly: true})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if out.Roots[3].Disposition != "INELIGIBLE" {
		t.Fatalf("P2 reached support promoted: %+v", out.Roots[3])
	}
	f := captureNamed(t, out, "f")
	g := captureNamed(t, out, "g")
	found := false
	for _, c := range out.Communities {
		contains := false
		for _, m := range c.Members {
			if m == f.Subject || m == g.Subject {
				contains = true
			}
		}
		if contains {
			found = true
			if len(c.Members) != 2 || c.DescriptionEligible || len(c.Seeds) != 0 || c.Disposition != "NO_ELIGIBLE_ROOT" {
				t.Fatalf("P2 support-only description eligibility: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("P3 numerical support-only component disappeared")
	}
}

func TestCaptureProjectionSelectedOrigin(t *testing.T) {
	for _, ambiguous := range []bool{false, true} {
		name := "unique"
		if ambiguous {
			name = "ambiguous-anchor"
		}
		t.Run(name, func(t *testing.T) {
			d, ref, _, _ := projectionFixture(t, projectionOptions{crossSelected: true, originConflict: ambiguous})
			out := captureDerived(t, d, ref, CaptureRequest{})
			if ambiguous {
				if out.Roots[3].Disposition != "AMBIGUOUS" || len(out.Roots[3].Subjects) != 2 {
					t.Fatal("P2 originating occurrence hid competing source-selection identity")
				}
				return
			}
			f := captureNamed(t, out, "f")
			if out.Roots[3].Disposition != "ELIGIBLE" || out.Roots[3].Subject != f.Subject || out.Roots[3].Query.Path == f.Path || len(out.SupportSources) != 0 {
				t.Fatalf("P2 selected origin must stay distinct from query file: disposition=%s query=%s subject=%s", out.Roots[3].Disposition, out.Roots[3].Query.Path, f.Path)
			}
		})
	}
}

func TestCaptureProjectionInsufficient(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{noUnits: true})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if out.Disposition != "INSUFFICIENT" || out.Reason != "NO_POSITIVE_UNITS" || out.Numerical != nil || len(out.Communities) != 0 || len(out.Nodes) == 0 {
		t.Fatalf("P3 fabricated singleton fallback: %s %s", out.Disposition, out.Reason)
	}
	a := captureNamed(t, out, "a")
	explicit := captureDerived(t, d, ref, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{a.Occurrence}})
	if explicit.Disposition != "PROVISIONAL" || explicit.Numerical != nil || len(explicit.Selections) != 1 {
		t.Fatal("P2 explicit mode required positive graph")
	}
}

func TestCaptureProjectionUnseededExplicit(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{noPlan: true})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if len(out.Roots) != 0 || len(out.Nodes) != 0 || out.Numerical != nil || out.Reason != "NO_ELIGIBLE_ENDPOINTS" {
		t.Fatal("P2 document symbols manufactured seed roots")
	}
	extra := captureNamed(t, out, "extra")
	explicit := captureDerived(t, d, ref, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{extra.Occurrence}})
	if len(explicit.Selections) != 1 || explicit.Selections[0].Subject != extra.Subject || explicit.Numerical != nil {
		t.Fatal("P2 explicit subject incorrectly required a seed plan or partition")
	}
}

func TestCaptureProjectionOriginalUnits(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options projectionOptions
		ab, ba  string
	}{
		{"distinct-result-rows", projectionOptions{duplicateRows: true}, "5", "1"},
		{"independent-incoming", projectionOptions{incoming: true}, "3", "2"},
		{"location-link", projectionOptions{link: true}, "3", "1"},
		{"global-duplicate-denial", projectionOptions{hostile: true}, "1", "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, ref, _, _ := projectionFixture(t, tc.options)
			out := captureDerived(t, d, ref, CaptureRequest{})
			a, b := captureNamed(t, out, "a"), captureNamed(t, out, "b")
			pairs := map[[2]string]string{}
			for _, p := range out.Numerical.Pairs {
				pairs[[2]string{p.From, p.To}] = p.Numerator
			}
			if pairs[[2]string{a.Subject, b.Subject}] != tc.ab || pairs[[2]string{b.Subject, a.Subject}] != tc.ba {
				t.Fatalf("P3 original directed units: %+v", out.Numerical.Pairs)
			}
			seen := map[string]bool{}
			for _, u := range out.Units {
				if seen[u.ID] {
					t.Fatal("P3 duplicate unit identity")
				}
				seen[u.ID] = true
			}
		})
	}
}

func TestCaptureProjectionQualification(t *testing.T) {
	d, ref, root, manifest := projectionFixture(t, projectionOptions{})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if out.Authority != 0 || out.Accepted || out.Completeness != "UNKNOWN" || out.Absence != "PROHIBITED" || out.AnalyzedVersion != "ANALYZED_VERSION_UNVERIFIED" {
		t.Fatal("P1 qualification ceiling changed")
	}
	// Removal of mutable manifests/source files must not affect exact Git reading.
	for _, path := range []string{manifest, filepath.Join(root, "x.go"), filepath.Join(root, "y.go")} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	after := captureDerived(t, d, ref, CaptureRequest{})
	if !reflect.DeepEqual(out, after) {
		t.Fatal("P1 mutable manifest/workspace affected exact projection")
	}
	a := captureNamed(t, out, "a")
	blob := filepath.Join(root, ".git", "objects", a.Source.Blob[:2], a.Source.Blob[2:])
	raw, err := os.ReadFile(blob)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(blob); err != nil {
		t.Fatal(err)
	}
	missing := captureDerived(t, d, ref, CaptureRequest{})
	if missing.Numerical != nil || missing.Roots[0].Disposition != "SOURCE_UNAVAILABLE" || missing.Disposition != "INSUFFICIENT" {
		t.Fatal("P1 missing blob reused qualified source")
	}
	if !missing.Occurrences[0].SelectedFile {
		t.Fatal("P1 unavailable source lost selected-file provenance")
	}
	if err = RevalidateCapture(context.Background(), out, d); err == nil {
		t.Fatal("P1 missing source reopened stale qualification")
	}
	if err = os.WriteFile(blob, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Run("missing-git", func(t *testing.T) {
		t.Setenv("PATH", "")
		missing := captureDerived(t, d, ref, CaptureRequest{})
		if missing.Numerical != nil || missing.Roots[0].Disposition != "SOURCE_UNAVAILABLE" {
			t.Fatal("P1 missing Git fabricated source")
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled, err := DeriveCapture(ctx, ref, d, CaptureRequest{})
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(canceled, CaptureResult{}) {
		t.Fatalf("P1 cancellation returned partial success: %v", err)
	}
	changed := ref
	changed.Bytes++
	if got, err := DeriveCapture(context.Background(), changed, d, CaptureRequest{}); err == nil || got.Version != "" {
		t.Fatal("P1 exact reference length not checked")
	}
	changed = ref
	changed.ID = strings.Repeat("0", len(ref.ID))
	if got, err := DeriveCapture(context.Background(), changed, d, CaptureRequest{}); err == nil || got.Version != "" {
		t.Fatal("P1 exact reference ID not checked")
	}
	if _, err := DeriveCapture(context.Background(), census.Reference{}, d, CaptureRequest{}); err == nil {
		t.Fatal("P1 empty reference accepted")
	}
}

func captureClone(t *testing.T, out CaptureResult) CaptureResult {
	t.Helper()
	var clone CaptureResult
	if err := json.Unmarshal(canonical(out), &clone); err != nil {
		t.Fatal(err)
	}
	return clone
}
func TestCaptureProjectionRevision(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if again := captureDerived(t, d, ref, CaptureRequest{}); !reflect.DeepEqual(out, again) {
		t.Fatal("P4 repeated projection nondeterministic")
	}
	unsealed := captureClone(t, out)
	unsealed.Revision = sourceobject.Identity{}
	raw := canonical(unsealed)
	if out.Revision.Digest != digest(raw) || out.Revision.ByteLength != uint64(len(raw)) {
		t.Fatal("P4 complete deterministic digest/length missing")
	}
	if err := RevalidateCapture(context.Background(), out, d); err != nil {
		t.Fatal(err)
	}
	a, c := captureNamed(t, out, "a"), captureNamed(t, out, "c")
	explicitA := captureDerived(t, d, ref, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{a.Occurrence}})
	explicitC := captureDerived(t, d, ref, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{c.Occurrence}})
	if explicitA.Revision == explicitC.Revision || explicitA.Revision == out.Revision {
		t.Fatal("P4 selector not revision bound")
	}
	if err := RevalidateCapture(context.Background(), explicitA, d); err != nil {
		t.Fatal("P4 explicit partitionless reopen", err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*CaptureResult)
	}{
		{"policy", func(r *CaptureResult) { r.Policy.CallSiteMass = 2 }},
		{"parameter", func(r *CaptureResult) { r.Parameters.Seed = 2 }},
		{"root", func(r *CaptureResult) { r.Roots[0].Subject = "invented" }},
		{"extent", func(r *CaptureResult) { r.Subjects[0].Extents[0].Range.End.Character++ }},
		{"unit", func(r *CaptureResult) { r.Units[0].Mass++ }},
		{"availability", func(r *CaptureResult) { r.RelationshipAvailability[0].Support = "invented" }},
		{"traversal", func(r *CaptureResult) { r.Traversals[0].Reason = "invented" }},
		{"partition", func(r *CaptureResult) { r.Numerical.Partition.Communities[0].Members[0] = "invented" }},
		{"witness", func(r *CaptureResult) { r.Numerical.Graph[0].Weight++ }},
		{"mass", func(r *CaptureResult) { r.Numerical.Pairs[0].Numerator = "99" }},
		{"description-eligibility", func(r *CaptureResult) { r.Communities[0].DescriptionEligible = false }},
		{"revision", func(r *CaptureResult) { r.Revision.ByteLength++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := captureClone(t, out)
			tc.mutate(&changed)
			// Resealing attacker-controlled bytes is insufficient: compare fresh evidence.
			if tc.name != "revision" {
				changed.Revision = sourceobject.Identity{}
				b := canonical(changed)
				changed.Revision = sourceobject.Identity{Digest: digest(b), ByteLength: uint64(len(b))}
			}
			if err := RevalidateCapture(context.Background(), changed, d); err == nil {
				t.Fatalf("P4 %s tamper accepted", tc.name)
			}
		})
	}
	other, otherRef, _, _ := projectionFixture(t, projectionOptions{})
	otherResult := captureDerived(t, other, otherRef, CaptureRequest{})
	if bytes.Equal(canonical(out), canonical(otherResult)) || out.Revision == otherResult.Revision || ref == otherRef {
		t.Fatal("P4 exact reference not revision bound")
	}
	if _, err := DeriveCapture(context.Background(), otherRef, other, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{a.Occurrence}}); err == nil || !strings.Contains(err.Error(), "foreign") {
		t.Fatal("P4 foreign capture occurrence accepted", err)
	}
}
