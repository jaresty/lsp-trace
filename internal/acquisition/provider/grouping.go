package provider

import (
	"context"
	"encoding/json"
	"errors"
	ac "lsp-trace/internal/acquisition"
	ca "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/lsp"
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
	ns := wa.Namespace{SessionID: r.Scope.Context.SessionID, Generation: r.Scope.Context.Generation, PositionEncoding: r.Scope.Context.PositionEncoding, CollectionEpoch: r.Scope.Context.ID}
	f := ca.GroupingFacts{Namespace: ns, Sources: map[string]wa.SourceIdentity{}}
	for _, s := range r.Sources {
		f.Sources[s.URI] = wa.SourceIdentity{URI: s.URI, LanguageID: s.LanguageID, Version: 1, ContentSHA256: s.Digest}
	}
	for i, o := range r.Observations {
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
		f.Executions = append(f.Executions, ca.GroupingExecution{ID: o.ID, Query: wa.QueryIdentity{Namespace: ns, Source: f.Sources[uri], Method: o.Method, Params: o.Params}, Outcome: outcome, Payload: &ca.GroupingPayload{Params: o.Params, Result: o.Result}, Order: int64(i)})
	}
	for _, e := range execution.Operations {
		f.Uses = append(f.Uses, ca.GroupingUse{ExecutionID: e.Result.Binding.ExecutionID, NodeID: e.Scheduled.NodeID, Dependencies: e.Scheduled.Dependencies})
	}
	f.Results = []ca.GroupingProjection{{Request: execution.Request, Targets: execution.Targets, Graph: execution.Graph, Definitions: execution.Definitions, References: execution.References}}
	return f, nil
}
