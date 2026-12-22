package censusacquisition

import (
	"context"
	"encoding/json"
	"fmt"
	sg "lsp-trace/internal/structuralgrouping"
	wa "lsp-trace/internal/workspaceacquisition"
	"sort"
)

const RetainedWorkspaceGroupingVersionV3 = "lsp-trace.retained-workspace-mixed-grouping.v3"

// SharedRetainedGrouping adapts validated native evidence to the same result
// consumed by public mixed views. Hashed supply IDs identify retained source
// observations, not invented execution IDs or restored session capabilities.
func SharedRetainedGrouping(ctx context.Context, seal MixedSeal, p sg.Parameters) (RetainedWorkspaceGrouping, error) {
	occ, err := ConsumeMixedOccurrences(ctx, seal)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	c, err := decodeMixed(seal.raw)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	legacy, err := nativeGroupingFacts(c)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	f := sharedFacts(legacy)
	f.Sources = nil
	byIdentity := map[wa.SourceIdentity]string{}
	unique := map[string]string{}
	ambiguous := map[string]bool{}
	for _, s := range c.AllSources() {
		identity := sourceID(s)
		if byIdentity[identity] != "" {
			continue
		}
		id := mixedHash("retained-source-observation-v1", s)
		byIdentity[identity] = id
		if prior := unique[identity.URI]; prior != "" && prior != id {
			ambiguous[identity.URI] = true
		}
		unique[identity.URI] = id
		f.Sources = append(f.Sources, sg.SourceObservation{ID: id, Namespace: c.Namespace, Identity: identity, Encoding: s.Encoding, RevisionKind: "DOCUMENT_VERSION", VersionPresence: "OBSERVED"})
	}
	sort.Slice(f.Sources, func(i, j int) bool { return f.Sources[i].ID < f.Sources[j].ID })
	for i := range f.Executions {
		e := &f.Executions[i]
		e.SourceID = byIdentity[e.Query.Source]
		e.Sources = map[string]string{}
		for uri, id := range unique {
			if !ambiguous[uri] {
				e.Sources[uri] = id
			}
		}
		if e.SourceID != "" {
			e.Sources[e.Query.Source.URI] = e.SourceID
		}
	}
	in := sg.MixedGroupingInput{Version: sg.InputVersion, SealDigest: seal.Digest(), EndpointPolicy: sg.MixedEndpointPolicy, WeightPolicy: sg.MixedWeightPolicyV2, PolicyStatus: "CANDIDATE_UNQUALIFIED", Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED"}
	in, err = sg.ProjectFacts(ctx, f, occ, in)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	result, err := sg.Compute(ctx, in, "MIXED_SEAL", seal.Bytes(), p)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	d := result.Document()
	rawInput, err := json.Marshal(in)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	doc := RetainedWorkspaceGroupingDocument{Status: d.Status, Completeness: d.Completeness, Absence: d.Absence, Version: RetainedWorkspaceGroupingVersionV3, PolicyStatus: in.PolicyStatus, ClaimCeiling: "PROVISIONAL;AUTHORITY_0;ACCEPTED_FALSE;COMPLETENESS_UNKNOWN;ABSENCE_PROHIBITED;ANALYZED_VERSION_UNVERIFIED", InputDigest: rawDigest(rawInput), NumericPolicy: fmt.Sprintf("%s;EXPLICIT_PARAMETERS", sg.MixedWeightPolicyV2), Input: d.Input, Math: d.Math, Shared: &d}
	raw, err := json.Marshal(doc)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	return RetainedWorkspaceGrouping{raw: raw, digest: rawDigest(raw)}, nil
}
