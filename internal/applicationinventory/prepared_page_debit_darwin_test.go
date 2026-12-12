package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"testing"
)

// Exercise the window caller's debit and native predecessor CAS without running
// another partition. The synthetic ledger isolates the balance boundary; the
// complete preparation-head validator is intentionally not replaced in production.
func TestPreparedPageCallerDebit(t *testing.T) {
	const extra = 90600
	charge, _ := is.PreparedPageCharge(extra)
	for _, mode := range []string{"exact", "short", "stale"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			if e := os.Chmod(dir, 0700); e != nil {
				t.Fatal(e)
			}
			r, e := publication.OpenRoot(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			ctx := context.Background()
			old := []byte("spent window")
			_, e = publication.PublishBoundFile(r, "claim", old, func([]byte) error { return nil })
			if e != nil {
				t.Fatal(e)
			}
			h := durableInventoryHead{Used: 100, Limit: 100 + charge, PreparedAudit: &is.PreparedTerminalAudit{Spent: true, Remaining: 1}}
			working := *h.PreparedAudit
			claimed := bytes.Clone(old)
			if mode == "short" {
				h.Limit--
			}
			if mode == "stale" {
				claimed = []byte("stale predecessor")
			}
			calls := 0
			commit := func(ctx context.Context, n durableInventoryHead, b []byte) ([]byte, error) {
				calls++
				raw, _ := json.Marshal(n.PreparedAudit)
				_, e := publication.CommitBoundFile(ctx, r, "claim", b, raw)
				return raw, e
			}
			e = debitPreparedPages(ctx, &h, &working, &claimed, extra, commit)
			disk, de := os.ReadFile(filepath.Join(dir, "claim"))
			if de != nil {
				t.Fatal(de)
			}
			if mode == "exact" {
				if e != nil || calls != 1 || h.Used != h.Limit || h.Work != 32*h.Used || working.PageDebit != charge || !bytes.Equal(claimed, disk) {
					t.Fatalf("exact: calls=%d used=%d limit=%d err=%v", calls, h.Used, h.Limit, e)
				}
				return
			}
			if e == nil || working.PageDebit != 0 || h.Used != 100 || !bytes.Equal(disk, old) || mode == "short" && calls != 0 || mode == "stale" && calls != 1 {
				t.Fatalf("failed debit: calls=%d used=%d err=%v", calls, h.Used, e)
			}
		})
	}
}
