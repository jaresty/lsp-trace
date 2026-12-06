package sessionruntime

import (
	"crypto/sha256"
	json "encoding/json/v2"
	"fmt"
	"go/token"
	"lsp-trace/internal/lsp"
	sp "lsp-trace/internal/sourceposition"
)

// PrivatePartitionSelection is display metadata from one successful, bound
// documentSymbol exchange. It is neither a source capability nor a graph node.
type PrivatePartitionSelection struct {
	URI, Name string
	Span      lsp.Range
	RequestID uint64
}

// PartitionSelection preserves the original singleton accessor; ambiguous replies
// must be traversed using PartitionSelectionAt instead.
func (o PrivateDiscoveryOwnedMethods) PartitionSelection(uri string) (PrivatePartitionSelection, bool) {
	if o.Available() && len(o.state.sources) == 1 && !o.state.selectionPartial && len(o.state.selections[uri]) == 1 {
		return o.state.selections[uri][0], true
	}
	return PrivatePartitionSelection{}, false
}

func (o PrivateDiscoveryOwnedMethods) PartitionSelectionAt(uri string, index int) (PrivatePartitionSelection, bool) {
	if o.Available() {
		rows := o.state.selections[uri]
		if index >= 0 && index < len(rows) {
			return rows[index], true
		}
	}
	return PrivatePartitionSelection{}, false
}

func (o PrivateDiscoveryOwnedMethods) PartitionSelectionsPartial() bool {
	return o.Available() && o.state.selectionPartial
}

// Called under the original accounting window lock, before releasing custody.
func (w *privateDiscoveryWindow) partitionSelections(s *privateDiscoveryOwnedMethods) bool {
	// Bounded display of top-level replies only, never a semantic census.
	if s.metadata.PositionEncoding != "utf-16" {
		s.selectionPartial = true
		return true
	}
	for _, p := range s.pairs {
		if p.Method != "textDocument/documentSymbol" {
			continue
		}
		if p.Source == nil || p.Key.ID == 0 || p.SessionID != s.sessionID || p.Generation != s.generation || p.Key.Generation != s.generation || p.Read.Key != p.Key || p.Write.Key != p.Key || p.Read.SessionID != s.sessionID || p.Write.SessionID != s.sessionID || p.Read.Generation != s.generation || p.Write.Generation != s.generation || p.Write.Method != p.Method {
			s.selectionPartial = true
			continue
		}
		if len(p.Params) > 4096 || len(p.Result) > 4096 {
			s.selectionPartial = true
			continue
		}
		src := s.sources[p.Source.URI]
		if src == nil || src.URI != p.Source.URI || src.DocumentVersion != p.Source.Version || src.SessionID != s.sessionID || src.Generation != s.generation {
			s.selectionPartial = true
			continue
		}
		n := uint64(len(p.Params) + len(p.Result) + 256)
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, 16 * n}, privateDiscoveryCharge{&w.remaining.Work, 32*n + 16*uint64(len(src.Content))}) {
			return false
		}
		uri, ok := ownedQueryURI(RoundTripRequest{Method: p.Method, Params: p.Params})
		if !ok || uri != src.URI {
			s.selectionPartial = true
			continue
		}
		var items []observationItem
		if json.Unmarshal(p.Result, &items) != nil || items == nil || fmt.Sprintf("sha256:%x", sha256.Sum256(src.Content)) != p.Source.SHA256 {
			s.selectionPartial = true
			continue
		}
		if len(items) > 16 {
			s.selectionPartial = true
			items = items[:16]
		}
		for _, item := range items {
			if len(item.Name) > 128 || !token.IsIdentifier(item.Name) {
				s.selectionPartial = true
				continue
			}
			span, ok := item.Selection.span()
			if !ok {
				s.selectionPartial = true
				continue
			}
			if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, 16*uint64(len(src.Content)) + 256}, privateDiscoveryCharge{&w.remaining.RetainedBytes, 256}) {
				return false
			}
			a, b, e := sp.Offsets(src.Content, "utf-16", sp.Range{Start: sp.Position(span.Start), End: sp.Position(span.End)})
			if e != nil || string(src.Content[a:b]) != item.Name {
				s.selectionPartial = true
				continue
			}
			if s.selections == nil {
				s.selections = make(map[string][]PrivatePartitionSelection)
			}
			s.selections[src.URI] = append(s.selections[src.URI], PrivatePartitionSelection{src.URI, item.Name, span, p.Key.ID})
		}
	}
	return true
}
