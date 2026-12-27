package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	sg "lsp-trace/internal/structuralgrouping"
	"reflect"
	"sort"
	"strings"
)

const partitionVersion = "lsp-trace.inventory-partition.v2"
const groupReferenceVersion = ReferenceVersion

var errNoEligible = errors.New("inventory: no eligible structural communities")

// This is snapshot state, not an artifact store or a separately invocable owner.
// Numerical communities remain provisional, never accepted feature identities.
type preparedRoot struct{ Target, Root, Endpoint, Disposition string }
type preparedCommunity struct {
	ID               string
	Members, Targets []string
}
type preparationDocument struct {
	Version         string
	Acquisition     string
	Structure       json.RawMessage           `json:",omitempty"` // Hydrated only within the owner; omitted from persisted snapshots.
	Detail          *publication.StoredObject `json:",omitempty"`
	StructureSHA256 string                    `json:",omitempty"`
	Roots           []preparedRoot
	Communities     []preparedCommunity
	Tasks           []ReferenceTask
	Members         []ReferenceMember
}

// preparePartition is the sole fresh-run computation, using the existing policy
// and Leiden parameters. Root/native/policy endpoint identities remain distinct.
func preparePartition(ctx context.Context, input sg.MixedGroupingInput, execution ac.MixedExecutionResult, retained []byte) (preparationDocument, error) {
	var zero preparationDocument
	if ctx == nil {
		return zero, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if input.EndpointPolicy != sg.MixedEndpointPolicy {
		return zero, ErrInvalid
	}
	result, err := sg.Compute(ctx, input, "PROVIDER_NATIVE_REFERENCES", retained, sg.Parameters{Seed: 1, Resolution: 1})
	if err != nil {
		return zero, err
	}
	var structure sg.Document
	if err = json.Unmarshal(result.Bytes(), &structure); err != nil {
		return zero, err
	}
	out := preparationDocument{Version: partitionVersion, Structure: result.Bytes(), Roots: []preparedRoot{}}
	out.Roots, err = prepareRoots(ctx, input, execution)
	if err != nil {
		return zero, err
	}
	out.Communities, err = preparedCommunities(structure, out.Roots)
	if err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return out, nil
}

func prepareRoots(ctx context.Context, input sg.MixedGroupingInput, execution ac.MixedExecutionResult) ([]preparedRoot, error) {
	roots := []preparedRoot{}
	targets := map[string]bool{}
	for _, target := range execution.Targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if target.Requested.ID == "" || targets[target.Requested.ID] {
			return nil, ErrInvalid
		}
		targets[target.Requested.ID] = true
		binding := preparedRoot{Target: target.Requested.ID, Disposition: "UNRESOLVED"}
		if target.Resolution.Identity != nil {
			binding.Root = target.Resolution.Identity.ID
			binding.Disposition = "ENDPOINT_EXCLUDED"
			matches := map[string]bool{}
			for _, endpoint := range input.Nodes {
				if !graph.SameNodeIdentity(endpoint.Node, *target.Resolution.Identity) {
					continue
				}
				for _, witness := range endpoint.Witnesses {
					if witness.Role != "RETURNED" {
						continue
					}
					for _, request := range target.Resolution.RequestIDs {
						if request == witness.ExecutionID {
							matches[endpoint.ID] = true
						}
					}
				}
			}
			if len(matches) > 1 {
				binding.Disposition = "AMBIGUOUS_ENDPOINT"
			} else {
				for id := range matches {
					binding.Endpoint, binding.Disposition = id, "BOUND"
				}
			}
		}
		roots = append(roots, binding)
	}

	return roots, nil
}

func preparedCommunities(structure sg.Document, roots []preparedRoot) ([]preparedCommunity, error) {
	nodes := map[string]bool{}
	native := map[string]string{}
	structureDigest := digest(mustStructureBytes(structure))
	for _, n := range structure.Input.Nodes {
		if n.ID == "" || nodes[n.ID] {
			return nil, ErrInvalid
		}
		nodes[n.ID] = true
		native[n.ID] = n.Node.ID
	}
	targets := map[string]bool{}
	bound := map[string][]string{}
	for _, root := range roots {
		if root.Target == "" || targets[root.Target] {
			return nil, ErrInvalid
		}
		targets[root.Target] = true
		switch root.Disposition {
		case "BOUND":
			if root.Root == "" || !nodes[root.Endpoint] || native[root.Endpoint] != root.Root {
				return nil, ErrInvalid
			}
			bound[root.Endpoint] = append(bound[root.Endpoint], root.Target)
		case "UNRESOLVED":
			if root.Root != "" || root.Endpoint != "" {
				return nil, ErrInvalid
			}
		case "ENDPOINT_EXCLUDED", "AMBIGUOUS_ENDPOINT":
			if root.Root == "" || root.Endpoint != "" {
				return nil, ErrInvalid
			}
		default:
			return nil, ErrInvalid
		}
	}
	out := []preparedCommunity{}
	seen := map[string]bool{}
	for _, community := range structure.Math.Partition.Communities {
		if len(community.Members) == 0 {
			return nil, ErrInvalid
		}
		group := preparedCommunity{Members: append([]string(nil), community.Members...), Targets: []string{}}
		for i, id := range group.Members {
			if !nodes[id] || seen[id] || i > 0 && group.Members[i-1] >= id {
				return nil, ErrInvalid
			}
			seen[id] = true
			group.Targets = append(group.Targets, bound[id]...)
		}
		sort.Strings(group.Targets)
		identity, _ := json.Marshal(struct {
			Version, Structure string
			Members            []string
		}{partitionVersion, structureDigest, group.Members})
		group.ID = digest(identity)
		out = append(out, group)
	}
	if len(seen) != len(nodes) {
		return nil, ErrInvalid
	}
	return out, nil
}
func mustStructureBytes(d sg.Document) []byte { raw, _ := json.Marshal(d); return raw }

// bindPartition does not compute communities. It binds the actual partition to
// qualified sources and derives group selectors. Non-root endpoints retain their
// exact policy source digest; no URI-only/first-root substitution is permitted.
func bindPartition(p *preparationDocument, ref *SourceReference) error {
	if ref == nil {
		return ErrInvalid
	}
	var d sg.Document
	if err := json.Unmarshal(p.Structure, &d); err != nil {
		return err
	}
	p.Acquisition = "sha256:" + ref.Acquisition.ID
	p.Members = []ReferenceMember{}
	p.Tasks = []ReferenceTask{}
	byID := map[string]ReferenceMember{}
	for _, n := range d.Input.Nodes {
		m := ReferenceMember{ID: n.ID, NodeID: n.Node.ID, URI: n.Node.URI, Range: n.Node.Range, SelectionRange: n.Node.SelectionRange, RangeSource: "SERVER_REPORTED_CALL_HIERARCHY_ITEM", PositionEncoding: ref.Context.PositionEncoding, LanguageID: n.Source.LanguageID, Status: "UNAVAILABLE", Gap: "qualified source object not retained"}
		for _, old := range ref.Members {
			if old.ID == n.Node.ID {
				m.Range, m.RangeSource = old.Range, old.RangeSource
				break
			}
		}
		for _, src := range ref.Sources {
			if src.URI == n.Source.URI && strings.TrimPrefix(src.Object.Digest, "sha256:") == strings.TrimPrefix(n.Source.ContentSHA256, "sha256:") {
				id := src.Object
				m.Source = &id
				m.Status = "CONTENT_DEFERRED"
				m.Gap = ""
				break
			}
		}
		byID[m.ID] = m
		p.Members = append(p.Members, m)
	}
	sort.Slice(p.Members, func(i, j int) bool { return p.Members[i].ID < p.Members[j].ID })
	// Structure is unchanged while binding communities; hash it once per invocation.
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
				// Preserve the existing source-less/empty-range task eligibility policy.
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
		} // visible in Communities, but not a phantom task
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
	input, err := r.evidence.GroupingInput(ctx)
	if err != nil {
		return zero, err
	}
	raw, err := json.Marshal(r.retained)
	if err != nil {
		return zero, err
	}
	out, err := preparePartition(ctx, input, r.evidence.Projection(), raw)
	if err != nil {
		return zero, err
	}
	if err = bindPartition(&out, r.ref); err != nil {
		return zero, err
	}
	if err := validatePartition(ctx, &out, r.ref); err != nil {
		return zero, err
	}
	if err := retainPartition(ctx, &out, r.deps); err != nil {
		return zero, err
	}
	if len(out.Tasks) == 0 {
		return out, errNoEligible
	}
	return out, ctx.Err()
}

// Admission verifies the stored numerical result with the existing deterministic
// computation, never installs its output. Explicit reads also bind the declared
// input and roots back to original acquisition correspondence. No cached verdict
// can outlive the exact bytes being checked.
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
