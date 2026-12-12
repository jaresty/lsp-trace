package sessionruntime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
)

// Exercise selection over the wire before offering the exact confirmed roots to
// one mixed owner. A late limit must not leave a transferable partial result.
func TestFolderGroupedOwnedDelivery(t *testing.T) {
	for _, count := range []int{17, 100} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			testFolderGroupedOwnedDelivery(t, count, nil)
		})
	}
}

func testFolderGroupedOwnedDelivery(t *testing.T, count int, store *censusDocumentWriter) {
	c, _ := suppliedDigestConstruction(t, 1)
	f := c.Members[0]
	var source strings.Builder
	for i := 0; i < count; i++ {
		fmt.Fprintf(&source, "func F%03d() {}\n", i)
	}
	if store != nil {
		source.WriteString("//" + strings.Repeat("x", 70000) + "\n")
	}
	if err := os.WriteFile(filepath.Join(c.Start.Profile.Workspace().String(), f.Path), []byte(source.String()), 0600); err != nil {
		t.Fatal(err)
	}
	itemAt := func(pos lsp.Position) lsp.CallHierarchyItem {
		end := pos
		end.Character += 4
		r := lsp.Range{Start: pos, End: end}
		span := r
		if store != nil {
			span.Start = lsp.Position{}
			span.End = lsp.Position{Line: 2}
		}
		return lsp.CallHierarchyItem{Name: fmt.Sprintf("F%03d", pos.Line), Kind: 12, URI: f.URI, Range: span, SelectionRange: r}
	}
	peer := newPositionReplyPeer(f.URI, nil, nil, itemAt)
	defer func() { peer.Close(); <-peer.done }()
	starts := 0
	c.NewStarter = func() (Starter, error) { starts++; return oneChildStarter{peer}, nil }
	c.FrozenCensusTraffic = true
	c.CaptureOwnedMethods = true
	c.FolderDepths = FolderMixedDepths{Enabled: true}
	confirmed := 0
	var delivery error
	out, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
		if e := s.Supply(ctx, f.URI, "go"); e != nil {
			return e
		}
		q := acquisition.Request{Context: s.FolderAcquisitionContext(), Mode: acquisition.Slice, Limits: acquisition.Limits{MaxRequests: 1000, MaxNodes: 100, MaxEvidenceBytes: 1 << 20, MaxPathWork: 100000, Timeout: 5 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
		for i := 0; i < count; i++ {
			pos := lsp.Position{Line: uint32(i), Character: 5}
			rows, e := s.FolderDiscoveryPrepare(ctx, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}, Position: pos})
			if e != nil || len(rows) != 1 || rows[0].Name != itemAt(pos).Name || rows[0].SelectionRange.Start != pos {
				return fmt.Errorf("confirm %d: %v", i, e)
			}
			confirmed++
			x := acquisition.Target{ID: rows[0].Name, Locator: acquisition.Locator{URI: f.URI, LanguageID: "go", Line: &pos.Line, Character: &pos.Character}}
			if i == 0 {
				x.ID = "root"
				q.Root = x
			} else {
				q.RequiredTargets = append(q.RequiredTargets, x)
			}
		}
		q, e := q.WithFolderGroupsPrivate(16)
		if e != nil {
			return e
		}
		decl, e := acquisition.NewFrozenQueryDeclarationPrivateV2([]string{f.URI})
		if e != nil {
			return e
		}
		q, e = q.WithFrozenQueryDeclarationPrivateV2(decl)
		if e != nil {
			return e
		}
		delivery = s.runFolderMixed(ctx, q, func(context.Context, acquisition.AcquisitionContext, acquisition.Supply, string, lsp.Position, int, int) (acquisition.DefinitionObservation, error) {
			panic("unexpected depth-zero exchange")
		}, store)
		return delivery
	})
	if starts != 1 || confirmed != count {
		t.Fatalf("starts=%d confirmed=%d err=%v", starts, confirmed, err)
	}
	r, ok := out.OwnedMethods.TakeFolderMixed()
	if err != nil || !ok || !out.CleanupJoined || len(r.Targets) != count {
		t.Fatalf("group transfer: err=%v delivery=%v joined=%t targets=%d", err, delivery, out.CleanupJoined, len(r.Targets))
	}
	if r.Usage.PrepareProbes != count {
		t.Fatalf("prepare probes=%d want %d", r.Usage.PrepareProbes, count)
	}
	for i, target := range r.Targets {
		if target.Admission != acquisition.Admitted || target.Resolution.Prepared == nil || target.Resolution.Prepared.Name != fmt.Sprintf("F%03d", i) {
			t.Fatalf("target %d: %+v", i, target)
		}
	}
	if _, ok := out.OwnedMethods.TakeFolderMixed(); ok {
		t.Fatal("second transfer")
	}
	if store != nil {
		if e := os.Remove(filepath.Join(c.Start.Profile.Workspace().String(), f.Path)); e != nil {
			t.Fatal(e)
		}
		if len(store.bindings) != count {
			t.Fatalf("bindings=%d want %d", len(store.bindings), count)
		}
		for i, target := range r.Targets {
			work := uint64(16 << 20)
			doc, e := replayCensusRecord(context.Background(), store.root, store.bindings[i], r.Request.Context, target.Requested.Locator, &work)
			if e != nil || string(doc.Content) != source.String() {
				t.Fatal("coordinator replay", e)
			}
		}
	}
}
