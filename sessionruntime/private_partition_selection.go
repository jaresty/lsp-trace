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

func (o PrivateDiscoveryOwnedMethods) PartitionSelection(uri string) (PrivatePartitionSelection, bool) {
	if o.Available() {
		v, ok := o.state.selections[uri]
		return v, ok
	}
	return PrivatePartitionSelection{}, false
}

// Called under the original accounting window lock, before releasing custody.
func (w *privateDiscoveryWindow) partitionSelections(s *privateDiscoveryOwnedMethods) bool {
	// Qualify only a single supplied document. Larger ranges keep their
	// existing display and accounting behavior; this is not a symbol inventory.
	if len(s.sources) != 1 || s.metadata.PositionEncoding != "utf-16" {
		return true
	}
	for _, p := range s.pairs {
		if p.Method != "textDocument/documentSymbol" || p.Source == nil || p.Key.ID == 0 || p.SessionID != s.sessionID || p.Generation != s.generation || p.Key.Generation != s.generation || p.Read.Key != p.Key || p.Write.Key != p.Key || p.Read.SessionID != s.sessionID || p.Write.SessionID != s.sessionID || p.Read.Generation != s.generation || p.Write.Generation != s.generation || p.Write.Method != p.Method || len(p.Params) > 4096 || len(p.Result) > 4096 {
			continue
		}
		src := s.sources[p.Source.URI]
		if src == nil || src.URI != p.Source.URI || src.DocumentVersion != p.Source.Version || src.SessionID != s.sessionID || src.Generation != s.generation {
			continue
		}
		n := uint64(len(p.Params) + len(p.Result) + 256)
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, 16 * n}, privateDiscoveryCharge{&w.remaining.Work, 32*n + 16*uint64(len(src.Content))}) {
			return false
		}
		uri, ok := ownedQueryURI(RoundTripRequest{Method: p.Method, Params: p.Params})
		if !ok || uri != src.URI {
			continue
		}
		var items []observationItem
		if json.Unmarshal(p.Result, &items) != nil || len(items) != 1 || len(items[0].Name) > 128 || !token.IsIdentifier(items[0].Name) {
			continue
		}
		span, ok := items[0].Selection.span()
		if !ok {
			continue
		}
		a, b, e := sp.Offsets(src.Content, "utf-16", sp.Range{Start: sp.Position(span.Start), End: sp.Position(span.End)})
		if e != nil || string(src.Content[a:b]) != items[0].Name || fmt.Sprintf("sha256:%x", sha256.Sum256(src.Content)) != p.Source.SHA256 {
			continue
		}
		if s.selections == nil {
			s.selections = make(map[string]PrivatePartitionSelection)
		}
		s.selections[src.URI] = PrivatePartitionSelection{src.URI, items[0].Name, span, p.Key.ID}
	}
	return true
}
