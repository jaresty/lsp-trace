package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/census"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/publication"
	sg "lsp-trace/internal/structuralgrouping"
	"lsp-trace/structure"
	"reflect"
)

const partitionVersion = "lsp-trace.inventory-capture-preparation.v1"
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
	CaptureRoots    []structure.CaptureRoot
	Mode            string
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
	if p == nil || ref == nil {
		return ErrInvalid
	}
	var result structure.CaptureResult
	if json.Unmarshal(p.Structure, &result) != nil || result.Capture != ref.Acquisition {
		return ErrInvalid
	}
	_, expected, err := capturePreparation(result)
	if err != nil {
		return err
	}
	expected.Detail = p.Detail
	*p = expected
	return nil
}
func prepareReference(ctx context.Context, r *referenceReader) (preparationDocument, error) {
	if ctx == nil || r == nil || r.capture == nil {
		return preparationDocument{}, ErrInvalid
	}
	if err := structure.RevalidateCapture(ctx, *r.capture, census.Dependencies{Artifacts: r.deps.Artifacts, Objects: r.deps.Objects}); err != nil {
		return preparationDocument{}, err
	}
	_, p, err := capturePreparation(*r.capture)
	return p, err
}

// Structural numerical admission is independent of task admission. Original
// census/input/evidence/root correspondence is replayed in referenceReaderFor.
func validatePartition(ctx context.Context, p *preparationDocument, ref *SourceReference) error {
	if ctx == nil || p == nil || p.Version != partitionVersion {
		return ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	expected := clone(*p)
	if err := bindPartition(&expected, ref); err != nil {
		return err
	}
	if !reflect.DeepEqual(expected, *p) {
		return fmt.Errorf("%w: capture selector binding", ErrInvalid)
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
