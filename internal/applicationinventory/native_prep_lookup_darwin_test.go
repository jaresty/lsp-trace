package applicationinventory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// Independent synthetic input to the preparation kernel; not a CLI claim or
// permission to start a peer. Deliberately misalign page and range boundaries.
func TestFrozenOrdinalLookup(t *testing.T) {
	const count = 8193
	ctx := context.Background()
	ws, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	if e = os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	name := func(i int) string { return fmt.Sprintf("source-%05d.go", i) }
	body := func(i int) []byte { return []byte(fmt.Sprintf("package pkg // %05d\n", i)) }
	var next publication.StoredObject
	p := is.StagedNativePlan{Regular: count, Members: count, Ranges: 513, Identity: "oracle", PrepPageBound: 64 << 10}
	for end := count; end > 0; {
		start := max(0, end-128)
		page := struct {
			Run  string
			Prev publication.StoredObject
			Rows []map[string]any
		}{Run: "test", Prev: next}
		for i := end - 1; i >= start; i-- {
			b := body(i)
			if e = os.WriteFile(filepath.Join(ws, name(i)), b, 0600); e != nil {
				t.Fatal(e)
			}
			page.Rows = append(page.Rows, map[string]any{"p": name(i), "z": len(b), "l": "go", "s": true})
			p.SourceDebit += 4 * uint64(len(b)+1)
		}
		raw, e := json.Marshal(page)
		if e != nil {
			t.Fatal(e)
		}
		next, e = publication.StoreObject(r, "folder-native-run-", raw)
		if e != nil {
			t.Fatal(e)
		}
		p.ScanBytes += uint64(next.Bytes)
		end = start
	}
	p.Root = next
	x := nativePrepHead{Plan: p, Stage: "READY", Cursor: is.NativePrepCursor{Next: next, RangePricing: true}}
	for x.Cursor.Rows < count {
		x.Cursor, e = freezeNativePage(ctx, r, "test", scopejob.Config{Workspace: ws}, p, x.Cursor)
		if e != nil {
			t.Fatal(e)
		}
	}
	if x.Cursor.Pages != 65 || x.Cursor.Ranges != 513 || x.Cursor.SourceSpend != p.SourceDebit || x.Cursor.InputBytes != p.ScanBytes {
		t.Fatal("terminal accounting", x.Cursor)
	}
	if _, _, e := lookupPreparedOrdinal(ctx, r, "test", &x, 0, 1<<30); e == nil {
		t.Fatal("prefix lookup permitted")
	}
	x.Stage = "PREPARED"
	var spent, maxCost uint64
	for n := 0; n < 513; n++ {
		allow, ok := x.Cursor.LookupQuote(uint64(n))
		if !ok {
			t.Fatal(n)
		}
		members, c, e := lookupPreparedOrdinal(ctx, r, "test", &x, uint64(n), allow)
		if e != nil || len(members) != min(16, count-n*16) {
			t.Fatal("lookup", n, len(members), c, e)
		}
		if n == 0 {
			spent = c
		}
		maxCost = max(maxCost, c)
		for j, m := range members {
			i := n*16 + j
			uri := (&url.URL{Scheme: "file", Path: filepath.Join(ws, name(i))}).String()
			if m.File.Path != name(i) || m.File.URI != uri || m.File.LanguageID != "go" || !m.Eligible || m.Size != uint32(len(body(i))) || m.Digest != sha256.Sum256(body(i)) {
				t.Fatal("frozen identity", i, m)
			}
		}
	}
	if _, _, e = lookupPreparedOrdinal(ctx, r, "test", &x, 513, 1<<30); e == nil {
		t.Fatal("ordinal above plan")
	}
	if _, _, e = lookupPreparedOrdinal(ctx, r, "test", &x, 0, spent-1); e == nil {
		t.Fatal("underfunded read")
	}
	tail := x.Cursor.Peaks[len(x.Cursor.Peaks)-1].Ref
	path := filepath.Join(dir, "folder-prepared-page-"+tail.ID+".json")
	if e = os.WriteFile(path, []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, e = lookupPreparedOrdinal(ctx, r, "test", &x, 512, 1<<30); e == nil {
		t.Fatal("corrupt leaf accepted")
	}
	t.Logf("8193 frozen identities, 513 priced ordinals, 65 pages, %d peaks, max lookup debit %d, first lookup %d", len(x.Cursor.Peaks), maxCost, spent)
}

func lookupPreparedOrdinal(ctx context.Context, r *publication.Root, run string, x *nativePrepHead, ordinal, allow uint64) ([]preparedMember, uint64, error) {
	if x == nil {
		return nil, 0, ErrDurableInventory
	}
	return is.LookupPreparedOrdinal(ctx, func(ref publication.StoredObject) ([]byte, error) {
		return publication.ReadObject(r, "folder-prepared-page-", ref)
	}, run, &is.PreparedIndex{Plan: x.Plan, Cursor: x.Cursor, Stage: x.Stage}, ordinal, allow)
}
