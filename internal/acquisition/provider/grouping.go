package provider

import (
	context "context"
	json "encoding/json"
	errors "errors"
	"fmt"
	ac "lsp-trace/internal/acquisition"
	lsp "lsp-trace/internal/lsp"
	ca "lsp-trace/internal/structuralgrouping"
	wa "lsp-trace/internal/workspaceacquisition"
)

// GroupingInput reuses the native V2 pure projection policy. It does not create
// native pairs, frame identities, seals or authenticated custody. Source order
// is the original synchronous observation order recorded by this adapter.
func (r Record) GroupingInput(ctx context.Context) (ca.MixedGroupingInput, error) {
	if err := r.Validate(); err != nil {
		return ca.MixedGroupingInput{}, err
	}
	if r.Failure != "" {
		return ca.MixedGroupingInput{}, errors.New("partial source record has no grouping admission")
	}
	execution, err := r.Projection()
	if err != nil {
		return ca.MixedGroupingInput{}, err
	}
	f, err := r.groupingFacts(execution)
	if err != nil {
		return ca.MixedGroupingInput{}, err
	}
	return ca.ProjectGroupingFactsV2(ctx, f)
}

func (r Record) groupingFacts(execution ac.MixedExecutionResult) (ca.GroupingFacts, error) {
	observations := make([]Observation, 0, len(r.Observations))
	for _, o := range r.Observations {
		observations = append(observations, Observation{o.ReturnedSources, o.ID, o.Phase, o.Method, o.Params, o.Result, o.Digest, o.Error, o.ErrorCode, o.ContextStop})
	}
	return groupingFacts(r.Scope, observations, execution, func(o Observation) (Source, error) { var s Source; err := json.Unmarshal(o.Result, &s); return s, err })
}

func groupingFacts(scope Scope, observations []Observation, execution ac.MixedExecutionResult, supply func(Observation) (Source, error)) (ca.GroupingFacts, error) {
	ns := wa.Namespace{SessionID: scope.Context.SessionID, Generation: scope.Context.Generation, PositionEncoding: scope.Context.PositionEncoding, CollectionEpoch: scope.Context.ID}
	f := ca.GroupingFacts{Namespace: ns}
	bindings := map[string]string{}
	identities := map[string]wa.SourceIdentity{}
	for i, o := range observations {
		if o.Phase != "execution" {
			continue
		}
		var address struct {
			URI          string                     `json:"uri"`
			TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
			Item         *lsp.CallHierarchyItem     `json:"item"`
		}
		if err := json.Unmarshal(o.Params, &address); err != nil {
			return f, err
		}
		uri := address.URI
		if address.TextDocument.URI != "" {
			uri = address.TextDocument.URI
		}
		if address.Item != nil {
			uri = address.Item.URI
		}
		outcome := "SUCCESS"
		if o.Error != "" {
			outcome = "FAILED"
		}
		if o.Method == "source/prepareDocument" && outcome == "SUCCESS" {
			s, err := supply(o)
			if err != nil {
				return f, err
			}
			id := wa.SourceIdentity{URI: s.URI, LanguageID: s.LanguageID, ContentSHA256: s.Digest}
			identities[o.ID] = id
			bindings[s.URI] = o.ID
			witness := ca.SourceObservation{ID: o.ID, Namespace: ns, Identity: id, Encoding: ns.PositionEncoding, RevisionKind: "CONTENT_SHA256", VersionPresence: "NOT_REPORTED"}
			if s.LanguageID == "" {
				witness.Missing = append(witness.Missing, "LANGUAGE_ID")
			}
			f.Sources = append(f.Sources, witness)
		}
		snapshot := map[string]string{}
		for k, v := range bindings {
			snapshot[k] = v
		}
		returned := map[string]string{}
		for _, receipt := range o.ReturnedSources {
			returned[receipt.Identity.URI] = "" // Failed capture must not reuse a stale prior supply.
			if receipt.Source == nil || receipt.Outcome != "CAPTURED" {
				continue
			}
			ref := receipt.Source
			id := fmt.Sprintf("%s/returned-source/%d", o.ID, receipt.Identity.Ordinal)
			identity := wa.SourceIdentity{URI: ref.URI, LanguageID: ref.LanguageID, ContentSHA256: ref.Object.Digest}
			f.Sources = append(f.Sources, ca.SourceObservation{ID: id, Namespace: ns, Identity: identity, Encoding: receipt.Encoding, RevisionKind: "CONTENT_SHA256", VersionPresence: "NOT_REPORTED"})
			returned[ref.URI] = id
		}
		f.Executions = append(f.Executions, ca.GroupingExecution{ReturnedSources: returned, ID: o.ID, Query: wa.QueryIdentity{Namespace: ns, Source: identities[bindings[uri]], Method: o.Method, Params: o.Params}, Outcome: outcome, Payload: &ca.GroupingPayload{Params: o.Params, Result: o.Result}, Order: int64(i), SourceID: bindings[uri], Sources: snapshot})
	}
	for _, e := range execution.Operations {
		f.Uses = append(f.Uses, ca.GroupingUse{ExecutionID: e.Result.Binding.ExecutionID, NodeID: e.Scheduled.NodeID, Dependencies: e.Scheduled.Dependencies})
	}
	f.Results = []ca.GroupingProjection{{Request: execution.Request, Targets: execution.Targets, Graph: execution.Graph, Definitions: execution.Definitions, References: execution.References}}
	return f, nil
}
