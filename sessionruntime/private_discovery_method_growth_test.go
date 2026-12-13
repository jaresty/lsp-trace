package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/lsp"
	"testing"
)

func TestGenericOwnedMethodPair129(t *testing.T) {
	c, _ := suppliedDigestConstruction(t, 1)
	f := c.Members[0]
	p := newOwnedDiscoveryPipe(f.URI, "grouping")
	c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
	c.CaptureOwnedMethods = true
	// Exercise the pair owner independently of unrelated session traffic ceilings.
	pos := lsp.Position{Line: 1, Character: 5}
	o, e := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
		if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
			return e
		}
		owner := s.client.w.ownedMethods
		owner.pairs = make([]OwnedMethodPair, 128)
		owner.queries = make([]PrivateDiscoveryGroupingQuery, 128)
		_, err := s.References(ctx, f.URI, pos)
		return err
	})
	if e != nil || !o.CleanupJoined || o.OwnedMethods.GroupingQueryCount() != 129 {
		t.Fatalf("release: %v count %d", e, o.OwnedMethods.GroupingQueryCount())
	}
	want, _ := json.Marshal([]lsp.Location{{URI: f.URI, Range: &lsp.Range{Start: pos, End: lsp.Position{Line: 1, Character: 6}}}})
	q, ok := o.OwnedMethods.GroupingQuery(128)
	if !ok || q.URI != f.URI || q.Method != "textDocument/references" || q.Character != 5 {
		t.Fatal(q)
	}
	const i = 128
	{
		e := o.OwnedMethods.ConsumeRetainedMethodV1(context.Background(), i, func(raw []byte, p OwnedMethodPair) error {
			var artifact struct{ Supply DocumentSupply }
			if err := json.Unmarshal(raw, &artifact); err != nil {
				return err
			}
			if p.Source == nil || p.Source.URI != f.URI || p.Source.Version != artifact.Supply.DocumentVersion || p.Source.SHA256 != fmt.Sprintf("sha256:%x", sha256.Sum256(artifact.Supply.Content)) || !bytes.Equal(p.Result, want) || p.Key.ID == 0 || p.Write.Key != p.Key || p.Read.Key != p.Key {
				t.Fatalf("pair %d lost evidence", i+1)
			}

			return nil
		})
		if e != nil {
			t.Fatalf("pair %d: %v", i+1, e)
		}
	}
}
