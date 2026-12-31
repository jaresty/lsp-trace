package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/structure"
)

func TestCaptureNestedInventoryReading(t *testing.T) {
	ctx := context.Background()
	cd, ref, _, _ := projectionFixture(t, projectionOptions{nested: true})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	before, err := census.InspectCaptureReference(ctx, ref, cd)
	if err != nil {
		t.Fatal(err)
	}
	o, run, err := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	if o.state.Status != "ready" || len(o.state.Partition.Tasks) != 2 {
		t.Fatalf("nested roots did not produce tasks: %s", o.state.Status)
	}
	var result structure.CaptureResult
	if err = json.Unmarshal(o.state.Partition.Structure, &result); err != nil {
		t.Fatal(err)
	}
	reader, err := o.referenceReader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var small census.CaptureSymbol
	checked := map[string]bool{}
	for _, m := range o.state.Partition.Members {
		if m.Provenance == nil {
			continue
		}
		s := m.Provenance
		if s.Name != "a" && s.Name != "b" && s.Name != "c" {
			continue
		}
		checked[s.Name] = true
		if s.Range.Start.Character != 0 || s.Range.End.Character != 11 {
			t.Fatalf("not original declaration: %+v", s.Range)
		}
		var matched bool
		for _, row := range result.Occurrences {
			if row.Symbol.Occurrence == m.Occurrence {
				matched = reflect.DeepEqual(*s, row.Symbol)
			}
			if row.Symbol.Name == "a" && row.Symbol.Range.Start.Character == 5 {
				small = row.Symbol
			}
		}
		if !matched {
			t.Fatal("member provenance differs from original maximum occurrence")
		}
		body, err := reader.captureBody(m)
		if err != nil || body != "func "+s.Name+"() {}" {
			t.Fatalf("full original body %q: %v", body, err)
		}
	}
	if len(checked) != 3 {
		t.Fatal("missing expected source-backed members", checked)
	}
	if small.Occurrence == "" {
		t.Fatal("smaller original occurrence missing")
	}
	work, err := o.AcquireWork(ctx, run, "reader", "first")
	if err != nil || work.Assignment == nil {
		t.Fatal(err)
	}
	_, parts := readWholePacket(t, o, run, work.Assignment.Task)
	found := false
	for _, part := range parts {
		if part.Section == "member" && (string(part.Content) == "func a() {}" || string(part.Content) == "func c() {}") {
			found = true
		}
	}
	if !found {
		t.Fatal("ordinary packet lacks full root body")
	}
	q := structure.CaptureRequest{Mode: structure.CaptureSubjects, Occurrences: []string{small.Occurrence}}
	explicit, _, err := StartRetained(ctx, filepath.Join(t.TempDir(), "explicit.json"), ref, &q, deps)
	if err != nil {
		t.Fatal(err)
	}
	er, err := explicit.referenceReader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundExplicit := false
	for _, m := range explicit.state.Partition.Members {
		if m.ID == small.Subject {
			foundExplicit = true
			text, err := er.captureBody(m)
			if err != nil || text != "a" || !reflect.DeepEqual(*m.Provenance, small) {
				t.Fatalf("explicit small occurrence changed: %q %v", text, err)
			}
		}
	}
	if !foundExplicit {
		t.Fatal("explicit subject missing")
	}
	after, err := census.InspectCaptureReference(ctx, ref, cd)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("retained capture changed", err)
	}
}

func TestCaptureNestedOldPolicyCursor(t *testing.T) {
	ctx := context.Background()
	cd, ref, _, _ := projectionFixture(t, projectionOptions{nested: true})
	current, err := structure.DeriveCapture(ctx, ref, cd, structure.CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	_, p, err := capturePreparation(current)
	if err != nil {
		t.Fatal(err)
	}
	// Lower-level navigation test deliberately constructs old version metadata.
	// It is not admitted as a current inventory; full revalidation rejects it.
	old := clone(current)
	old.Version = "lsp-trace.structure-capture.v1"
	old.Policy.ID = "capture-exact-subject-directed-observation-units/v1"
	old.Revision = sourceobject.Identity{}
	raw, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	old.Revision = sourceobject.Identity{Digest: digest(raw), ByteLength: uint64(len(raw))}
	if err := structure.RevalidateCapture(ctx, old, cd); err == nil {
		t.Fatal("old policy projection admitted")
	}
	if _, _, err := capturePreparation(old); err == nil {
		t.Fatal("old version preparation admitted")
	}
	oldReader := referenceReader{ctx: ctx, partition: &p, capture: &old}
	currentReader := referenceReader{ctx: ctx, partition: &p, capture: &current}
	q := StructureRequest{Kind: "roots", Page: PageRequest{Size: 1}}
	_, oldPage, err := oldReader.structurePage(q)
	if err != nil || oldPage.Next == "" {
		t.Fatal("old cursor control", err)
	}
	_, newPage, err := currentReader.structurePage(q)
	if err != nil || newPage.Next == "" || newPage.Revision == oldPage.Revision {
		t.Fatal("version did not change cursor revision", err)
	}
	_, repeat, err := currentReader.structurePage(q)
	if err != nil || !reflect.DeepEqual(newPage, repeat) {
		t.Fatal("nondeterministic cursor", err)
	}
	q.Page.After = oldPage.Next
	if _, _, err = currentReader.structurePage(q); !errors.Is(err, ErrStale) {
		t.Fatal("old policy cursor admitted", err)
	}
	q.Page.After = newPage.Next
	if _, _, err = currentReader.structurePage(q); err != nil {
		t.Fatal("current continuation rejected", err)
	}
}
