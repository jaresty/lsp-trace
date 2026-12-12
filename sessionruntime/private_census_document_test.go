package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"lsp-trace/internal/acquisition"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestPrivateCensusDocumentReuse(t *testing.T) {
	content := bytes.Repeat([]byte("// line\n"), 10000)
	m, q, file, _ := supplyFixture(t, content)
	src := m.PrepareDocument(context.Background(), q).Supply
	if src == nil {
		t.Fatal("no supply")
	}
	src.Params = append(src.Params, ' ')
	const limit = 16 << 20
	w := &privateDiscoveryWindow{ctx: context.Background(), remaining: PrivateDiscoveryLimits{RetainedBytes: limit, Work: limit}, ownedMethods: &privateDiscoveryOwnedMethods{sources: map[string]*DocumentSupply{}}}
	ctx := context.WithValue(w.ctx, privateDiscoveryContextKey{}, w)
	w.ownSupply(src)
	s := PrivateDiscoverySession{members: []PrivateDiscoveryMember{{URI: q.URI, LanguageID: q.LanguageID}}, supplied: map[string]bool{q.URI: true}, client: privateDiscoveryClient{w: w, id: q.SessionID, generation: q.Generation, deadline: time.Now().Add(time.Minute), metadata: SessionMetadata{PositionEncoding: "utf-16"}}}
	table := censusDocuments{}
	var refs [2][]byte
	var req [2]acquisition.AcquisitionContext
	var loc [2]acquisition.Locator
	var roots [2][32]byte
	before := w.remaining.RetainedBytes
	for i, id := range []string{"alpha", "beta"} {
		req[i] = acquisition.AcquisitionContext{ID: id, SessionID: q.SessionID, Generation: q.Generation, PositionEncoding: "utf-16"}
		loc[i] = acquisition.Locator{URI: q.URI, LanguageID: q.LanguageID, Symbol: id}
		got, e := s.captureCensusDocument(ctx, req[i], loc[i], table)
		if e != nil {
			t.Fatal(e)
		}
		refs[i] = got.Observation
		roots[i] = sha256.Sum256(refs[i])
	}
	if len(table) != 1 || roots[0] == roots[1] {
		t.Fatal("original or request cardinality")
	}
	var size int
	for _, raw := range table {
		size = len(raw)
	}
	if size <= 65536 || before-w.remaining.RetainedBytes != uint64(size+len(refs[0])+len(refs[1])) {
		t.Fatal("storage accounting")
	}
	w.takeOwnedMethods(false)
	m.Shutdown(context.Background())
	if e := os.Remove(file); e != nil {
		t.Fatal(e)
	}
	for i := range refs {
		cost := uint64(size + len(refs[i]))
		work := cost - 1
		if _, e := table.replay(roots[i], refs[i], req[i], loc[i], &work); e == nil {
			t.Fatal("one short accepted")
		}
		work = cost
		got, e := table.replay(roots[i], refs[i], req[i], loc[i], &work)
		if e != nil || work != 0 || !reflect.DeepEqual(got, src) {
			t.Fatal("detached replay", e)
		}
		work = limit
		if _, e := table.replay(roots[i], refs[i], req[1-i], loc[1-i], &work); e == nil {
			t.Fatal("swapped request")
		}
	}
	for key, raw := range table {
		raw[len(raw)-1] ^= 1
		work := uint64(limit)
		if _, e := table.replay(roots[0], refs[0], req[0], loc[0], &work); e == nil {
			t.Fatal("corrupt original")
		}
		delete(table, key)
		if _, e := table.replay(roots[0], refs[0], req[0], loc[0], &work); e == nil {
			t.Fatal("missing original")
		}
	}
}
