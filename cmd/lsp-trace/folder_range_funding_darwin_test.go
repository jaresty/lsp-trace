//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Exercise the actual absence claim and owner take. A refused quote is not
// permission to replay a claim: each subtest constructs its own acquisition.
func TestFolderRangeOwnerFunding(t *testing.T) {
	for _, mode := range []string{"exact", "one-short", "second-original-spent", "wrong-owner"} {
		t.Run(mode, func(t *testing.T) {
			end := time.Now().Add(time.Minute)
			ctx, cancel := context.WithDeadline(context.Background(), end)
			defer cancel()
			owner, _ := growthOwner(t, provenanceSource(t), time.Now().Add(8*time.Second))
			ids, n, ok := owner.FolderSelections()
			if !ok || len(ids) != 2 {
				t.Fatalf("owner: %v %v", ids, ok)
			}
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			root, err := publication.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			run := strings.Repeat("d", 64)
			const empty = 32768
			quote := uint64(32768+8192*len(ids)) + n*(16+8*uint64(len(ids)))
			limit := uint64(empty) + quote
			if mode == "one-short" {
				limit--
			}
			c := ai.FolderRangeCapture{Root: root, Deadline: end, ByteLimit: limit, PacketLimit: 2}
			prev, err := c.Transfer(ctx, 0, run, "plan", "first", sessionruntime.PrivateDiscoveryOwnedMethods{})
			if err != nil || !prev.InlineEmpty || prev.Used != empty {
				t.Fatal("predecessor", prev, err)
			}
			t.Logf("selections=%d scalar=%d opening=%d stage=%d transfer=%d prior=%d cumulativeLimit=%d", len(ids), n, quote-uint64(len(ids))*8*n, 8*n, quote, prev.Used, limit)
			// Retire only the second selection's original. Its failed stage must
			// leave the permanent debit, never a receipt for the partial range.
			if mode == "second-original-spent" {
				retired := 0
				for i := 0; i < owner.GroupingQueryCount(); i++ {
					q, ok := owner.GroupingQuery(i)
					if ok && q.Method == "textDocument/documentSymbol" && strings.HasSuffix(q.URI, "/price.go") {
						if err := owner.ConsumeRetainedMethodV1(ctx, i, func([]byte, sessionruntime.OwnedMethodPair) error { return nil }); err != nil {
							t.Fatal(err)
						}
						retired++
					}
				}
				if retired != 1 {
					t.Fatal("missing second original", retired)
				}
			}
			transfer := c.Transfer
			if mode == "wrong-owner" {
				other, _ := growthOwner(t, provenanceSource(t), time.Now().Add(8*time.Second))
				transfer = func(bound context.Context, i int, r, p, o string, _ sessionruntime.PrivateDiscoveryOwnedMethods) (is.RangeCapture, error) {
					return c.Transfer(bound, i, r, p, o, other)
				}
			}
			next, evaluated, err := is.ControlledRangeTransfer(ctx, 1, run, "plan", "second", owner, transfer)
			if want := mode != "one-short" && mode != "wrong-owner"; evaluated != want {
				t.Fatalf("membership evaluated=%v, want %v", evaluated, want)
			}
			if mode == "wrong-owner" {
				if !errors.Is(err, ai.ErrDurableInventory) {
					t.Fatal("substitution", err)
				}
				if _, err := os.Stat(filepath.Join(dir, "folder-range-"+run+"-000001")); !os.IsNotExist(err) {
					t.Fatal("substitution wrote claim", err)
				}
				return
			}
			if mode == "second-original-spent" {
				if !errors.Is(err, ai.ErrRangeCaptureSpent) || next.Ref.Valid() {
					t.Fatal("partial transfer", next, err)
				}
				var claim struct {
					Status  string
					Used    uint64
					Receipt publication.StoredObject
				}
				raw, err := publication.ReadBoundFile(root, "folder-range-"+run+"-000001", 2048)
				if err != nil || json.Unmarshal(raw, &claim) != nil || claim.Status != "CLAIMED" || claim.Used != limit || claim.Receipt.Valid() {
					t.Fatal("lost partial debit", claim, err)
				}
				for pattern, want := range map[string]int{"inventory-preparation-source-*.json": 1, "folder-range-receipt-*.json": 0} {
					paths, err := filepath.Glob(filepath.Join(dir, pattern))
					if err != nil || len(paths) != want {
						t.Fatal(pattern, paths, err)
					}
				}
				return
			}
			if mode == "one-short" {
				var refusal *ai.RangeTransferByteRefusal
				if !errors.As(err, &refusal) || refusal.Scope != "capture_total" || refusal.ByteMetrics().Spent != prev.Used || refusal.ByteMetrics().Protected != quote {
					t.Fatal("refusal", err)
				}
				if _, err = os.Stat(filepath.Join(dir, "folder-range-"+run+"-000001")); !os.IsNotExist(err) {
					t.Fatal("successor claim", err)
				}
				got, q, ok := owner.FolderSelections()
				if !ok || q != n || !slices.Equal(ids, got) {
					t.Fatal("refusal spent owner")
				}
				return
			}
			if err != nil || next.Used != limit || next.InlineEmpty {
				t.Fatal("successor", next, err)
			}
			raw, err := publication.ReadObject(root, "folder-range-receipt-", next.Ref)
			if err != nil {
				t.Fatal(err)
			}
			var rec struct {
				Members      string
				Previous     publication.StoredObject
				Ordinal      int
				Before, Used uint64
				Slots        []struct {
					Lead   string
					Source publication.StoredObject
				}
			}
			if err = json.Unmarshal(raw, &rec); err != nil || rec.Previous != prev.Ref || rec.Ordinal != 1 || rec.Before != prev.Used || rec.Used != limit || len(rec.Slots) != len(ids) {
				t.Fatal("receipt chain", rec, err)
			}
			leads := []string{is.PartitionLeadID(1, ids[0]), is.PartitionLeadID(1, ids[1])}
			encoded, _ := json.Marshal(leads)
			if rec.Members != fmt.Sprintf("sha256:%x", sha256.Sum256(encoded)) {
				t.Fatal("wrong ordered successor membership", rec.Members)
			}
			for i, s := range rec.Slots {
				if s.Lead != is.PartitionLeadID(1, ids[i]) || !s.Source.Valid() {
					t.Fatalf("slot %d: %+v", i, s)
				}
			}
			// The owner struct is copyable, the retirement state must not be.
			alias := owner
			checked := 0
			for i := 0; i < alias.GroupingQueryCount(); i++ {
				q, ok := alias.GroupingQuery(i)
				if !ok || q.Method != "textDocument/documentSymbol" {
					continue
				}
				checked++
				err := alias.ConsumeRetainedMethodV1(ctx, i, func([]byte, sessionruntime.OwnedMethodPair) error {
					t.Fatal("staged original delivered again")
					return nil
				})
				if err == nil {
					t.Fatal("staged original still available", i)
				}
			}
			if checked != len(ids) {
				t.Fatalf("checked %d staged originals, want %d", checked, len(ids))
			}
			if _, ok := alias.TakeFolderMixed(); ok {
				t.Fatal("owner reusable after capture")
			}
		})
	}
}
