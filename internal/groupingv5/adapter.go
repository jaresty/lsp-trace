package groupingv5

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	sg "lsp-trace/internal/structuralgrouping"
	wa "lsp-trace/internal/workspaceacquisition"
	"lsp-trace/sessionruntime"
)

// MixedV5Grouping retains the original admission envelope, not a native seal.
// Request IDs in Input name acquisition requests, never transport executions.
// Correspondence is namespace-qualified; native node IDs alone are not endpoints.
type MixedV5Grouping struct {
	Envelope          []byte
	EnvelopeSHA256    string
	AcquisitionSHA256 string
	Input             sg.MixedGroupingInput
	Correspondence    []MixedV5EndpointCorrespondence
}
type MixedV5EndpointCorrespondence struct {
	Namespace    wa.Namespace
	EndpointID   string
	NativeNodeID string
}

// ProjectMixedV5GroupingInput revalidates the complete mixed envelope before
// adapting replay-admitted observations into the existing pure V2 policy. It
// confers no native frame identity, seal, analyzed-source or invocation custody.
func ProjectMixedV5GroupingInput(ctx context.Context, raw []byte) (MixedV5Grouping, error) {
	var out MixedV5Grouping
	if err := ctx.Err(); err != nil {
		return out, err
	}
	// Own the bytes used for both admission and the returned identity.
	raw = bytes.Clone(raw)
	if _, err := graphprovenance.ValidateFor(raw, graphprovenance.Family, "v5"); err != nil {
		return out, err
	}
	var envelope graphprovenance.EvidenceV5
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return out, err
	}
	if envelope.MixedProfile != graphprovenance.MixedProfileV5 || envelope.MixedAcquisition == nil {
		return out, fmt.Errorf("mixed grouping requires the mixed V5 acquisition profile")
	}
	var carrier graphprovenance.EvidenceV2
	if err := json.Unmarshal(envelope.MixedAcquisition.Bytes, &carrier); err != nil {
		return out, err
	}
	facts, err := Facts(carrier.Acquisition)
	if err != nil {
		return out, err
	}
	input, err := sg.ProjectGroupingFactsV2(ctx, facts)
	if err != nil {
		return out, err
	}
	out = MixedV5Grouping{Envelope: raw, EnvelopeSHA256: rawDigest(raw), AcquisitionSHA256: envelope.MixedAcquisition.SHA256, Input: input}
	for _, n := range input.Nodes {
		out.Correspondence = append(out.Correspondence, MixedV5EndpointCorrespondence{facts.Namespace, n.ID, n.Node.ID})
	}
	return out, nil
}

// The caller has fully replay-admitted r. Array order is the retained scheduler
// order. Source dependencies refer to actual preceding successful supply records;
// they are projection witnesses, not restored native OperationEvents.

func Facts(r ac.Result) (sg.GroupingFacts, error) {
	c := r.Request.Context
	ns := wa.Namespace{SessionID: c.SessionID, Generation: c.Generation, PositionEncoding: c.PositionEncoding, CollectionEpoch: c.ID}
	f := sg.GroupingFacts{Namespace: ns}
	bindings := map[string]string{}
	identities := map[string]wa.SourceIdentity{}
	for order, rec := range r.Requests {
		var address struct {
			URI          string                     `json:"uri"`
			TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
			Item         *lsp.CallHierarchyItem     `json:"item"`
		}
		if len(rec.Params) > 0 {
			if err := json.Unmarshal(rec.Params, &address); err != nil {
				return f, err
			}
		}
		uri := address.URI
		if address.TextDocument.URI != "" {
			uri = address.TextDocument.URI
		}
		if address.Item != nil {
			uri = address.Item.URI
		}
		result := bytes.Clone(rec.Response)
		if rec.Method == "source/prepareDocument" && rec.Outcome == "SUCCESS" {
			var supply ac.Supply
			if err := json.Unmarshal(rec.Response, &supply); err != nil {
				return f, err
			}
			if supply.URI == uri && len(supply.Observation) > 0 {
				var observed sessionruntime.DocumentSupply
				if err := json.Unmarshal(supply.Observation, &observed); err != nil {
					return f, err
				}
				id := wa.SourceIdentity{URI: observed.URI, LanguageID: supply.LanguageID, Version: int64(observed.DocumentVersion), ContentSHA256: rawDigest(observed.Content)}
				s := sg.SourceObservation{ID: rec.ID, Namespace: ns, Identity: id, Encoding: ns.PositionEncoding, RevisionKind: "DOCUMENT_VERSION", VersionPresence: "OBSERVED"}
				if id.LanguageID == "" {
					s.Missing = append(s.Missing, "LANGUAGE_ID")
				}
				if id.Version <= 0 {
					s.Missing = append(s.Missing, "DOCUMENT_VERSION")
				}
				if observed.Content == nil {
					s.Missing = append(s.Missing, "SUPPLIED_CONTENT")
				}
				f.Sources = append(f.Sources, s)
				bindings[uri] = rec.ID
				identities[rec.ID] = id
			}
		}
		if (rec.Method == "textDocument/definition" || rec.Method == "textDocument/references") && rec.Outcome == "SUCCESS" {
			var observation ac.DefinitionObservation
			if err := json.Unmarshal(rec.Response, &observation); err != nil {
				return f, err
			}
			var pair struct{ ResultBase64 []byte }
			if err := json.Unmarshal(observation.Pair, &pair); err != nil {
				return f, err
			}
			result = bytes.Clone(pair.ResultBase64)
		}
		snapshot := map[string]string{}
		for uri, id := range bindings {
			snapshot[uri] = id
		}
		e := sg.GroupingExecution{ID: rec.ID, Query: wa.QueryIdentity{Namespace: ns, Source: identities[bindings[uri]], Method: rec.Method, Params: bytes.Clone(rec.Params)}, Outcome: rec.Outcome, Order: int64(order), SourceID: bindings[uri], Sources: snapshot}
		if rec.CaptureComplete {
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
	f.Results = []sg.GroupingProjection{{Request: r.Request, Targets: r.Targets, Graph: r.Graph, Definitions: r.Definitions, References: r.References}}
	return f, nil
}
func rawDigest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
