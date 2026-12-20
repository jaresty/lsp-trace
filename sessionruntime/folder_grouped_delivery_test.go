package sessionruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	testFolderGroupedLocation(t, count, store, nil, false)
}

func testFolderGroupedLocation(t *testing.T, count int, store *censusDocumentWriter, location func(*PrivateDiscoverySession) acquisition.DefinitionProbePrivate, badRef bool, inspect ...func(*FrozenDocumentManifest)) {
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
	if location != nil {
		c.FolderDepths.Up = 1
		c.FolderDepths.Down = 1
		c.CaptureCallDirections = PrivateCallsIncoming | PrivateCallsOutgoing
	}
	confirmed := 0
	var delivery error
	out, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
		if e := s.Supply(ctx, f.URI, "go"); e != nil {
			return e
		}
		q := acquisition.Request{Context: s.FolderAcquisitionContext(), Mode: acquisition.Slice, Limits: acquisition.Limits{MaxRequests: new(1000), MaxNodes: 100, MaxEvidenceBytes: 1 << 20, MaxPathWork: 100000, Timeout: 5 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
		for i := 0; i < count; i++ {
			pos := lsp.Position{Line: uint32(i), Character: 5}
			rows, e := s.FolderDiscoveryPrepare(ctx, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}, Position: pos})
			if e != nil || len(rows) != 1 || rows[0].Name != itemAt(pos).Name || rows[0].SelectionRange.Start != pos {
				return fmt.Errorf("confirm %d: %v", i, e)
			}
			confirmed++
			x := acquisition.Target{UpDepth: c.FolderDepths.Up, DownDepth: c.FolderDepths.Down, ID: rows[0].Name, Locator: acquisition.Locator{URI: f.URI, LanguageID: "go", Line: &pos.Line, Character: &pos.Character}}
			if i == 0 {
				x.ID = "root"
				q.Root = x
			} else {
				q.RequiredTargets = append(q.RequiredTargets, x)
			}
		}
		if count == 18 { // After 18 real prepare confirmations, schedule a missing symbol on the final target.
			q.RequiredTargets[count-2].Locator = acquisition.Locator{URI: f.URI, LanguageID: "go", Symbol: "AbsentSyntheticSymbol"}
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
		probe := acquisition.DefinitionProbePrivate(func(context.Context, acquisition.AcquisitionContext, acquisition.Supply, string, lsp.Position, int, int) (acquisition.DefinitionObservation, error) {
			panic("unexpected depth-zero exchange")
		})
		if location != nil {
			probe = location(s)
			if badRef {
				next := probe
				substituted := false
				probe = func(ctx context.Context, ac acquisition.AcquisitionContext, sup acquisition.Supply, method string, pos lsp.Position, b, m int) (acquisition.DefinitionObservation, error) {
					// Install another legitimate equal-sized locator before replacing
					// the scheduled bytes in-place; a membership-only check accepts it.
					if !substituted {
						substituted = true
						var ref censusRequestV1
						if e := json.Unmarshal(sup.Observation, &ref); e != nil {
							t.Fatal(e)
						}
						line := uint32(7)
						ref.Locator.Line = &line
						other, e := store.capture(ctx, s, ac, ref.Locator)
						if e != nil || len(other.Observation) != len(sup.Observation) || bytes.Equal(other.Observation, sup.Observation) {
							t.Fatalf("substitution setup: %v", e)
						}
						copy(sup.Observation, other.Observation)
					}
					return next(ctx, ac, sup, method, pos, b, m)
				}
			}
		}
		delivery = s.runFolderMixed(ctx, q, probe, store)
		return delivery
	})
	if starts != 1 || confirmed != count {
		t.Fatalf("starts=%d confirmed=%d err=%v", starts, confirmed, err)
	}
	r, ok := out.OwnedMethods.TakeFolderMixed()
	if count == 18 {
		d, known := PrivateDiscoveryRefusalFromError(err)
		raw, _ := json.Marshal(d)
		if delivery == nil || !strings.HasPrefix(delivery.Error(), "folder target 17 (F017):") || out.OwnedMethods.Available() || !out.Failed || ok || !known || !strings.Contains(string(raw), `"consume_check":"target_selection"`) {
			t.Fatalf("native refusal: delivered=%t known=%t refusal=%s", ok, known, raw)
		}
		if bytes.Contains(raw, []byte("F017")) || bytes.Contains(raw, []byte(f.URI)) || bytes.Contains(raw, []byte("AbsentSyntheticSymbol")) {
			t.Fatal("private data in refusal")
		}
		t.Log("confirmed=18 consume_check=target_selection native_delivery=false")
		return
	}
	if badRef {
		_, ev := peer.mark()
		if err == nil || ok || !store.failed || slices.Contains(ev, "textDocument/references") || slices.Contains(ev, "textDocument/definition") {
			t.Fatalf("invalid ref delivered or dispatched: ok=%v err=%v events=%v", ok, err, ev)
		}
		t.Logf("bad reference: transfer=%v events=%v", ok, ev)
		return
	}
	if err != nil || !ok || !out.CleanupJoined || len(r.Targets) != count {
		t.Fatalf("group transfer: err=%v delivery=%v joined=%t targets=%d", err, delivery, out.CleanupJoined, len(r.Targets))
	}
	for _, check := range inspect {
		check(out.OwnedMethods.FrozenDocumentManifest())
	}
	if location != nil {
		_, events := peer.mark()
		var refs int
		for _, ev := range events {
			if ev == "textDocument/references" {
				refs++
			}
		}
		t.Logf("wire=%v references=%+v definition gaps=%+v", events, r.References, r.DefinitionGaps)
		if !slices.Contains(events, "textDocument/definition") || refs == 0 || len(r.References) != refs || len(r.DefinitionGaps) == 0 {
			t.Fatalf("no observed reference query: events=%v occurrences=%v requests=%+v", events, r.References, r.Usage)
		}
		records := map[string]acquisition.RequestRecord{}
		for _, rec := range r.Requests {
			records[rec.ID] = rec
		}
		checkOrigin := func(id, method string, bindings []string) {
			t.Helper()
			q := records[id]
			if q.Method != method || q.Outcome != "SUCCESS" || !q.Attempted || !q.CaptureComplete || len(bindings) == 0 {
				t.Fatalf("unproven origin %s: %+v", method, q)
			}
			for _, id := range bindings {
				if _, ok := records[id]; !ok {
					t.Fatalf("unknown binding request %s", id)
				}
			}
		}
		for _, g := range r.DefinitionGaps {
			checkOrigin(g.RequestID, "textDocument/definition", g.BindingRequests)
			if g.Ordinal != 0 || g.Reason == "" {
				t.Fatalf("unexpected definition gap: %+v", g)
			}
		}
		for _, s := range r.Supplies {
			if !bytes.Contains(s.Observation, []byte(`"census-supply/v1"`)) || bytes.Contains(s.Observation, []byte(`"Content"`)) {
				t.Fatal("inline original in coordinator result")
			}
		}
		for _, occ := range r.References {
			checkOrigin(occ.RequestID, "textDocument/references", occ.BindingRequests)
			if occ.Ordinal != 0 || occ.Gap != "DOCUMENT_SYMBOL_ABSENT" || occ.BoundSourceNodeID != "" {
				t.Fatalf("unexpected reference binding: %+v", occ)
			}
			if occ.RequestID == "" || occ.SourceURI != f.URI || occ.BoundSourceNodeID == "" && occ.Gap == "" {
				t.Fatalf("unattributed reference: %+v", occ)
			}
		}
		return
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

func TestOfflineFirstConsumeCheck(t *testing.T) {
	for _, n := range []int{17, 18} {
		t.Run(fmt.Sprint(n), func(t *testing.T) { testFolderGroupedOwnedDelivery(t, n, nil) })
	}
}
