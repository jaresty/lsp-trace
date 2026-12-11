package sessionruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/lsp"
	"slices"
	"testing"
)

func TestFolderCandidateRuntimeSubdivision(t *testing.T) {
	for _, short := range []bool{false, true} {
		c, _ := suppliedDigestConstruction(t, 1)
		starts := 0
		var peers []*slicePeer
		c.NewStarter = func() (Starter, error) {
			starts++
			var reply json.RawMessage
			if starts == 2 {
				reply = json.RawMessage(`[]`)
			}
			p := newSelectorReplyPeer(c.Members[0].URI, nil, reply)
			peers = append(peers, p)
			t.Cleanup(func() { p.Close(); <-p.done })
			return oneChildStarter{p}, nil
		}
		start, end := 0, 16
		var window *privateDiscoveryWindow
		consume := func(ctx context.Context, s *PrivateDiscoverySession) error {
			window = s.client.w
			if err := s.Supply(ctx, c.Members[0].URI, "go"); err != nil {
				return err
			}
			var rows []FolderCandidate
			f := c.Members[0]
			for i := start; i < end; i++ {
				pos := lsp.Position{Character: uint32(i)}
				items, e := s.PrepareCallHierarchy(ctx, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}, Position: pos})
				if e != nil {
					return e
				}
				if start == 0 && len(items) != 1 || start != 0 && len(items) != 0 {
					return fmt.Errorf("unexpected prepare at %d: %d items", i, len(items))
				}
				rows = append(rows, FolderCandidate{Ordinal: i, FileOrdinal: 0, Path: f.Path, URI: f.URI, Name: "M"})
			}
			return s.StageFolderCandidates(rows, false)
		}
		first, err := RunPrivateDiscovery(context.Background(), c, consume)
		if err != nil {
			t.Fatal(err)
		}
		type owner interface {
			TakeCandidateRuntimeResidual() (PrivateDiscoveryLimits, bool)
		}
		a, ok := any(first).(owner)
		if !ok {
			t.Fatal("successful candidate window has no residual owner")
		}
		r, ok := a.TakeCandidateRuntimeResidual()
		if !ok || r.Work >= c.Limits.Work || r.SourceBytes >= c.Limits.SourceBytes || r.RetainedBytes >= c.Limits.RetainedBytes || r.Messages >= c.Limits.Messages {
			t.Fatalf("not a spent balance: %+v", r)
		}
		window.mu.Lock()
		actual := window.remaining
		window.mu.Unlock()
		if r != actual {
			t.Fatalf("released %+v; post-cleanup meter %+v", r, actual)
		}
		t.Logf("post-cleanup meter: %+v", actual)
		if _, ok := any(first).(owner).TakeCandidateRuntimeResidual(); ok {
			t.Fatal("copied owner released twice")
		}
		start, end = 16, 19
		c.Limits = r
		if short {
			c.Limits.Work = (4 << 20) - 1
		}
		second, err := RunPrivateDiscovery(context.Background(), c, consume)
		if short {
			if err == nil || starts != 1 {
				t.Fatalf("unfunded restart: %v starts %d", err, starts)
			}
			if _, ok := any(second).(owner).TakeCandidateRuntimeResidual(); ok {
				t.Fatal("failed window released balance")
			}
			continue
		}
		if err != nil || starts != 2 {
			t.Fatalf("funded restart: %v starts %d", err, starts)
		}
		var positions []int
		for _, p := range peers {
			p.mu.Lock()
			for _, event := range p.originals {
				if event.q.Method == "textDocument/prepareCallHierarchy" {
					var params lsp.PrepareCallHierarchyParams
					if err := json.Unmarshal(event.q.Params, &params); err != nil {
						p.mu.Unlock()
						t.Fatal(err)
					}
					positions = append(positions, int(params.Position.Character))
				}
			}
			p.mu.Unlock()
		}
		if !slices.Equal(positions, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18}) {
			t.Fatal("actual prepare positions", positions)
		}
		t.Log("scripted prepare positions", positions)
		last, ok := any(second).(owner).TakeCandidateRuntimeResidual()
		if !ok || last.Work >= r.Work || last.Messages >= r.Messages {
			t.Fatal("second window did not pay from residual", last, r)
		}
	}
}
