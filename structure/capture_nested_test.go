package structure

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"lsp-trace/census"
)

func TestCaptureNestedObservedExtents(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{nested: true})
	p, err := census.ProjectCaptureReference(context.Background(), ref, d)
	if err != nil {
		t.Fatal(err)
	}
	original := string(canonical(p.Symbols.Occurrences))
	out, err := projectCapture(context.Background(), ref, p, CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b", "c"} {
		id := captureNamed(t, out, name).Subject
		var small, large []string
		for _, o := range p.Symbols.Occurrences {
			if o.Subject != id {
				continue
			}
			if len(o.Conflicts) != 0 {
				t.Errorf("nested diagnostic for %s: %v", name, o.Conflicts)
			}
			if o.Range.Start.Character == 0 {
				large = append(large, o.Occurrence)
			} else {
				small = append(small, o.Occurrence)
			}
		}
		sort.Strings(large)
		if len(small) == 0 || len(large) == 0 {
			t.Fatal("fixture must retain declaration and identifier extents")
		}
		found := false
		for _, s := range out.Subjects {
			if s.ID == id {
				found = true
				if s.ExtentDisposition != "UNIQUE" || s.DefaultOccurrence != large[0] || len(s.Extents) != 2 || len(s.Occurrences) != len(small)+len(large) {
					t.Errorf("nested selection %s: %+v", name, s)
				}
			}
		}
		if !found {
			t.Fatalf("missing projected subject %s", name)
		}
	}
	for _, r := range out.Roots {
		if r.Seed == 0 || r.Seed == 1 || r.Seed == 2 {
			if r.Disposition != "ELIGIBLE" {
				t.Errorf("nested root: %+v", r)
			}
		}
	}
	if original != string(canonical(p.Symbols.Occurrences)) {
		t.Fatal("input observations mutated")
	}
}

func TestCaptureNestedProjectionPermutations(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{nested: true})
	p, err := census.ProjectCaptureReference(context.Background(), ref, d)
	if err != nil {
		t.Fatal(err)
	}
	// Reorder actual qualified source-backed observations, including duplicated
	// extent buckets. No new subject, range, locator or occurrence is invented.
	expected, err := projectCapture(context.Background(), ref, p, CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for shift := 0; shift < len(p.Symbols.Occurrences); shift++ {
		rows := append([]census.CaptureSymbol(nil), p.Symbols.Occurrences[shift:]...)
		rows = append(rows, p.Symbols.Occurrences[:shift]...)
		p2 := p
		p2.Symbols.Occurrences = rows
		got, err := projectCapture(context.Background(), ref, p2, CaptureRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Subjects, expected.Subjects) {
			t.Fatalf("rotation %d changes extent selection", shift)
		}
	}
}

func TestCaptureCrossingObservedExtents(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{conflict: true})
	out := captureDerived(t, d, ref, CaptureRequest{})
	a := captureNamed(t, out, "a")
	b := captureNamed(t, out, "b")
	if a.Subject == b.Subject {
		t.Fatal("neighbor merged with conflicting subject")
	}
	foundA, foundB := false, false
	for _, s := range out.Subjects {
		if s.ID == a.Subject {
			foundA = true
			if s.ExtentDisposition != "CONFLICTING_EXTENT" || s.DefaultOccurrence != "" {
				t.Fatalf("crossing: %+v", s)
			}
		}
		if s.ID == b.Subject {
			foundB = true
			if s.ExtentDisposition != "UNIQUE" || s.DefaultOccurrence == "" {
				t.Fatalf("unaffected neighbor: %+v", s)
			}
		}
	}
	if !foundA || !foundB {
		t.Fatal("subject-local conflict erased a subject")
	}
	for _, o := range out.Occurrences {
		if o.Symbol.Subject == a.Subject && len(o.Symbol.Conflicts) == 0 {
			t.Fatal("missing crossing diagnostic")
		}
	}
	explicit := captureDerived(t, d, ref, CaptureRequest{Mode: CaptureSubjects, Occurrences: []string{a.Occurrence}})
	if len(explicit.Selections) != 1 || explicit.Selections[0].Extent != *a.Range {
		t.Fatal("explicit occurrence lost its original range")
	}
}

func TestCaptureNestedVersionRevalidation(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{nested: true})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if out.Version != "lsp-trace.structure-capture.v2" || out.Policy.ID != "capture-exact-subject-directed-observation-units/v2" {
		t.Fatal("nested projection must have v2 policy")
	}
	if err := RevalidateCapture(context.Background(), out, d); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"version", "policy"} {
		t.Run(field, func(t *testing.T) {
			old := out
			if field == "version" {
				old.Version = "lsp-trace.structure-capture.v1"
			} else {
				old.Policy.ID = "capture-exact-subject-directed-observation-units/v1"
			}
			old.Revision.Digest = ""
			old.Revision.ByteLength = 0
			raw := canonical(old)
			old.Revision.Digest = digest(raw)
			old.Revision.ByteLength = uint64(len(raw))
			if err := RevalidateCapture(context.Background(), old, d); err == nil {
				t.Fatal("resealed old projection accepted")
			}
		})
	}
}
