package sessionruntime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"strings"
	"testing"
)

func TestPartitionSelectionWindow(t *testing.T) {
	const uri = "file:///controlled.go"
	for _, tc := range []struct {
		name     string
		n, bytes int
		short    bool
		rows     int
		partial  bool
	}{
		{"empty", 0, 0, false, 0, false}, {"at_item_limit", 16, 0, false, 16, false}, {"one_over_item_limit", 17, 0, false, 16, true}, {"at_wire_limit", 1, 4096, false, 1, false}, {"over_wire_limit", 1, 4097, false, 0, true}, {"one_work_short", 2, 0, true, 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			src := &DocumentSupply{URI: uri, SessionID: "s", Generation: 1, DocumentVersion: 1}
			items := []lsp.DocumentSymbol{}
			for i := 0; i < tc.n; i++ {
				name := fmt.Sprintf("Item%d", i)
				src.Content = append(src.Content, []byte(name+"\n")...)
				span := lsp.Range{Start: lsp.Position{Line: uint32(i)}, End: lsp.Position{Line: uint32(i), Character: uint32(len(name))}}
				items = append(items, lsp.DocumentSymbol{Name: name, Kind: 12, Range: span, SelectionRange: span})
			}
			raw, e := json.Marshal(items)
			if e != nil {
				t.Fatal(e)
			}
			if tc.bytes > 0 {
				raw = append(raw, strings.Repeat(" ", tc.bytes-len(raw))...)
			}
			key := lspwire.RequestKey{Generation: 1, ID: 3}
			p := OwnedMethodPair{Key: key, Method: "textDocument/documentSymbol", SessionID: "s", Generation: 1, Params: []byte(`{"textDocument":{"uri":"file:///controlled.go"}}`), Result: raw, Source: &OwnedDocumentBinding{URI: uri, Version: 1, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(src.Content))}}
			p.Read.Key = key
			p.Write.Key = key
			p.Read.SessionID = "s"
			p.Write.SessionID = "s"
			p.Read.Generation = 1
			p.Write.Generation = 1
			p.Write.Method = p.Method
			s := &privateDiscoveryOwnedMethods{sessionID: "s", generation: 1, sources: map[string]*DocumentSupply{uri: src}, pairs: []OwnedMethodPair{p}}
			s.metadata.PositionEncoding = "utf-16"
			n := uint64(len(raw) + len(p.Params) + 256)
			per := 16*uint64(len(src.Content)) + 256
			rows := min(tc.n, 16)
			work := 32*n + 16*uint64(len(src.Content)) + uint64(rows)*per
			retained := 16*n + uint64(rows)*256
			if tc.short {
				work--
			}
			w := &privateDiscoveryWindow{ctx: context.Background(), remaining: PrivateDiscoveryLimits{Work: work, RetainedBytes: retained}}
			ok := w.partitionSelections(s)
			if ok == tc.short || len(s.selections[uri]) != tc.rows || s.selectionPartial != tc.partial {
				t.Fatal(ok, len(s.selections[uri]), s.selectionPartial)
			}
			for i, row := range s.selections[uri] {
				if row.Name != items[i].Name || row.Span != items[i].SelectionRange || row.RequestID != 3 {
					t.Fatal(row)
				}
			}
			switch {
			case tc.short:
				if !w.failed || w.refusal.Stage != PrivateDiscoveryAccounting || !w.refusal.AmountsAvailable || w.refusal.Requested != per || w.refusal.Remaining != per-1 || w.remaining.RetainedBytes != 256 {
					t.Fatal("cumulative refusal", w.refusal, w.remaining)
				}
			case tc.bytes > 4096:
				if w.remaining.Work != work || w.remaining.RetainedBytes != retained {
					t.Fatal("oversize reply was processed")
				}
			default:
				if w.remaining.Work != 0 || w.remaining.RetainedBytes != 0 {
					t.Fatal("unreconciled spend", w.remaining)
				}
			}
		})
	}
}
