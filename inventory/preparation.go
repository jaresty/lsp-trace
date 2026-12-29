package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/census"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	sg "lsp-trace/internal/structuralgrouping"
	"lsp-trace/structure"
	"reflect"
	"sort"
)

const partitionVersion = structure.Version
const groupReferenceVersion = ReferenceVersion

var errNoEligible = errors.New("inventory: no eligible structural communities")

type preparedRoot = structure.Root
type preparedCommunity = structure.Community

// Only Tasks and their semantic format bindings belong to inventory. Structural
// detail, roots and qualified members are independently derivable retained inputs.
type preparationDocument struct {
	Version         string
	Acquisition     string
	Structure       json.RawMessage           `json:",omitempty"`
	Detail          *publication.StoredObject `json:",omitempty"`
	StructureSHA256 string                    `json:",omitempty"`
	Roots           []preparedRoot
	Communities     []preparedCommunity
	Tasks           []ReferenceTask
	Members         []ReferenceMember
}

func preparePartition(ctx context.Context, in sg.MixedGroupingInput, ex ac.MixedExecutionResult, retained []byte) (preparationDocument, error) {
	n, err := structure.Compute(ctx, in, ex, retained)
	if err != nil {
		return preparationDocument{}, err
	}
	return preparationDocument{Version: partitionVersion, Structure: n.Structure, Roots: n.Roots, Communities: n.Communities}, nil
}
func prepareRoots(ctx context.Context, in sg.MixedGroupingInput, ex ac.MixedExecutionResult) ([]preparedRoot, error) {
	return structure.Roots(ctx, in, ex)
}
func preparedCommunities(d sg.Document, roots []preparedRoot) ([]preparedCommunity, error) {
	return structure.Communities(d, roots)
}
func mustStructureBytes(d sg.Document) []byte { raw, _ := json.Marshal(d); return raw }

// bindPartition derives only inventory eligibility and task identity from the
// structural owner's exact source/member bindings; it never computes a partition.
func bindPartition(p *preparationDocument, ref *SourceReference) error {
	if ref == nil {
		return ErrInvalid
	}
	var d sg.Document
	if err := json.Unmarshal(p.Structure, &d); err != nil {
		return err
	}
	sources := make([]structure.Source, len(ref.Sources))
	for i, s := range ref.Sources {
		sources[i] = structure.Source{URI: s.URI, Object: s.Object}
	}
	p.Acquisition = "sha256:" + ref.Acquisition.ID
	p.Members = structure.BindMembers(d, ref.Context.PositionEncoding, sources, ref.Members)
	p.Tasks = []ReferenceTask{}
	byID := map[string]ReferenceMember{}
	for _, m := range p.Members {
		byID[m.ID] = m
	}
	partitionDigest := digest(p.Structure)
	for _, community := range p.Communities {
		roots := []string{}
		targets := []string{}
		seen := map[string]bool{}
		for _, target := range community.Targets {
			for _, root := range p.Roots {
				if root.Target != target {
					continue
				}
				m := byID[root.Endpoint]
				if m.Source == nil || m.Source.ByteLength == 0 || m.Range.Start == m.Range.End {
					continue
				}
				targets = append(targets, target)
				if !seen[m.ID] {
					roots = append(roots, m.ID)
					seen[m.ID] = true
				}
			}
		}
		if len(roots) == 0 {
			continue
		}
		sort.Strings(roots)
		sort.Strings(targets)
		selector := ReferenceTask{Community: community.ID, Roots: roots, Targets: targets, Members: append([]string(nil), community.Members...)}
		raw, _ := json.Marshal(struct {
			Version, Format, Partition string
			Acquisition                any
			Selector                   ReferenceTask
		}{groupReferenceVersion, groupFormatID(), partitionDigest, ref.Acquisition, selector})
		selector.Ref = EvidenceRef(digest(raw))
		p.Tasks = append(p.Tasks, selector)
	}
	return nil
}
func prepareReference(ctx context.Context, r *referenceReader) (preparationDocument, error) {
	var zero preparationDocument
	if ctx == nil || r == nil || r.evidence == nil || r.ref == nil || r.evidence.Failure() != "" || r.ref.Failure != "" {
		return zero, ErrInvalid
	}
	deps := census.Dependencies{Artifacts: r.deps.Artifacts, Objects: r.deps.Objects}
	result, err := structure.Derive(ctx, r.ref.Acquisition, deps)
	if err != nil {
		return zero, err
	}
	doc, err := structure.Open(ctx, result, deps)
	if err != nil {
		return zero, err
	}
	out := preparationDocument{Version: partitionVersion, Structure: mustStructureBytes(doc), Roots: result.Roots, Communities: result.Communities, Detail: &result.Detail, StructureSHA256: result.StructureSHA256}
	if err = bindPartition(&out, r.ref); err != nil {
		return zero, err
	}
	if err = validatePartition(ctx, &out, r.ref); err != nil {
		return zero, err
	}
	if len(out.Tasks) == 0 {
		return out, errNoEligible
	}
	return out, ctx.Err()
}

// Structural numerical admission is independent of task admission. Original
// census/input/evidence/root correspondence is replayed in referenceReaderFor.
func validatePartition(ctx context.Context, p *preparationDocument, ref *SourceReference) error {
	if p == nil || p.Version != partitionVersion || ref == nil || p.Acquisition != "sha256:"+ref.Acquisition.ID {
		return ErrInvalid
	}
	var d sg.Document
	if json.Unmarshal(p.Structure, &d) != nil || !bytes.Equal(p.Structure, mustStructureBytes(d)) || d.Version != sg.ResultVersion || d.Parameters != (sg.Parameters{Seed: 1, Resolution: 1}) || d.EvidenceKind != "PROVIDER_NATIVE_REFERENCES" || d.Status != "PROVISIONAL" || d.Accepted || d.Authority != 0 || d.Completeness != "UNKNOWN" || d.Absence != "PROHIBITED" || d.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" || d.Input.EndpointPolicy != sg.MixedEndpointPolicy || d.Input.WeightPolicy != sg.MixedWeightPolicyV2 || d.EvidenceSHA256 != digest(d.Evidence) {
		return ErrInvalid
	}
	verified, err := sg.Compute(ctx, d.Input, d.EvidenceKind, d.Evidence, d.Parameters)
	if err != nil {
		return err
	}
	if !bytes.Equal(verified.Bytes(), p.Structure) {
		return fmt.Errorf("%w: partition numerical result/input correspondence", ErrInvalid)
	}
	communities, err := preparedCommunities(d, p.Roots)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(communities, p.Communities) {
		return fmt.Errorf("%w: partition membership binding", ErrInvalid)
	}
	expected := clone(*p)
	if err = bindPartition(&expected, ref); err != nil {
		return err
	}
	if !reflect.DeepEqual(expected, *p) {
		return fmt.Errorf("%w: partition task/source binding", ErrInvalid)
	}
	for _, m := range p.Members {
		if m.Source != nil && (!validDigest(m.Source.Digest) || *m.Source == (sourceobject.Identity{})) {
			return ErrInvalid
		}
	}
	return nil
}
func effectiveReference(s snapshot) *SourceReference {
	if s.Partition == nil {
		return s.Batch.Reference
	}
	ref := clone(s.Batch.Reference)
	ref.Version, ref.Format = groupReferenceVersion, groupFormatID()
	ref.Tasks, ref.Members = clone(s.Partition.Tasks), clone(s.Partition.Members)
	return ref
}
