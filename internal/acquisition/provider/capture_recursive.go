package provider

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/strictjson"
)

// CaptureOrigin addresses an actual retained result, never an inferred owner.
// Component is empty for a direct preparation/Location row, or from/to for calls.
type CaptureOrigin struct {
	Attempt   string
	Item      int
	Component string
}
type CaptureTraversal struct {
	Seed       int
	Direction  string
	Depth      int
	Parent     int
	ReuseOf    int
	Origin     *CaptureOrigin
	URI        string
	Position   lsp.Position
	Item       json.RawMessage
	Operations []string
	Reused     []bool
	Reason     string
}
type CaptureAnchor struct {
	Origin   *CaptureOrigin
	URI      string
	Position lsp.Position
	Path     string
	Reason   string
}
type CaptureSupportSource struct {
	Source        CaptureSource
	Origin        *CaptureOrigin
	OpenAttempted bool
	OpenError     string
}

// CaptureSources includes expressly admitted supporting records for qualified
// reading only. Ordinary selected selectors must continue using inv.Sources.
func CaptureSources(inv CaptureInvocation, state CaptureState) []CaptureSource {
	out := append([]CaptureSource(nil), inv.Sources...)
	for _, s := range state.SupportSources {
		out = append(out, s.Source)
	}
	return out
}

type captureAnchorResolver func(*CaptureOrigin, string, lsp.Position) (CaptureSource, string, error)
type captureReached struct {
	uri           string
	position      lsp.Position
	item          json.RawMessage
	origin        *CaptureOrigin
	depth, parent int
	refusal       string
}

func captureItemAnchor(raw json.RawMessage) (string, lsp.Position, error) {
	bad := func() (string, lsp.Position, error) { return "", lsp.Position{}, errors.New("invalid-item-anchor") }
	m, ok := captureObject(raw)
	if !ok || strictjson.RejectDuplicates(raw) != nil || !captureCallItem(m) {
		return bad()
	}
	for _, key := range []string{"children", "location", "from", "to", "fromRanges"} {
		if _, ok := m[key]; ok {
			return bad()
		}
	}
	var uri string
	if json.Unmarshal(m["uri"], &uri) != nil || uri == "" {
		return bad()
	}
	// Decode exact lowercase protocol keys; case-distinct opaque extensions do not
	// override authority through encoding/json's struct field case folding.
	rangeOf := func(raw json.RawMessage) lsp.Range {
		m, _ := captureObject(raw)
		position := func(key string) lsp.Position {
			p, _ := captureObject(m[key])
			var out lsp.Position
			_ = json.Unmarshal(p["line"], &out.Line)
			_ = json.Unmarshal(p["character"], &out.Character)
			return out
		}
		return lsp.Range{Start: position("start"), End: position("end")}
	}
	extent, selection := rangeOf(m["range"]), rangeOf(m["selectionRange"])
	before := func(a, b lsp.Position) bool { return a.Line < b.Line || a.Line == b.Line && a.Character < b.Character }
	if before(extent.End, extent.Start) || before(selection.End, selection.Start) || before(selection.Start, extent.Start) || before(extent.End, selection.End) {
		return bad()
	}
	return uri, selection.Start, nil
}

func captureReachedResults(a CaptureAttempt, depth, parent int) []captureReached {
	if a.Outcome != "nonempty" {
		return nil
	}
	var out []captureReached
	if a.Method == "textDocument/definition" || a.Method == "textDocument/references" {
		decoded, err := acquisition.DecodeOperationPayload(a.Method, a.Result)
		if err != nil {
			return nil
		}
		for _, row := range decoded.Locations.Locations.Items {
			ordinal := row.Ordinal
			if bytes.HasPrefix(bytes.TrimSpace(a.Result), []byte("{")) {
				ordinal = -1
			}
			out = append(out, captureReached{uri: row.URI, position: lsp.Position{Line: row.Range.Start.Line, Character: row.Range.Start.Character}, origin: &CaptureOrigin{Attempt: a.ID, Item: ordinal}, depth: depth, parent: parent})
		}
		return out
	}
	if a.Method != "callHierarchy/incomingCalls" && a.Method != "callHierarchy/outgoingCalls" {
		return nil
	}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(a.Result, &rows) != nil {
		return nil
	}
	key := "to"
	if a.Method == "callHierarchy/incomingCalls" {
		key = "from"
	}
	for i, row := range rows {
		item := row[key]
		uri, pos, err := captureItemAnchor(item)
		refusal := ""
		if err != nil {
			refusal = err.Error()
		}
		opposite := "from"
		if key == "from" {
			opposite = "to"
		}
		if _, exists := row[opposite]; exists {
			refusal = "ambiguous-call-wrapper"
		}
		for _, field := range []string{"name", "kind", "uri", "range", "selectionRange", "location", "children"} {
			if _, exists := row[field]; exists {
				refusal = "ambiguous-call-wrapper"
			}
		}
		if strictjson.RejectDuplicates(a.Result) != nil {
			refusal = "ambiguous-call-wrapper"
		}
		out = append(out, captureReached{uri: uri, position: pos, item: append(json.RawMessage(nil), item...), origin: &CaptureOrigin{Attempt: a.ID, Item: i, Component: key}, depth: depth, parent: parent, refusal: refusal})
	}
	return out
}

// captureRecursiveWalk is the one producer/replay traversal. Every returned row
// is queued before visited suppression, so convergence and cutoff uses survive.
func captureRecursiveWalk(inv CaptureInvocation, state *CaptureState, next func(CaptureAttempt) (CaptureAttempt, error), resolve captureAnchorResolver) error {
	cache := map[string]CaptureAttempt{}
	seq, requests := 0, 0
	issue := func(method, direction string, src CaptureSource, qi int, origin *CaptureOrigin, params any, reason string, use *CaptureTraversal) (CaptureAttempt, error) {
		raw, _ := json.Marshal(params)
		if original, ok := params.(json.RawMessage); ok {
			raw = append([]byte(nil), original...)
		}
		keyRaw, _ := json.Marshal(struct {
			Context                     any
			Repository                  any
			Source                      CaptureSource
			Method, Direction, Encoding string
			Params                      []byte
			Reason                      string
		}{inv.Scope.Context, inv.GitBefore.Repository, src, method, direction, state.Encoding, raw, reason})
		key := string(keyRaw)
		if old, ok := cache[key]; ok {
			if use != nil {
				use.Operations = append(use.Operations, old.ID)
				use.Reused = append(use.Reused, true)
			}
			return old, nil
		}
		if reason == "" && inv.Scope.Limits.MaxRequests != nil && requests >= *inv.Scope.Limits.MaxRequests {
			reason = "request-budget"
		}
		a := CaptureAttempt{ID: fmt.Sprintf("capture-%d", seq), OperationKey: digest(keyRaw), Method: method, Path: src.File.Path, Query: qi, Item: -1, Params: raw, Reason: reason}
		if origin != nil {
			a.Preparation = origin.Attempt
			a.Item = origin.Item
			a.Component = origin.Component
		}
		seq++
		if use != nil {
			use.Operations = append(use.Operations, a.ID)
			use.Reused = append(use.Reused, false)
		}
		got, err := next(a)
		if got.Attempted {
			requests++
		}
		cache[key] = got
		return got, err
	}
	reason := func(src CaptureSource, key string, positional bool) string {
		if src.Object == nil {
			return "source-not-retained"
		}
		support := CaptureSupport(state.Initialization.Result, key)
		if support != "supported" {
			return "capability-" + support
		}
		if positional && state.Encoding != "utf-16" {
			return "encoding-refused"
		}
		return ""
	}
	for _, src := range inv.Sources {
		if _, err := issue("textDocument/documentSymbol", "", src, -1, nil, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: src.File.URI}}, reason(src, "documentSymbolProvider", false), nil); err != nil {
			return err
		}
	}
	if inv.Plan == nil {
		for _, src := range inv.Sources {
			for _, method := range []string{"textDocument/definition", "textDocument/references", "textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
				if _, err := issue(method, "", src, -1, nil, nil, "no-query-plan", nil); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for qi, q := range inv.Plan.Queries {
		var seed CaptureSource
		for _, s := range inv.Sources {
			if s.File.Path == q.Path {
				seed = s
			}
		}
		if seed.File.URI == "" {
			return errors.New("capture: query outside source")
		}
		for _, direction := range []string{"down", "up"} {
			limit := inv.Plan.DownDepth
			posMethod, capability, callMethod := "textDocument/definition", "definitionProvider", "callHierarchy/outgoingCalls"
			posEnabled, callEnabled := q.Definition, q.Outgoing
			if direction == "up" {
				limit = inv.Plan.UpDepth
				posMethod, capability, callMethod = "textDocument/references", "referencesProvider", "callHierarchy/incomingCalls"
				posEnabled, callEnabled = q.References, q.Incoming
			}
			queue := []captureReached{{uri: seed.File.URI, position: q.Position, parent: -1}}
			visited := map[string]int{}
			for head := 0; head < len(queue); head++ {
				node := queue[head]
				index := len(state.Traversals)
				state.Traversals = append(state.Traversals, CaptureTraversal{Seed: qi, Direction: direction, Depth: node.depth, Parent: node.parent, ReuseOf: -1, Origin: node.origin, URI: node.uri, Position: node.position, Item: node.item})
				// Keep a local value: append during resolution must not invalidate a pointer.
				use := state.Traversals[index]
				save := func() { state.Traversals[index] = use }
				if node.refusal != "" {
					use.Reason = node.refusal
					save()
					continue
				}
				src, why, err := resolve(node.origin, node.uri, node.position)
				if err != nil {
					use.Reason = "interrupted"
					save()
					return err
				}
				if why != "" {
					use.Reason = why
					save()
					continue
				}
				if node.depth >= limit {
					use.Reason = "depth-frontier"
					save()
					continue
				}
				identity, _ := json.Marshal(struct {
					Source   CaptureSource
					Position lsp.Position
					Item     []byte
				}{src, node.position, []byte(node.item)})
				if first, ok := visited[string(identity)]; ok {
					use.Reason, use.ReuseOf = "visited", first
					use.Operations = append([]string(nil), state.Traversals[first].Operations...)
					for range use.Operations {
						use.Reused = append(use.Reused, true)
					}
					save()
					continue
				}
				visited[string(identity)] = index
				pos := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: src.File.URI}, Position: node.position}
				var params any = pos
				if direction == "up" {
					include := false
					if q.IncludeDeclaration != nil {
						include = *q.IncludeDeclaration
					}
					params = map[string]any{"textDocument": pos.TextDocument, "position": pos.Position, "context": map[string]bool{"includeDeclaration": include}}
				}
				why = reason(src, capability, true)
				if !posEnabled {
					why = "not-requested"
				}
				a, err := issue(posMethod, direction, src, qi, nil, params, why, &use)
				if err != nil {
					use.Reason = "interrupted"
					save()
					return err
				}
				queue = append(queue, captureReachedResults(a, node.depth+1, index)...)
				if !callEnabled && !(node.depth == 0 && q.Prepare && !q.Incoming && !q.Outgoing) {
					use.Reason = "expanded"
					save()
					continue
				}
				var items []json.RawMessage
				var origins []*CaptureOrigin
				if len(node.item) > 0 {
					items = []json.RawMessage{node.item}
					origins = []*CaptureOrigin{node.origin}
				} else {
					why = reason(src, "callHierarchyProvider", true)
					prep, err := issue("textDocument/prepareCallHierarchy", "", src, qi, nil, pos, why, &use)
					if err != nil {
						use.Reason = "interrupted"
						save()
						return err
					}
					if prep.Outcome == "nonempty" {
						_ = json.Unmarshal(prep.Result, &items)
					}
					for i := range items {
						origins = append(origins, &CaptureOrigin{Attempt: prep.ID, Item: i})
					}
					if len(items) == 0 {
						why = "preparation-" + prep.Outcome
						if prep.Reason != "" {
							why = "preparation-" + prep.Reason
						}
						if !callEnabled {
							why = "not-requested"
						}
						if _, err := issue(callMethod, direction, src, qi, &CaptureOrigin{Attempt: prep.ID, Item: -1}, nil, why, &use); err != nil {
							use.Reason = "interrupted"
							save()
							return err
						}
					}
				}
				for i, item := range items {
					uri, pos, decodeErr := captureItemAnchor(item)
					target := src
					why = ""
					if decodeErr != nil {
						why = decodeErr.Error()
					} else {
						target, why, err = resolve(origins[i], uri, pos)
						if err != nil {
							use.Reason = "interrupted"
							save()
							return err
						}
					}
					if !callEnabled {
						why = "not-requested"
					} else if why == "" {
						why = reason(target, "callHierarchyProvider", true)
					}
					raw := json.RawMessage(append(append([]byte(`{"item":`), item...), '}'))
					a, err := issue(callMethod, direction, target, qi, origins[i], raw, why, &use)
					if err != nil {
						use.Reason = "interrupted"
						save()
						return err
					}
					queue = append(queue, captureReachedResults(a, node.depth+1, index)...)
				}
				use.Reason = "expanded"
				save()
			}
		}
	}
	return nil
}

func captureSameJSON(a, b any) bool {
	aa, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return bytes.Equal(aa, bb)
}
