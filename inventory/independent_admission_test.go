package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/census"
	"lsp-trace/internal/sourceobject"
	sg "lsp-trace/internal/structuralgrouping"
	"lsp-trace/refactoring"
	"lsp-trace/structure"
	"testing"
)

type changedDependency struct {
	base   census.Objects
	target sourceobject.Identity
	mode   string
}

func (d changedDependency) Publish(raw []byte) (sourceobject.Identity, error) {
	return d.base.Publish(raw)
}
func (d changedDependency) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if id == d.target && d.mode == "missing" {
		return sourceobject.Object{}, errors.New("fixture missing")
	}
	o, err := d.base.Get(id)
	if err != nil || id != d.target {
		return o, err
	}
	o.Bytes = append([]byte(nil), o.Bytes...)
	switch d.mode {
	case "changed":
		o.Bytes[0] ^= 1
	case "length":
		o.Bytes = append(o.Bytes, ' ')
	case "identity":
		o.Identity.ByteLength++
	}
	return o, nil
}
func TestIndependentDependencyFreshness(t *testing.T) {
	b, d, _ := legacyOwnerBatch(t)
	cd := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	ctx := context.Background()
	retained, err := census.Admit(ctx, b.Reference.Acquisition, cd)
	if err != nil {
		t.Fatal(err)
	}
	s, err := structure.Derive(ctx, b.Reference.Acquisition, cd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = refactoring.Analyze(ctx, b.Reference.Acquisition, "incoming", nil, cd); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"missing", "changed", "length", "identity"} {
		t.Run(mode, func(t *testing.T) {
			bad := cd
			bad.Objects = changedDependency{d.Objects, retained.State, mode}
			if _, _, err := census.Open(ctx, b.Reference.Acquisition, bad); err == nil {
				t.Error("census cached global admission")
			}
			if _, err := structure.Open(ctx, s, bad); err == nil {
				t.Error("structure cached global admission")
			}
			if _, err := refactoring.Analyze(ctx, b.Reference.Acquisition, "incoming", nil, bad); err == nil {
				t.Error("refactoring cached global admission")
			}
		})
	}
}
func TestIndependentStructureCoherentCorrespondence(t *testing.T) {
	b, d, _ := legacyOwnerBatch(t)
	cd := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	ctx := context.Background()
	s, err := structure.Derive(ctx, b.Reference.Acquisition, cd)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := structure.Open(ctx, s, cd)
	if err != nil {
		t.Fatal(err)
	}
	_, e, err := census.Open(ctx, b.Reference.Acquisition, cd)
	if err != nil {
		t.Fatal(err)
	}
	doc.Input.Nodes[0].Node.Name = "coherent but not originally observed"
	computed, err := sg.Compute(ctx, doc.Input, doc.EvidenceKind, doc.Evidence, doc.Parameters)
	if err != nil {
		t.Fatal("coherent control", err)
	}
	if err = json.Unmarshal(computed.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	s.Roots, err = structure.Roots(ctx, doc.Input, e.Projection())
	if err != nil {
		t.Fatal(err)
	}
	s.Communities, err = structure.Communities(doc, s.Roots)
	if err != nil {
		t.Fatal(err)
	}
	sources := []structure.Source{}
	for _, src := range b.Reference.Sources {
		sources = append(sources, structure.Source{URI: src.URI, Object: src.Object})
	}
	var legacyMembers []structure.Member
	memberBytes, _ := json.Marshal(b.Reference.Members)
	if err := json.Unmarshal(memberBytes, &legacyMembers); err != nil {
		t.Fatal(err)
	}
	s.Members = structure.BindMembers(doc, b.Reference.Context.PositionEncoding, sources, legacyMembers)
	s.StructureSHA256 = digest(computed.Bytes())
	s.Detail, err = structure.RetainDetail(ctx, computed.Bytes(), d.Artifacts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = structure.Open(ctx, s, cd); err == nil {
		t.Fatal("coherent alternative replaced original census correspondence")
	}
}
