package structure

import (
	"bytes"
	"context"
	"errors"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/sourceposition"
)

const CaptureVersion = "lsp-trace.structure-capture.v2"

// CapturePolicyID v2 selects the largest observed extent only when all extents
// of an independently qualified shared subject are pairwise equal or nested.
const CapturePolicyID = "capture-exact-subject-directed-observation-units/v2"
const CaptureCommunities = "communities"
const CaptureSubjects = "subjects"

// CaptureRequest selects either numerical communities or exact selected-source
// occurrences. Explicit subjects never compute or require a partition.
type CaptureRequest struct {
	Mode        string
	Occurrences []string
}

type CapturePolicy struct {
	ID, Endpoint, Direction, ObservationIdentity                             string
	CallSiteMass, CallEntryMass, DefinitionMass, ReferenceMass, IdentityMass int
}

// CaptureRoot accounts one Plan.Queries entry, including duplicate seeds.
// Candidates retain original occurrence tokens, not independently minted symbols.
type CaptureRoot struct {
	Seed                                           int
	Query                                          provider.CaptureQuery
	Traversals                                     []int
	Operations                                     []string
	Candidates, Subjects                           []string
	Subject, ExtentOccurrence, Disposition, Reason string
}

type CaptureExtent struct {
	Range       sourceposition.Range
	Occurrences []string
}

// CaptureSubject retains every qualified occurrence and every distinct extent.
// UNIQUE means one selectable reading extent, not one distinct observed extent:
// all extents must be pairwise equal or nested. DefaultOccurrence is the lexical
// first original token within the largest actually observed extent bucket.
// Any incomparable pair conflicts, even when another extent contains both.
// Seeds are canonical bindings, including conflicting-extent roots; only Roots
// with Disposition ELIGIBLE may authorize community descriptions.
type CaptureSubject struct {
	ID                                   string
	Occurrences                          []string
	Extents                              []CaptureExtent
	SelectedFile, SupportSource          bool
	Seeds                                []int
	DefaultOccurrence, ExtentDisposition string
}

// CaptureOccurrence separates source selection from seed attribution. Seeds
// records candidate attribution, not eligibility; consult the matching Root.
// SelectedFile/SupportSource retain source roles even when Git is unavailable.
type CaptureOccurrence struct {
	Symbol                      census.CaptureSymbol
	SelectedFile, SupportSource bool
	Seeds                       []int
	Disposition, Reason         string
}

type CaptureSelection struct {
	Occurrence, Subject string
	Extent              sourceposition.Range
}

// CaptureUnit describes an original result/site, including zero-mass and denied
// observations. Traversal reuse does not create additional units.
type CaptureUnit struct {
	ID, Relationship, Component, Kind string
	Locator                           census.CaptureSymbolLocator
	Ordinal                           int
	From, To                          string
	FromCandidates, ToCandidates      []string
	Mass                              int
	Disposition, Reason               string
}

// CaptureCommunity mirrors actual kernel membership. Consumers must not create
// Describe tasks for communities whose DescriptionEligible is false.
type CaptureCommunity struct {
	ID                  string
	Members             []string
	Seeds               []int
	DescriptionEligible bool
	Disposition         string
}

// CaptureResult is an evidence-bearing provisional service result, not an
// authority token. RevalidateCapture freshly reopens, qualifies and recomputes it.
// Revision hashes the canonical JSON with Revision zeroed, including byte length.
// Numerical is nil for explicit subjects and for numerical insufficiency.
type CaptureResult struct {
	Version                                string
	Capture                                census.Reference
	Request                                CaptureRequest
	Policy                                 CapturePolicy
	Parameters                             programc.StructuralParameters
	Qualification                          string
	Authority                              int
	Accepted                               bool
	Completeness, Absence, AnalyzedVersion string
	Disposition, Reason                    string
	Roots                                  []CaptureRoot
	Subjects                               []CaptureSubject
	Occurrences                            []CaptureOccurrence
	Selections                             []CaptureSelection
	Relationships                          []census.CaptureRelationship
	Units                                  []CaptureUnit
	Nodes                                  []string
	SymbolAvailability                     []census.CaptureSymbolAvailability
	RelationshipAvailability               []census.CaptureRelationshipAvailability
	Traversals                             []provider.CaptureTraversal
	Anchors                                []provider.CaptureAnchor
	SupportSources                         []provider.CaptureSupportSource
	Plan                                   *provider.CapturePlan
	Scope                                  provider.Scope
	SelectedSources                        []provider.CaptureSource
	Refusal                                string
	OpenErrors                             []string
	OpenAttempted                          []bool
	Encoding, EncodingBasis                string
	CaptureStatus, CaptureFailure, Phase   string
	ContextStop                            provider.CaptureContextStop
	ContextBoundary                        *provider.CaptureStopBoundary
	FinalContextStops                      []provider.CaptureContextStop
	Numerical                              *programc.RetainedWorkspaceMath
	Communities                            []CaptureCommunity
	Revision                               sourceobject.Identity
}

// DeriveCapture has no publication side effect. The caller may persist the exact
// result, but must freshly revalidate it before use. No legacy adapter is used.
func DeriveCapture(ctx context.Context, ref census.Reference, deps census.Dependencies, request CaptureRequest) (CaptureResult, error) {
	return deriveCapture(ctx, ref, deps, request, nil)
}

// DeriveCaptureForInventoryRead is an internal-use bridge, not standalone read
// authority. Ordinary DeriveCapture never discovers a scope from context.
func DeriveCaptureForInventoryRead(ctx context.Context, ref census.Reference, deps census.Dependencies, request CaptureRequest, scope *capturegit.ReadScope) (CaptureResult, error) {
	if scope == nil {
		return CaptureResult{}, ErrInvalid
	}
	return deriveCapture(ctx, ref, deps, request, scope)
}
func deriveCapture(ctx context.Context, ref census.Reference, deps census.Dependencies, request CaptureRequest, scope *capturegit.ReadScope) (CaptureResult, error) {
	if ctx == nil {
		return CaptureResult{}, ErrInvalid
	}
	if request.Mode == "" {
		request.Mode = CaptureCommunities
	}
	if request.Mode != CaptureCommunities && request.Mode != CaptureSubjects || request.Mode == CaptureCommunities && len(request.Occurrences) != 0 || request.Mode == CaptureSubjects && len(request.Occurrences) == 0 {
		return CaptureResult{}, errors.New("structure capture: incompatible selector mode")
	}
	var p census.CaptureProjection
	var err error
	if scope == nil {
		p, err = census.ProjectCaptureReference(ctx, ref, deps)
	} else {
		p, err = census.ProjectCaptureReferenceForInventoryRead(ctx, ref, deps, scope)
	}
	if err != nil {
		return CaptureResult{}, err
	}
	out, err := projectCapture(ctx, ref, p, request)
	if err != nil {
		return CaptureResult{}, err
	}
	if err = ctx.Err(); err != nil {
		return CaptureResult{}, err
	}
	out.Revision = sourceobject.Identity{}
	raw := canonical(out)
	out.Revision = sourceobject.Identity{Digest: digest(raw), ByteLength: uint64(len(raw))}
	return out, nil
}

// RevalidateCapture detects changes to policy, selectors, roots, qualification,
// units, partition and exact retained reference, not just a recomputed checksum.
func RevalidateCapture(ctx context.Context, expected CaptureResult, deps census.Dependencies) error {
	return revalidateCapture(ctx, expected, deps, nil)
}

// RevalidateCaptureForInventoryRead shares the exact comparison and replay with
// ordinary revalidation. Only the explicit inventory Git resolver is reused.
func RevalidateCaptureForInventoryRead(ctx context.Context, expected CaptureResult, deps census.Dependencies, scope *capturegit.ReadScope) error {
	if scope == nil {
		return ErrInvalid
	}
	return revalidateCapture(ctx, expected, deps, scope)
}
func revalidateCapture(ctx context.Context, expected CaptureResult, deps census.Dependencies, scope *capturegit.ReadScope) error {
	actual, err := deriveCapture(ctx, expected.Capture, deps, expected.Request, scope)
	if err != nil {
		return err
	}
	if !bytes.Equal(canonical(actual), canonical(expected)) {
		return errors.New("structure capture: result differs from fresh exact-reference projection")
	}
	return nil
}
