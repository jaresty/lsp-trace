package graphprovenance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/seedbinding"
)

const MixedProfileV5 = "MIXED_RELATION_ACQUISITION_V2_V1"
const AcquisitionV2SchemaID = "https://jaresty.github.io/lsp-trace/schemas/lsp-trace.graph-provenance.v2.schema.json"

// V5Enrichment records the only external inputs to graph enrichment. These are
// assertions from the existing executor custody boundary, not authenticated
// acquisition history. In particular an unsigned artifact cannot attest that
// its profile was never stripped or that its host receipt was actually issued.
type V5Enrichment struct {
	ServerCommand string              `json:"server_command"`
	Custody       *V5CustodyAssertion `json:"custody,omitempty"`
}
type V5CustodyAssertion struct {
	Provenance    seedbinding.CustodyMode `json:"provenance"`
	Authenticated bool                    `json:"authenticated"`
	HostReceiptID string                  `json:"host_receipt_id,omitempty"`
}
type MixedAcquisitionV5 struct {
	SchemaID   string       `json:"schema_id"`
	Bytes      []byte       `json:"bytes"`
	SHA256     string       `json:"sha256"`
	Enrichment V5Enrichment `json:"enrichment"`
}

// ProjectGraphV5 is the deterministic native projection shared by execution and
// mixed-profile admission. No acquisition relation is promoted to a CALLS edge.
func ProjectGraphV5(result acquisition.Result, workspace string, in V5Enrichment) ([]byte, error) {
	raw, err := json.Marshal(result.Graph)
	if err != nil {
		return nil, err
	}
	g, err := graph.DecodeNativeV3(raw)
	if err != nil {
		return nil, err
	}
	siblingBytes, err := json.Marshal(result.Graph.SiblingCandidates)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(siblingBytes, &g.SiblingCandidates); err != nil {
		return nil, err
	}
	if len(g.SiblingCandidates) > 0 && in.Custody != nil && in.Custody.Provenance == seedbinding.VerifiedHost && (!in.Custody.Authenticated || in.Custody.HostReceiptID == "") {
		return nil, errors.New("verified host custody requires an exact host receipt identifier")
	}
	g.SchemaVersion = graph.SchemaVersionV5
	g.Invocation.WorkspaceURI = workspace
	g.Invocation.Server.Command = in.ServerCommand
	g.Invocation.Expansion.TopmostSiblings = result.Request.TopmostSiblings
	g.Invocation.Expansion.TopmostSiblingOutcome = graph.TopmostSiblingNotRequested
	if result.Request.TopmostSiblings {
		g.Invocation.Expansion.TopmostSiblingOutcome = graph.TopmostSiblingNoExactRelations
		if len(g.SiblingCandidates) > 0 {
			g.Invocation.Expansion.TopmostSiblingOutcome = graph.TopmostSiblingExactRelationsFound
		}
	}
	seeds := map[string]graph.InvocationSeed{}
	for _, s := range g.Invocation.Seeds {
		seeds[s.Label] = s
	}
	invocationID := g.Invocation.Provenance.InvocationID
	if invocationID == "" {
		invocationID = graph.Unknown
	}
	serverVersion := g.Invocation.Provenance.ServerVersion
	if serverVersion == "" {
		serverVersion = graph.Unknown
	}
	for i := range g.SiblingCandidates {
		c := &g.SiblingCandidates[i]
		seed := seeds[c.SeedLabel]
		c.SeedIdentity = invocationID + ":" + seed.Label + ":" + seed.At
		c.ProviderEvidence = []string{fmt.Sprintf("command=%s;server_version=%s;invocation=%s", in.ServerCommand, serverVersion, invocationID)}
		c.SourceDigests = []string{"candidate=" + seed.ContentSHA256, "origin=" + seed.ContentSHA256}
		c.Custody = graph.SourceCustodyEvidence{Class: graph.SourceCustodyCallerAssertedLocal, SourceContentSHA256: seed.ContentSHA256, ClaimCeiling: "NO_AUTHENTICATED_ANALYZED_SOURCE_IDENTITY"}
		if in.Custody == nil {
			c.Custody.Class = graph.SourceCustodyMissing
			c.Custody.SourceContentSHA256 = ""
		} else if in.Custody.Provenance == seedbinding.VerifiedHost {
			c.Custody.Class = graph.SourceCustodyVerifiedHost
			c.Custody.HostReceiptID = in.Custody.HostReceiptID
		}
	}
	g.Canonicalize()
	return json.Marshal(g)
}

// CaptureMixedV5 accepts the exact admitted CaptureV2 serialization. The complete
// carrier is retained, including D/R, gaps, omissions and request outcomes.
func CaptureMixedV5(carrier []byte, sessionID string, generation uint64, query manageddiagnostic.QueryResult, seedSpec []byte, enrichment V5Enrichment) ([]byte, error) {
	s, err := admitMixedCarrierV5(carrier, sessionID, generation)
	if err != nil {
		return nil, err
	}
	workspace, err := mixedWorkspaceV5(s.WorkspaceURI)
	if err != nil {
		return nil, err
	}
	native, err := projectMixedGraphV5(s.Acquisition, workspace, enrichment)
	if err != nil {
		return nil, err
	}
	if seedSpec != nil {
		if err = validateSeedSpecBytes(seedSpec); err != nil {
			return nil, err
		}
	}
	m := &MixedAcquisitionV5{SchemaID: AcquisitionV2SchemaID, Bytes: bytes.Clone(carrier), SHA256: digest(VersionV5+":mixed-acquisition", carrier), Enrichment: enrichment}
	return captureV5Profile(native, sessionID, generation, query, seedSpec, m, s)
}

func projectMixedGraphV5(result acquisition.Result, workspace string, enrichment V5Enrichment) ([]byte, error) {
	siblings, err := acquisition.ReplaySiblingCandidatesForProjection(result)
	if err != nil {
		return nil, err
	}
	result.Graph.SiblingCandidates = siblings
	return ProjectGraphV5(result, workspace, enrichment)
}

func admitMixedCarrierV5(raw []byte, sessionID string, generation uint64) (*EvidenceV2, error) {
	if _, err := ValidateFor(raw, Family, "v2"); err != nil {
		return nil, fmt.Errorf("V5 mixed acquisition: %w", err)
	}
	var s EvidenceV2
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	ac := s.Acquisition
	if ac.Policy != acquisition.MixedRelationPolicy || ac.Request.Context.SessionID != sessionID || ac.Request.Context.Generation != generation {
		return nil, errors.New("V5 mixed acquisition policy/session/generation mismatch")
	}
	return &s, nil
}
func mixedWorkspaceV5(workspace string) (string, error) {
	u, err := url.Parse(workspace)
	if err != nil || u.Scheme != "file" || u.Host != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("V5 mixed workspace invalid")
	}
	return u.Path, nil
}

func validateMixedV5(e EvidenceV5, native []byte) error {
	if e.MixedProfile == "" && e.MixedAcquisition == nil {
		return nil
	}
	if e.MixedProfile != MixedProfileV5 || e.MixedAcquisition == nil {
		return errors.New("V5 mixed profile requires exact acquisition carrier")
	}
	m := e.MixedAcquisition
	if m.SchemaID != AcquisitionV2SchemaID || m.SHA256 != digest(VersionV5+":mixed-acquisition", m.Bytes) {
		return errors.New("V5 mixed acquisition identity/digest mismatch")
	}
	s, err := admitMixedCarrierV5(m.Bytes, e.SessionID, e.Generation)
	if err != nil {
		return err
	}
	workspace, err := mixedWorkspaceV5(s.WorkspaceURI)
	if err != nil {
		return err
	}
	expected, err := projectMixedGraphV5(s.Acquisition, workspace, m.Enrichment)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, native) {
		return errors.New("V5 mixed native graph projection mismatch")
	}
	projected := EvidenceV5{Supplies: []SupplyReceiptV2{}, Captures: []Receipt{}, Bindings: []BindingV2{}}
	if err := projectSourceV5(&projected, s, native); err != nil {
		return err
	}
	// Compare the entire source projection, including order, nil/empty forms,
	// ceilings, budget, observations and every binding; no field is ignored.
	source := func(x EvidenceV5) []byte {
		b, _ := json.Marshal(struct {
			Workspace    string
			Analyzed     string
			Completeness string
			Budget       CaptureBudgetV2
			Supplies     []SupplyReceiptV2
			Captures     []Receipt
			Bindings     []BindingV2
		}{x.WorkspaceURI, x.AnalyzedVersion, x.DependencyCompleteness, x.CaptureBudget, x.Supplies, x.Captures, x.Bindings})
		return b
	}
	if !bytes.Equal(source(e), source(projected)) {
		return errors.New("V5 mixed source projection mismatch")
	}
	return nil
}

// ValidateGraphOnlyV5 composes full provenance admission with the explicit
// non-mixed consumer boundary. Mixed evidence is valid, but not complete input
// for a consumer that only understands the native graph.
func ValidateGraphOnlyV5(raw []byte) (string, error) {
	version, err := ValidateFor(raw, Family, "v5")
	if err != nil {
		return "", err
	}
	var e EvidenceV5
	if err = json.Unmarshal(raw, &e); err != nil {
		return "", err
	}
	if err = RejectMixedGraphOnlyV5(e); err != nil {
		return "", err
	}
	return version, nil
}

// RejectMixedGraphOnlyV5 is the admission boundary for consumers that implement
// only graph semantics, not the retained mixed acquisition profile.
func RejectMixedGraphOnlyV5(e EvidenceV5) error {
	if e.MixedProfile != "" || e.MixedAcquisition != nil {
		return errors.New("mixed V5 acquisition is not supported by graph-only consumers")
	}
	return nil
}
