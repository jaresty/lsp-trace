package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/census"
	"lsp-trace/internal/inventoryconsumer"
	"lsp-trace/internal/readablejson"
	"lsp-trace/structure"
	"path/filepath"
	"testing"
)

func TestRepairSubjectStructureCursor(t *testing.T) {
	ctx := context.Background()
	makeOwners := func() (*Owner, *Owner) {
		cd, ref, _, _ := projectionFixture(t, projectionOptions{})
		projected, e := census.ProjectCaptureReference(ctx, ref, cd)
		if e != nil {
			t.Fatal(e)
		}
		names := map[string]string{}
		for _, s := range projected.Symbols.Occurrences {
			if s.Readable && names[s.Name] == "" {
				names[s.Name] = s.Occurrence
			}
		}
		start := func(name string) *Owner {
			q := structure.CaptureRequest{Mode: structure.CaptureSubjects, Occurrences: []string{names[name]}}
			o, _, e := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, &q, ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects})
			if e != nil {
				t.Fatal(e)
			}
			return o
		}
		return start("a"), start("c")
	}
	a, b := makeOwners()
	other, _ := makeOwners()
	for _, kind := range []string{"roots", "members"} {
		t.Run(kind, func(t *testing.T) {
			q := StructureRequest{Kind: kind, Page: PageRequest{Size: 1}}
			first, e := a.ReadContext(ctx, a.state.Run, Selection{StructureRead: &q})
			if e != nil || first.Page.Next == "" {
				t.Fatal("continuation control", e)
			}
			if first.Structure.Partition != "" {
				t.Fatal("subject invented partition")
			}
			replay, e := a.ReadContext(ctx, a.state.Run, Selection{StructureRead: &q})
			if e != nil || replay.Page.Next != first.Page.Next {
				t.Fatal("same selector replay", e)
			}
			q.Page = PageRequest{Size: 2, After: first.Page.Next}
			if _, e = a.ReadContext(ctx, a.state.Run, Selection{StructureRead: &q}); e != nil {
				t.Fatal("same selector resized continuation", e)
			}
			for label, o := range map[string]*Owner{"same-capture-different-selection": b, "different-capture": other} {
				t.Run(label, func(t *testing.T) {
					if _, e := o.ReadContext(ctx, o.state.Run, Selection{StructureRead: &q}); !errors.Is(e, ErrStale) {
						t.Fatal("P1 cross-subject cursor accepted", e)
					}
				})
			}
		})
	}
}

func TestRepairConsumerFailedZeroAttempts(t *testing.T) {
	ctx := context.Background()
	cd, ref, _, _ := projectionFixture(t, projectionOptions{beforeExecution: true})
	native, e := census.InspectCaptureReference(ctx, ref, cd)
	if e != nil || native.State == nil || len(native.State.Attempts) != 0 || native.Invocation == nil {
		t.Fatal("zero-attempt control", e)
	}
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	o, run, e := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, nil, deps)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := inventoryconsumer.CollectStructure(ctx, func(raw []byte) ([]byte, error) {
		var q Selection
		if e := json.Unmarshal(raw, &q); e != nil {
			return nil, e
		}
		v, e := o.ReadContext(ctx, run, q)
		if e != nil {
			return nil, e
		}
		return json.Marshal(v)
	})
	if e != nil {
		t.Fatal("valid failed zero-attempt inspection rejected", e)
	}
	var v View
	if json.Unmarshal(raw, &v) != nil || v.CaptureEvidence == nil || v.CaptureEvidence.State == nil || len(v.CaptureEvidence.State.Attempts) != 0 {
		t.Fatal("partial inspection lost")
	}
}

func TestRepairConsumerNamedEvidence(t *testing.T) {
	ctx := context.Background()
	b, deps, _ := captureLifecycleBatch(t)
	o, run, _ := startGroupFixture(t, b, deps, nil)
	native, e := census.InspectCaptureReference(ctx, b.Reference.Acquisition, census.Dependencies{Artifacts: deps.Artifacts, Objects: deps.Objects})
	if e != nil {
		t.Fatal(e)
	}
	pages := map[string][]byte{}
	read := func(raw []byte) ([]byte, error) {
		if b, ok := pages[string(raw)]; ok {
			return b, nil
		}
		var q Selection
		if e := json.Unmarshal(raw, &q); e != nil {
			return nil, e
		}
		v, e := o.ReadContext(ctx, run, q)
		if e != nil {
			return nil, e
		}
		b, e := json.Marshal(v)
		if e == nil {
			pages[string(raw)] = b
		}
		return b, e
	}
	if _, e := inventoryconsumer.CollectStructure(ctx, read); e != nil {
		t.Fatal("valid control", e)
	}
	for _, mode := range []string{"header-only", "missing-invocation", "missing-state", "params", "result", "result-whitespace", "source", "phase", "initialization", "failure"} {
		t.Run(mode, func(t *testing.T) {
			changed := clone(native)
			switch mode {
			case "header-only":
				changed.Invocation = nil
				changed.State = nil
			case "missing-invocation":
				changed.Invocation = nil
			case "missing-state":
				changed.State = nil
			case "params":
				changed.State.Attempts[0].Params = []byte(`{"changed":true}`)
			case "result":
				changed.State.Attempts[0].Result = []byte(`[{"changed":true}]`)
			case "result-whitespace":
				// Same parsed result, different exact retained protocol bytes. Projection
				// agreement alone cannot authorize this substitution.
				changed.State.Attempts[0].Result = append(changed.State.Attempts[0].Result, ' ')
			case "source":
				changed.Invocation.Sources[0].File.URI += "-changed"
			case "phase":
				changed.State.Phase = "initialization"
			case "initialization":
				changed.State.Initialization.Params = []byte(`{"changed":true}`)
			case "failure":
				changed.Manifest.Failure = "contradictory failure"
			}
			raw, _ := json.Marshal(changed)
			encoded, e := readablejson.Build(ctx, raw)
			if e != nil {
				t.Fatal(e)
			}
			_, e = inventoryconsumer.CollectStructure(ctx, func(qraw []byte) ([]byte, error) {
				saved, e := read(qraw)
				if e != nil {
					return nil, e
				}
				var q Selection
				_ = json.Unmarshal(qraw, &q)
				if q.StructureRead.Kind != "evidence" {
					return saved, nil
				}
				var v View
				_ = json.Unmarshal(saved, &v)
				v.Structure.Parts = []PacketPart{{Section: "evidence", Status: "COMPLETE", SHA256: digest(encoded), Total: len(encoded), Content: encoded}}
				v.Page = &PageInfo{Revision: digest(encoded), Total: 1}
				return json.Marshal(v)
			})
			if e == nil {
				t.Fatal("P3 substituted named evidence accepted", mode)
			}
		})
	}
}
