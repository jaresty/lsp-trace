package censusacquisition

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"

	"lsp-trace/internal/captureset"
	"lsp-trace/internal/graphprovenance"
)

// AcquiredWorkspace contains the exact public artifact and producer-returned
// session identity/version. It is not a transport authentication assertion.
type AcquiredWorkspace struct {
	Session SessionIdentity
	Version string
	Raw     []byte
}

// WorkspaceAcquirer is deliberately separate from the private AcquireV5 seam.
// The adapter must bind the session before/after execution and return its exact
// V3 bytes, never synthesize an empty carrier from an execution error.
type WorkspaceAcquirer interface {
	AcquireWorkspace(context.Context, BatchRequest) (AcquiredWorkspace, error)
}

type WorkspaceConstituent struct {
	BatchID  string
	Ordinal  int
	Version  string
	Raw      []byte
	Identity captureset.ConstituentV2
}

// WorkspaceProjection is data, not publication or completion authority. Public
// fields permit transport, but consumers must use CloneWorkspaceProjection or
// ValidateWorkspaceProjection before reading untrusted/mutated projections.
// Discovery and Planning retain the inputs needed to reconstruct exact requests.
type WorkspaceProjection struct {
	Session       SessionIdentity
	CensusID      string
	Workspace     string
	Discovery     Discovery
	Planning      PlanningConfig
	Batches       []BatchRequest
	Constituents  []WorkspaceConstituent
	Manifest      captureset.ManifestV2
	ManifestBytes []byte
}

// WorkspaceCore owns no lifecycle, filesystem traversal, publication root,
// grouping, continuation handoff, or private V5 admission.
type WorkspaceCore struct {
	Discoverer   Discoverer
	Acquirer     WorkspaceAcquirer
	Planning     *PlanningConfig
	OnErrorPhase func(Phase)
}

func (c WorkspaceCore) Run(ctx context.Context, s SessionIdentity) (projection WorkspaceProjection, runErr error) {
	phase := PhaseInput
	defer func() {
		if runErr != nil && c.OnErrorPhase != nil {
			c.OnErrorPhase(phase)
		}
	}()
	if err := ctx.Err(); err != nil {
		return WorkspaceProjection{}, err
	}
	if err := s.Validate(); err != nil {
		return WorkspaceProjection{}, err
	}
	planning, err := resolvePlanning(c.Planning)
	if err != nil {
		return WorkspaceProjection{}, err
	}
	if c.Discoverer == nil || c.Acquirer == nil {
		return WorkspaceProjection{}, errors.New("workspace discoverer and acquirer required")
	}
	phase = PhaseDiscovery
	d, err := c.Discoverer.Discover(ctx, s)
	if err != nil {
		return WorkspaceProjection{}, fmt.Errorf("workspace discovery: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return WorkspaceProjection{}, err
	}
	d = cloneDiscovery(d)
	phase = PhasePlanning
	batches, targets, err := planWorkspace(s, d, &planning)
	if err != nil {
		return WorkspaceProjection{}, err
	}
	p := WorkspaceProjection{Session: s, CensusID: batches[0].CensusID, Workspace: d.Workspace, Discovery: d, Planning: planning, Batches: batches, Constituents: make([]WorkspaceConstituent, len(batches))}
	for i, request := range batches {
		phase = PhaseBatchAcquire
		if err := ctx.Err(); err != nil {
			return WorkspaceProjection{}, failBatch(i, err)
		}
		got, err := c.Acquirer.AcquireWorkspace(ctx, cloneBatchRequest(request))
		if err != nil {
			return WorkspaceProjection{}, failBatch(i, fmt.Errorf("workspace acquire: %w", err))
		}
		if err := ctx.Err(); err != nil {
			return WorkspaceProjection{}, failBatch(i, err)
		}
		phase = PhaseBatchAdmission
		if got.Session != s || got.Version != graphprovenance.VersionV3 {
			return WorkspaceProjection{}, failBatch(i, errors.New("workspace acquired session/version drift"))
		}
		raw := append([]byte(nil), got.Raw...)
		// This MUST use the retained request, not a request reconstructed from the
		// returned carrier (which could legitimize a producer substitution).
		if err := ValidateWorkspaceBatchArtifact(raw, request, d.Workspace); err != nil {
			return WorkspaceProjection{}, failBatch(i, err)
		}
		identity, err := captureset.AdmitConstituentV2(raw)
		if err != nil {
			return WorkspaceProjection{}, failBatch(i, err)
		}
		p.Constituents[i] = WorkspaceConstituent{BatchID: request.BatchID, Ordinal: i, Version: got.Version, Raw: raw, Identity: identity}
	}
	phase = PhaseManifest
	if err := ctx.Err(); err != nil {
		return WorkspaceProjection{}, err
	}
	p.Manifest, err = workspaceManifest(p, targets)
	if err != nil {
		return WorkspaceProjection{}, err
	}
	p.ManifestBytes, err = captureset.EncodeCanonicalV2(p.Manifest)
	if err != nil {
		return WorkspaceProjection{}, err
	}
	out, err := CloneWorkspaceProjection(p)
	if err != nil {
		return WorkspaceProjection{}, err
	}
	if err := ctx.Err(); err != nil {
		return WorkspaceProjection{}, err
	}
	return out, nil
}

func workspaceManifest(p WorkspaceProjection, targets []captureset.TargetV2) (captureset.ManifestV2, error) {
	plan := captureset.PlanV2{Workspace: p.Workspace, SessionID: p.Session.SessionID, Generation: p.Session.Generation, CensusPolicy: CensusPolicy, DuplicatePolicy: DuplicatePolicy, FileLedger: p.Discovery.FileLedger, SymbolLedger: p.Discovery.SymbolLedger, Targets: targets, Constituents: make([]captureset.ConstituentV2, len(p.Constituents)), Batches: make([]captureset.BatchV2, len(p.Batches))}
	raw := make([][]byte, len(p.Constituents))
	start := 0
	for i, b := range p.Batches {
		plan.Batches[i] = captureset.BatchV2{Batch: captureset.Batch{Ordinal: i, TargetStart: start, TargetCount: len(b.Targets), ConstituentIndex: i}, CanonicalSeedsV2: string(b.CanonicalSeedsV2), CanonicalSeedsV2SHA256: rawDigest(b.CanonicalSeedsV2), DownDepth: b.DownDepth, UpDepth: b.UpDepth}
		start += len(b.Targets)
		plan.Constituents[i], raw[i] = p.Constituents[i].Identity, p.Constituents[i].Raw
	}
	m, err := captureset.PrepareV2(plan)
	if err != nil {
		return captureset.ManifestV2{}, err
	}
	if _, err := captureset.VerifyEvidenceV2(m, raw); err != nil {
		return captureset.ManifestV2{}, err
	}
	return m, nil
}

// ValidateWorkspaceProjection replays pure planning and validates every actual
// retained request before exact carrier/manifest verification. It grants no
// producer transport or analyzed-source authentication.
func ValidateWorkspaceProjection(p WorkspaceProjection) error {
	if p.Workspace != p.Discovery.Workspace || p.Session != p.Discovery.Session {
		return errors.New("workspace projection discovery identity mismatch")
	}
	batches, targets, err := planWorkspace(p.Session, p.Discovery, &p.Planning)
	if err != nil {
		return err
	}
	if len(batches) == 0 || len(p.Constituents) != len(batches) || !reflect.DeepEqual(batches, p.Batches) || p.CensusID != batches[0].CensusID {
		return errors.New("workspace projection request/partition mismatch")
	}
	for i, request := range p.Batches {
		c := p.Constituents[i]
		if c.BatchID != request.BatchID || c.Ordinal != i || c.Version != graphprovenance.VersionV3 {
			return errors.New("workspace constituent assignment/version mismatch")
		}
		if err := ValidateWorkspaceBatchArtifact(c.Raw, request, p.Workspace); err != nil {
			return err
		}
		if err := captureset.VerifyConstituentV2(c.Identity, c.Raw); err != nil {
			return err
		}
	}
	expected, err := workspaceManifest(p, targets)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(expected, p.Manifest) {
		return errors.New("workspace projection manifest mismatch")
	}
	raw, err := captureset.EncodeCanonicalV2(expected)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, p.ManifestBytes) {
		return errors.New("workspace projection manifest bytes mismatch")
	}
	return nil
}

// CloneWorkspaceProjection validates both retained inputs and exact evidence,
// then returns a detached copy. It never routes public V3 through CloneProjection.
func CloneWorkspaceProjection(p WorkspaceProjection) (WorkspaceProjection, error) {
	if err := ValidateWorkspaceProjection(p); err != nil {
		return WorkspaceProjection{}, err
	}
	q := p
	q.Discovery = cloneDiscovery(p.Discovery)
	q.Batches = make([]BatchRequest, len(p.Batches))
	for i := range p.Batches {
		q.Batches[i] = cloneBatchRequest(p.Batches[i])
	}
	q.Constituents = append([]WorkspaceConstituent(nil), p.Constituents...)
	for i := range q.Constituents {
		q.Constituents[i].Raw = append([]byte(nil), p.Constituents[i].Raw...)
	}
	q.ManifestBytes = append([]byte(nil), p.ManifestBytes...)
	// Decode has no aggregate size veto and validates canonical manifest bytes.
	var err error
	q.Manifest, err = captureset.DecodeV2(q.ManifestBytes)
	if err != nil {
		return WorkspaceProjection{}, err
	}
	return q, nil
}
