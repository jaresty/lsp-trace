package inventorysuccessor

import (
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"os"
	"strings"
	"testing"
)

func TestPackedFragmentBoundaries(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	s := nativeSorter{ctx: context.Background(), r: r, run: "test", funded: 1 << 30}
	rec := func(i int) []scopejob.Record {
		return []scopejob.Record{{Kind: "REGULAR_FILE", Role: "NOT_SOURCE", Path: fmt.Sprintf("row-%03d", i)}}
	}
	for i := 0; i < 127; i++ {
		if e = s.add(rec(i)); e != nil {
			t.Fatal(e)
		}
	}
	if s.written != 0 || len(s.leaf.rows) != 127 {
		t.Fatal("premature publication")
	}
	if e = s.add(rec(127)); e != nil || len(s.levels[0]) != 1 || len(s.leaf.rows) != 0 {
		t.Fatal("row boundary", e)
	}
	if e = s.add(rec(128)); e != nil {
		t.Fatal(e)
	}
	ctx, stop := context.WithCancel(s.ctx)
	stop()
	s.ctx = ctx
	before := s.written
	if run, e := s.seal(); e == nil || run.root.Valid() || before != s.written {
		t.Fatal("cancelled buffered tail escaped")
	}
}
func TestPackedEncodedByteBoundary(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	s := nativeSorter{ctx: context.Background(), r: r, run: "quoted", funded: 100 << 20}
	for i := 0; i < 128; i++ {
		path := fmt.Sprintf("%03d-", i) + strings.Repeat("<&", 200)
		if e = s.add([]scopejob.Record{{Path: path, Role: "NOT_SOURCE", Kind: "REGULAR_FILE"}}); e != nil {
			t.Fatal(e)
		}
	}
	if len(s.levels[0]) != 1 || s.levels[0][0].count >= 128 || len(s.leaf.rows) == 0 {
		t.Fatal("not byte split")
	}
	first := s.levels[0][0]
	b, e := publication.ReadObject(r, nativePrefix, first.root)
	if e != nil || len(b) > 256<<10 {
		t.Fatal(e)
	}
	var pg nativePage
	if json.Unmarshal(b, &pg) != nil {
		t.Fatal("bad page")
	}
	pg.Rows = append(pg.Rows, s.leaf.rows[0])
	tooBig, _ := json.Marshal(pg)
	if len(tooBig) <= 256<<10 {
		t.Fatal("partial flushed before actual encoded limit")
	}
	out, e := s.seal()
	if e != nil || out.count != 128 {
		t.Fatal("merge byte boundary", e, out)
	}
	rd := nativeReader{s: &s, ref: out.root, left: out.count, asc: true}
	for i := 0; i < 128; i++ {
		row, ok, e := rd.next()
		if e != nil || !ok || !strings.HasPrefix(row.Path, fmt.Sprintf("%03d-", i)) {
			t.Fatal(i, e)
		}
	}
}
