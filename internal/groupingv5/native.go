package groupingv5

import (
	"bytes"
	"context"
	"encoding/json"
	ac "lsp-trace/internal/acquisition"
	gp "lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	sg "lsp-trace/internal/structuralgrouping"
	wa "lsp-trace/internal/workspaceacquisition"
)

// ProjectNativeGroupingInput freshly admits native evidence through the host
// root. Neither exported views nor graph-only derivatives grant admission.
func ProjectNativeGroupingInput(ctx context.Context, root *publication.Root, raw []byte) (NativeGrouping, error) {
	opened, err := gp.OpenNativeRecordBytes(ctx, root, raw, gp.NativeRetentionLimits{}, nil)
	if err != nil {
		return NativeGrouping{}, err
	}
	facts, err := nativeFacts(opened)
	if err != nil {
		return NativeGrouping{}, err
	}
	input, err := sg.ProjectGroupingFactsV2(ctx, facts)
	if err != nil {
		return NativeGrouping{}, err
	}
	out := NativeGrouping{Record: bytes.Clone(raw), RecordSHA256: rawDigest(raw), Input: input}
	for _, n := range input.Nodes {
		out.Correspondence = append(out.Correspondence, NativeEndpointCorrespondence{facts.Namespace, n.ID, n.Node.ID})
	}
	return out, ctx.Err()
}

func nativeFacts(opened gp.NativeOpened) (sg.GroupingFacts, error) {
	record, v := opened.Record, opened.Views
	c := record.Intent.Request.Context
	ns := wa.Namespace{SessionID: c.SessionID, Generation: c.Generation, PositionEncoding: c.PositionEncoding, CollectionEpoch: c.ID}
	f := sg.GroupingFacts{Namespace: ns}
	bindings := map[string]string{}
	identities := map[string]wa.SourceIdentity{}
	for order, row := range record.Operations {
		rec := row.Observation
		var address struct {
			URI          string                     `json:"uri"`
			TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
			Item         *lsp.CallHierarchyItem     `json:"item"`
		}
		if err := json.Unmarshal(rec.Params, &address); err != nil {
			return f, err
		}
		uri := address.URI
		if address.TextDocument.URI != "" {
			uri = address.TextDocument.URI
		}
		if address.Item != nil {
			uri = address.Item.URI
		}
		result := bytes.Clone(rec.Protocol)
		if s := rec.Source; s != nil && s.ObservationPresent && s.Content != nil {
			id := wa.SourceIdentity{URI: s.URI, LanguageID: s.LanguageID, ContentSHA256: s.Content.Digest}
			observation := sg.SourceObservation{ID: rec.ID, Namespace: ns, Identity: id, Encoding: ns.PositionEncoding, RevisionKind: "DOCUMENT_VERSION", VersionPresence: "UNKNOWN"}
			if s.Version != nil {
				id.Version = *s.Version
				observation.VersionPresence = "OBSERVED"
			} else {
				observation.Missing = append(observation.Missing, "DOCUMENT_VERSION")
			}
			observation.Identity = id
			if id.LanguageID == "" {
				observation.Missing = append(observation.Missing, "LANGUAGE_ID")
			}
			f.Sources = append(f.Sources, observation)
			bindings[uri] = rec.ID
			identities[rec.ID] = id
		}
		if rec.ProtocolKind == "LSP_LOCATION_PAIR" {
			var pair struct{ ResultBase64 []byte }
			if err := json.Unmarshal(rec.Protocol, &pair); err != nil {
				return f, err
			}
			result = bytes.Clone(pair.ResultBase64)
		}
		snapshot := map[string]string{}
		for uri, id := range bindings {
			snapshot[uri] = id
		}
		e := sg.GroupingExecution{ID: rec.ID, Query: wa.QueryIdentity{Namespace: ns, Source: identities[bindings[uri]], Method: rec.Method, Params: bytes.Clone(rec.Params)}, Outcome: rec.Outcome, Order: int64(order), SourceID: bindings[uri], Sources: snapshot}
		if rec.CaptureComplete && rec.Source == nil {
			e.Payload = &sg.GroupingPayload{Params: e.Query.Params, Result: result}
		}
		f.Executions = append(f.Executions, e)
		if rec.Method == "textDocument/definition" || rec.Method == "textDocument/references" {
			u := sg.GroupingUse{ExecutionID: rec.ID, NodeID: rec.NodeID}
			if id := bindings[uri]; id != "" {
				u.Dependencies = []ac.OperationDependency{{ExecutionID: id, Method: "source/prepareDocument", Ordinal: -1}}
			}
			f.Uses = append(f.Uses, u)
		}
	}
	f.Results = []sg.GroupingProjection{{Request: record.Intent.Request, Targets: v.Targets, Graph: v.Graph, Definitions: v.Definitions, References: v.References}}
	return f, nil
}
