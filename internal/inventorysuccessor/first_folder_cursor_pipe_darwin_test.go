//go:build lsp_trace_controlled_describe_fixture

package inventorysuccessor

import (
	"context"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCursorTwoObservedPipePartitions(t *testing.T) {
	ctx := context.Background()
	ws, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(ws, 0700); e != nil {
		t.Fatal(e)
	}
	fixture, e := sessionruntime.NewControlledInventoryPipeFixture(ws)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := fixture.Close(ctx); e != nil {
			t.Error(e)
		}
	}()
	dir := t.TempDir()
	if e = os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	var files []censusacquisition.SourceFile
	for i := 1; i <= 17; i++ {
		p := fmt.Sprintf("query-%02d.go", i)
		files = append(files, censusacquisition.SourceFile{Path: p, URI: "file://" + ws + "/" + p, LanguageID: "go"})
	}
	plan, e := firstFolderPartitions(ws, files, censusacquisition.Filters{})
	if e != nil {
		t.Fatal(e)
	}
	cap := NewInventoryNativeProfileV1().Allocation
	for i := range cap {
		cap[i] *= 2
	}
	c, s, e := newFolderCursorV2(r, hashLabelV2("cursor pipe")[7:], hashLabelV2("denominator"), plan, 2, cap)
	if e != nil {
		t.Fatal(e)
	}
	var proofs []DiscoveryCompletion
	observed := 0
	for i := 0; i < 2; i++ {
		construct, e := fixture.Construction(i, time.Now().Add(10*time.Second))
		if e != nil {
			t.Fatal(e)
		}
		for j := range construct.Members {
			construct.Members[j].Path = filepath.Base(construct.Members[j].Path)
		}
		construct.CaptureCallDirections = sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing
		q, e := c.reserve(ctx, s)
		if e != nil {
			t.Fatal(e)
		}
		var op PrivateDiscoveryOperationV2
		s, op, e = q.consumeDiscovery(ctx, construct, func(ctx context.Context, d *sessionruntime.PrivateDiscoverySession) error {
			for _, m := range construct.Members {
				if e := d.Supply(ctx, m.URI, m.LanguageID); e != nil {
					return e
				}
				symbols, e := d.DocumentSymbols(ctx, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: m.URI}})
				if e != nil {
					return e
				}
				want := fmt.Sprintf("Query%02d", observed+1)
				if len(symbols) != 1 || symbols[0].Name != want {
					return fmt.Errorf("expected symbol %s in %s", want, m.URI)
				}
				observed++
			}
			return nil
		})
		if e != nil {
			t.Fatalf("range %d: %v", i, e)
		}
		proofs = append(proofs, op.CompletionEvidence())
	}
	if observed != 17 || s.Phase != "DONE" || len(proofs) != 2 || proofs[0].record == nil || proofs[1].record == nil || proofs[0].record.identity == proofs[1].record.identity {
		t.Fatal("missing distinct observed completions", observed, s)
	}
}
