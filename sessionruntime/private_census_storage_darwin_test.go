package sessionruntime

import (
	"bytes"
	"context"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestFrozenCoordinatorDiskSupplies(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	testFolderGroupedOwnedDelivery(t, 2, &censusDocumentWriter{root: r})
}

func TestPrivateCensusStoredOwnerReplay(t *testing.T) {
	ctx := context.Background()
	m, q, file, _ := supplyFixture(t, bytes.Repeat([]byte("// source\n"), 10000))
	src := m.PrepareDocument(ctx, q).Supply
	if src == nil {
		t.Fatal("no owner")
	}
	src.Params = append(src.Params, ' ')
	const cap = 64 << 20
	w := &privateDiscoveryWindow{ctx: ctx, remaining: PrivateDiscoveryLimits{RetainedBytes: cap, Work: cap}, ownedMethods: &privateDiscoveryOwnedMethods{sources: map[string]*DocumentSupply{}}}
	ctx = context.WithValue(ctx, privateDiscoveryContextKey{}, w)
	w.ownSupply(src)
	s := PrivateDiscoverySession{members: []PrivateDiscoveryMember{{URI: q.URI, LanguageID: q.LanguageID}}, supplied: map[string]bool{q.URI: true}, client: privateDiscoveryClient{w: w, id: q.SessionID, generation: q.Generation, deadline: time.Now().Add(time.Minute), metadata: SessionMetadata{PositionEncoding: "utf-16"}}}
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	open := func() *publication.Root {
		r, e := publication.OpenRoot(dir)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	d := censusDocumentWriter{root: open()}
	ac := s.FolderAcquisitionContext()
	var locs []acquisition.Locator
	for _, sym := range []string{"alpha", "beta"} {
		l := acquisition.Locator{URI: q.URI, LanguageID: q.LanguageID, Symbol: sym}
		if _, e := d.capture(ctx, &s, ac, l); e != nil {
			t.Fatal(e)
		}
		locs = append(locs, l)
	}
	if len(d.originals) != 1 || len(d.bindings) != 2 {
		t.Fatal("duplicate original or missing reference")
	}
	var page string
	for k := range d.originals {
		page = censusPageName(k, 0)
	}
	edit := bytes.Clone(src.Content)
	edit[0] = 'X'
	if e := os.WriteFile(file, edit, 0600); e != nil {
		t.Fatal(e)
	}
	v2 := m.PrepareDocument(context.Background(), q).Supply
	if v2 == nil || v2.DocumentVersion == src.DocumentVersion {
		t.Fatal("version did not change")
	}
	w.ownSupply(v2)
	if _, e := d.capture(ctx, &s, ac, locs[0]); e != nil {
		t.Fatal(e)
	}
	if len(d.originals) != 2 {
		t.Fatal("versions merged")
	}
	var replacement string
	for k := range d.originals {
		if n := censusPageName(k, 0); n != page {
			replacement = n
		}
	}
	bindings := d.bindings
	locs = append(locs, locs[0])
	want := []*DocumentSupply{src, src, v2}
	if e := d.root.Close(); e != nil {
		t.Fatal(e)
	}
	d = censusDocumentWriter{}
	w.takeOwnedMethods(false)
	m.Shutdown(context.Background())
	if e := os.Remove(file); e != nil {
		t.Fatal(e)
	}
	r := open()
	defer r.Close()
	for i, b := range bindings {
		budget := uint64(cap)
		got, e := replayCensusRecord(context.Background(), r, b, ac, locs[i], &budget)
		if e != nil || !reflect.DeepEqual(got, want[i]) {
			t.Fatal("disk replay", e)
		}
		oneShort := uint64(cap) - budget - 1
		if _, e = replayCensusRecord(ctx, r, b, ac, locs[i], &oneShort); e == nil {
			t.Fatal("one short accepted")
		}
		budget = cap
		if _, e = replayCensusRecord(ctx, r, b, ac, locs[(i+1)%2], &budget); e == nil {
			t.Fatal("swapped locator accepted")
		}
	}
	p := filepath.Join(dir, page)
	if e := os.Remove(p); e != nil {
		t.Fatal(e)
	}
	budget := uint64(cap)
	if _, e := replayCensusRecord(ctx, r, bindings[0], ac, locs[0], &budget); e == nil {
		t.Fatal("missing page accepted")
	}
	other, e := os.ReadFile(filepath.Join(dir, replacement))
	if e != nil || len(other) != censusPageBytes {
		t.Fatal("edited page", e)
	}
	if e := os.WriteFile(p, other, 0600); e != nil {
		t.Fatal(e)
	}
	budget = uint64(cap)
	if _, e := replayCensusRecord(ctx, r, bindings[0], ac, locs[0], &budget); e == nil {
		t.Fatal("substituted page accepted")
	}
}
