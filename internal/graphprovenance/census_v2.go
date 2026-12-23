package graphprovenance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
)

// CensusV2 addresses /graph/... in authoritative GraphBytes and
// /acquisition/... in the complete descriptor. It derives locators from Request,
// never from resolution success, and does not interpret names or free text.
func CensusV2(r acquisition.Result) ([]BindingV2, error) {
	return censusSourceBindings(r, true)
}

// Native capture reuses exactly the existing source-locator walk, without
// electing the obsolete embedded-envelope retention ceilings.
func censusSourceBindings(r acquisition.Result, legacyCeilings bool) ([]BindingV2, error) {
	graphBytes, err := json.Marshal(r.Graph)
	if err != nil {
		return nil, err
	}
	if legacyCeilings {
		if err = preflightGraphV2(graphBytes); err != nil {
			return nil, err
		}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	if legacyCeilings {
		if err = preflightV2(raw, MaxEnvelopeBytesV2); err != nil {
			return nil, err
		}
	}
	if err = acquisition.ValidateResult(r); err != nil {
		return nil, err
	}
	var doc map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err = d.Decode(&doc); err != nil {
		return nil, err
	}
	var native struct {
		Nodes            []graph.Node            `json:"nodes"`
		PortableLocators []graph.PortableLocator `json:"portable_locators"`
	}
	if err = json.Unmarshal(graphBytes, &native); err != nil {
		return nil, err
	}
	nodes := map[string]string{}
	nodeRanges := map[string]any{}
	graphDoc := doc["graph"].(map[string]any)
	graphNodes, _ := graphDoc["nodes"].([]any)
	for i, n := range native.Nodes {
		nodes[n.ID] = n.URI
		nodeRanges[n.ID] = graphNodes[i].(map[string]any)["range"]
	}
	// Native admission above establishes unique node IDs and valid projections.
	// Portable sources carry a node reference, not a sibling declaration range.
	// Bind only exact typed carrier indices; never infer ownership from URI/name.
	portableRanges := map[string]any{}
	for i, l := range native.PortableLocators {
		if l.Provenance != nil {
			portableRanges[fmt.Sprintf("/graph/portable_locators/%d/provenance/source/selection_range", i)] = nodeRanges[l.Provenance.Source.NodeID]
		}
	}
	callers := map[string]string{}
	for _, edge := range r.Graph.Edges {
		callers[edge.RelationID] = nodes[edge.CallerNodeID]
	}
	labels := map[string]string{r.Request.Root.ID: r.Request.Root.Locator.URI}
	for _, t := range r.Request.RequiredTargets {
		labels[t.ID] = t.Locator.URI
	}
	out := []BindingV2{}
	used := 0
	var failure error
	add := func(pointer, uri string) {
		if failure != nil {
			return
		}
		used += len(pointer) + len(uri) + 128
		if legacyCeilings && (len(out) >= MaxBindings || used > MaxCensusBytes) {
			failure = errors.New("V2 census budget exceeded")
			return
		}
		attr := "SOURCE"
		if uri == "" {
			attr = "NON_SOURCE"
		}
		status := "SOURCE_REFERENCE"
		if attr == "NON_SOURCE" {
			status = "NON_SOURCE"
		}
		out = append(out, BindingV2{Pointer: pointer, URI: uri, Attribution: attr, AnchorStatus: status, ReceiptIDs: []string{}})
	}
	coordinate := func(pointer, uri string, valid bool) {
		add(pointer, uri)
		if failure == nil && uri != "" {
			out[len(out)-1].AnchorStatus = "INVALID_COORDINATES"
			if valid {
				out[len(out)-1].AnchorStatus = "VALID_COORDINATES"
			}
		}
	}
	escape := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1") }
	var walk func(any, string, string)
	walk = func(value any, p, symbolURI string) {
		if failure != nil {
			return
		}
		switch v := value.(type) {
		case map[string]any:
			text := func(k string) string { s, _ := v[k].(string); return s }
			uri := text("uri")
			if strings.HasPrefix(p, "/acquisition/requests/") && strings.Count(p, "/") == 3 {
				method := text("method")
				if method == "textDocument/documentSymbol" {
					params, _ := v["params"].(map[string]any)
					document, _ := params["textDocument"].(map[string]any)
					symbolURI, _ = document["uri"].(string)
				}
				if method == "callHierarchy/incomingCalls" || method == "callHierarchy/outgoingCalls" {
					rows, _ := v["response"].([]any)
					for i, row := range rows {
						call, _ := row.(map[string]any)
						owner := nodes[text("node_id")]
						if method == "callHierarchy/incomingCalls" {
							from, _ := call["from"].(map[string]any)
							owner, _ = from["uri"].(string)
						}
						ranges, _ := call["fromRanges"].([]any)
						for j := range ranges {
							coordinate(fmt.Sprintf("%s/response/%d/fromRanges/%d", p, i, j), owner, validRangeV2(ranges[j], nil))
							if failure != nil {
								return
							}
						}
					}
				}
			}
			if _, exists := v["position"]; exists {
				owner := ""
				for _, key := range []string{"identity", "textDocument"} {
					if object, ok := v[key].(map[string]any); ok {
						owner, _ = object["uri"].(string)
						if owner != "" {
							break
						}
					}
				}
				_, valid := positionV2(v["position"])
				coordinate(p+"/position", owner, valid)
			}
			if strings.HasPrefix(p, "/graph/diagnostics/") && strings.Count(p, "/") == 3 {
				add(p, nodes[text("node_id")])
			}
			if _, ok := v["at"]; ok {
				add(p+"/at", labels[text("label")])
			}
			if _, ok := v["seed_at"]; ok {
				add(p+"/seed_at", labels[text("seed_label")])
			}
			kind := text("evidence_kind")
			if kind == "PREPARED_TARGET" || kind == "REACHED_NODE" {
				add(p+"/endpoint_id", nodes[text("endpoint_id")])
			} else if _, exists := v["endpoint_id"]; exists {
				add(p+"/endpoint_id", "")
			}
			if _, ok := v["locator"]; ok {
				if id := text("node_id"); id != "" {
					add(p+"/locator", nodes[id])
				} else if text("kind") == "SOURCE_ARTIFACT" {
					add(p+"/locator", text("locator"))
				}
			}
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if k == "data" || k == "observation" {
					continue
				}
				q := p + "/" + escape(k)
				if s, ok := v[k].(string); ok {
					switch {
					case k == "uri" || k == "resolved_uri" || k == "source_uri":
						if k == "resolved_uri" && s == "" {
							s = labels[text("label")]
						}
						add(q, s)
					case k == "symbol":
						add(q, uri)
					case k == "node_id" || strings.HasSuffix(k, "_node_id"):
						add(q, nodes[s])
					case k == "id" && uri != "" && v["selection_range"] != nil:
						add(q, uri)
					case k == "id" || k == "request_id" || k == "edge_group_id" || k == "relation_id" || k == "execution_bundle_id" || k == "target_id" || k == "context_id":
						add(q, "")
					case (k == "from" || k == "to") && strings.HasSuffix(p, "/connection"):
						add(q, nodes[s])
					}
				}
				if xs, ok := v[k].([]any); ok {
					if k == "node_ids" || strings.HasSuffix(k, "_node_ids") || k == "prepared_target_ids" || k == "reached_node_ids" || k == "frontier_ids" || k == "successful_empty_ids" || k == "start_ids" || (k == "targets" && p == "/graph") || (k == "nodes" && strings.HasSuffix(p, "/path")) {
						for i, id := range xs {
							s, _ := id.(string)
							add(fmt.Sprintf("%s/%d", q, i), nodes[s])
						}
					}
					if k == "call_sites" {
						owner := nodes[text("caller_node_id")]
						if owner == "" {
							owner = callers[text("relation_id")]
						}
						for i := range xs {
							coordinate(fmt.Sprintf("%s/%d", q, i), owner, validRangeV2(xs[i], nil))
						}
					}
				}
				if k == "range" || k == "selection_range" || k == "selectionRange" {
					owner := uri
					if _, explicit := v["uri"]; !explicit {
						if _, nodeReference := v["node_id"]; nodeReference {
							owner = nodes[text("node_id")]
						} else {
							owner = symbolURI
						}
					}
					var enclosing any
					if k == "selection_range" || k == "selectionRange" {
						enclosing = v["range"]
						if nativeRange, portable := portableRanges[q]; portable {
							enclosing = nativeRange
						}
						// A selection requires its containing declaration range.
						if enclosing == nil {
							enclosing = false
						}
					}
					coordinate(q, owner, validRangeV2(v[k], enclosing))
				}
				walk(v[k], q, symbolURI)
			}
		case []any:
			for i, x := range v {
				walk(x, fmt.Sprintf("%s/%d", p, i), symbolURI)
			}
		}
	}
	// These are typed carriers, not guesses based on JSON key suffixes. A
	// position locator is a tuple at its own pointer, even when no request ran.
	locator := func(p string, l acquisition.Locator) {
		if l.Line != nil && l.Character != nil {
			coordinate(p, l.URI, true)
		}
	}
	locator("/acquisition/request/root/locator", r.Request.Root.Locator)
	for i, t := range r.Request.RequiredTargets {
		locator(fmt.Sprintf("/acquisition/request/required_targets/%d/locator", i), t.Locator)
	}
	for i, t := range r.Targets {
		p := fmt.Sprintf("/acquisition/targets/%d", i)
		locator(p+"/requested/locator", t.Requested.Locator)
		for j := range t.Connection.Path.GroupIDs {
			add(fmt.Sprintf("%s/connection/path/group_ids/%d", p, j), "")
		}
		for j, ids := range t.Connection.Path.OccurrenceIDs {
			for k := range ids {
				add(fmt.Sprintf("%s/connection/path/occurrence_ids/%d/%d", p, j, k), "")
			}
		}
	}
	for i, rec := range r.Requests {
		// CaptureComplete describes the response, not retained request parameters.
		if rec.Method == "source/prepareDocument" {
			var l acquisition.Locator
			if json.Unmarshal(rec.Params, &l) == nil {
				locator(fmt.Sprintf("/acquisition/requests/%d/params", i), l)
			}
		}
	}
	for i, seed := range r.Graph.Seeds {
		for j := range seed.ReachedRelationIDs {
			add(fmt.Sprintf("/graph/seeds/%d/reached_relation_ids/%d", i, j), "")
		}
	}
	if r.Graph.Slice != nil {
		for i := range r.Graph.Slice.OutgoingRelationIDs {
			add(fmt.Sprintf("/graph/slice/outgoing_relation_ids/%d", i), "")
		}
	}
	walk(doc["graph"], "/graph", "")
	delete(doc, "graph")
	walk(doc, "/acquisition", "")
	if failure != nil {
		return nil, failure
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pointer < out[j].Pointer })
	for i := 1; i < len(out); i++ {
		if out[i].Pointer == out[i-1].Pointer {
			return nil, errors.New("duplicate V2 census pointer")
		}
	}
	return out, nil
}
