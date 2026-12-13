package sourcecontinuation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"lsp-trace/internal/acquisition"
	qt "lsp-trace/internal/adr0011querytarget"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/programc"
	rg "lsp-trace/internal/referencegrouping"
	"lsp-trace/internal/sourceposition"
	tp "lsp-trace/internal/targetpacket"
	"lsp-trace/sessionruntime"
)

// This allowlist deliberately excludes the shared partition and other targets' expansions.
type mixedPacket struct {
	Target, Root, SessionID            string
	Generation                         uint64
	Outgoing, Incoming                 []acquisition.Expansion
	DownDepth, UpDepth                 int
	Partition                          programc.PartitionMathPrivate
	Members                            []mixedMember
	Contributions                      []rg.PairContribution
	Predecessors                       []programc.FolderOccurrencePredecessor // same ordinal as Contributions
	OutgoingFrontier, IncomingFrontier []string
	OutgoingStatus, IncomingStatus     acquisition.ExpansionStatus
}
type mixedMember struct {
	ID, URI, RangeOrigin, Body, Gap, Digest, Encoding string
	Range, Selection                                  graph.Range
	Version                                           int
	SourceDocumentSymbolWireID                        int64
}
type mixedDocument struct {
	supply sessionruntime.DocumentSupply
	pair   sessionruntime.OwnedMethodPair
}

// decodeMixedDocument projects an already authenticated retained original. The
// caller supplies the expected selection; decoding is not proof of custody.
func decodeMixedDocument(raw []byte, lease sessionruntime.SessionLeaseRequest, uri string) (mixedDocument, error) {
	var orig struct {
		Schema, Workspace string
		Supply            sessionruntime.DocumentSupply
		Pair              sessionruntime.OwnedMethodPair
	}
	if len(raw) == 0 || uint64(len(raw)) > sessionruntime.PrivateGroupingQueryMaxBytes || json.Unmarshal(raw, &orig) != nil || orig.Schema != "lsp-trace.retained-method-original.v1" || orig.Workspace != lease.Workspace {
		return mixedDocument{}, ErrSelectedConsumerV3
	}
	s, p := orig.Supply, orig.Pair
	if p.Method != "textDocument/documentSymbol" || p.Source == nil || p.Key.ID == 0 || p.Key.Generation != lease.Generation || uri == "" || s.URI != uri || s.SessionID != lease.SessionID || p.SessionID != s.SessionID || s.Generation != lease.Generation || p.Generation != s.Generation || p.Source.URI != s.URI || p.Source.Version != s.DocumentVersion || p.Source.SHA256 != fmt.Sprintf("sha256:%x", sha256.Sum256(s.Content)) {
		return mixedDocument{}, ErrSelectedConsumerV3
	}
	return mixedDocument{s, p}, nil
}

// A retained original is transferred once; the batch may reuse the same observed
// document for several root-local excerpts without minting another original.
func (x *MixedFolderBatch) document(ctx context.Context, index int) (mixedDocument, error) {
	if d, ok := x.documents[index]; ok {
		return d, nil
	}
	var d mixedDocument
	q, ok := x.owner.GroupingQuery(index)
	if !ok || q.Method != "textDocument/documentSymbol" {
		return d, ErrSelectedConsumerV3
	}
	lease := x.owner.GroupingSession()
	err := x.owner.ConsumeRetainedMethodV1(ctx, index, func(raw []byte, _ sessionruntime.OwnedMethodPair) error {
		var e error
		d, e = decodeMixedDocument(raw, lease, q.URI)
		return e
	})
	if err == nil {
		x.documents[index] = d
	}
	return d, err
}
func (x *MixedFolderBatch) member(ctx context.Context, id, root string, u tp.PrivateSourceUnit, wire int64) (mixedMember, error) {
	m := mixedMember{ID: id, Encoding: u.PositionEncoding}
	for _, n := range x.w.Source.Graph.Nodes {
		if n.ID != id {
			continue
		}
		m.URI, m.Range, m.Selection = n.URI, n.Range, n.SelectionRange
		m.RangeOrigin = "observed graph node range"
		if id == root {
			m.Body = u.Body
			m.Digest = u.SourceDigest
			m.RangeOrigin = "textDocument/documentSymbol"
			m.SourceDocumentSymbolWireID = wire
			m.Range = graph.Range{Start: graph.Position(u.DisplayRange.Start), End: graph.Position(u.DisplayRange.End)}
		}
		for i := 0; i < x.queryCount(); i++ {
			q, ok := x.query(i)
			if !ok || q.URI != n.URI || q.Method != "textDocument/documentSymbol" {
				continue
			}
			d, e := x.document(ctx, i)
			if e != nil {
				return m, e
			}
			if d.supply.URI != n.URI {
				return m, ErrSelectedConsumerV3
			}
			m.SourceDocumentSymbolWireID = int64(d.pair.Key.ID)
			m.Version = d.supply.DocumentVersion
			m.Digest = d.pair.Source.SHA256
			if id != root {
				query := qt.Query{OccurrenceID: id, URI: n.URI, Encoding: u.PositionEncoding, DocumentVersion: fmt.Sprint(m.Version), SourceDigest: m.Digest, SessionID: d.supply.SessionID, Generation: d.supply.Generation, Line: n.SelectionRange.Start.Line, Character: n.SelectionRange.Start.Character}
				if sym, e := qt.SelectDocumentSymbolCandidateV1(query, d.pair.Result); e == nil && graph.Position(sym.SelectionRange.Start) == n.SelectionRange.Start && graph.Position(sym.SelectionRange.End) == n.SelectionRange.End && sym.SymbolName == n.Name && sym.SymbolKind == n.Kind && (sym.DisplayRange != sym.SelectionRange || n.Range == n.SelectionRange) {
					m.Range = graph.Range{Start: graph.Position(sym.DisplayRange.Start), End: graph.Position(sym.DisplayRange.End)}
					m.RangeOrigin = "textDocument/documentSymbol"
				}
				m.bindExcerpt(d.supply.Content)
			}
			return m, nil
		}
		// A reached URI need not be a selected document. Accept a same-session
		// acquisition supply only when all matching observations agree.
		var bound *sessionruntime.DocumentSupply
		for _, s := range x.w.Source.Supplies {
			if s.URI != n.URI {
				continue
			}
			var d sessionruntime.DocumentSupply
			if json.Unmarshal(s.Observation, &d) != nil || d.URI != n.URI || d.SessionID != u.SessionID || d.Generation != u.Generation {
				continue
			}
			if bound != nil && (bound.DocumentVersion != d.DocumentVersion || !bytes.Equal(bound.Content, d.Content)) {
				m.Gap = "conflicting observed document supplies"
				return m, nil
			}
			bound = &d
		}
		if bound != nil {
			m.Version = bound.DocumentVersion
			m.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(bound.Content))
			m.bindExcerpt(bound.Content)
			return m, nil
		}
		m.Gap = "no matching observed document supply"
		return m, nil
	}
	return m, ErrSelectedConsumerV3
}

func (m *mixedMember) bindExcerpt(content []byte) {
	a, b, e := sourceposition.Offsets(content, m.Encoding, sourceposition.Range{Start: sourceposition.Position(m.Range.Start), End: sourceposition.Position(m.Range.End)})
	if e != nil || b <= a {
		m.Gap = "observed range does not address supplied bytes"
		return
	}
	m.Body = string(content[a:b])
}
