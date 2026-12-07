//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Construct independently enumerable metadata, then remove the workspace. All
// subsequent verification is against immutable segment extents, never sources.
func TestFolderIndexWitness(t *testing.T) {
	ctx := context.Background()
	workspace, _ := filepath.EvalSymlinks(t.TempDir())
	run := strings.Repeat("a", 64)
	sel, _ := scopejob.FreezeSelection([]string{"go"}, nil)
	c, e := scopejob.Canonical(scopejob.Config{Workspace: workspace, Roots: []string{"."}, Profile: "gopls", Language: "go", Budget: scopejob.DefaultBudget(), Selection: sel})
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 70; i++ {
		if e = os.Mkdir(filepath.Join(workspace, fmt.Sprintf("d%02d", i)), 0700); e != nil {
			t.Fatal(e)
		}
	}
	for _, f := range []string{"feature.go", "go.mod"} {
		if e = os.WriteFile(filepath.Join(workspace, f), []byte("marker"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	cur, e := scopejob.OpenEnumeration(c)
	if e != nil {
		t.Fatal(e)
	}
	a, b := cur.Batch(ctx, 128), cur.Batch(ctx, 128)
	if cur.Close() != nil || a.Done || !b.Done {
		t.Fatal("bad discriminator")
	}
	if e = os.RemoveAll(workspace); e != nil {
		t.Fatal(e)
	}
	type row struct {
		path string
		i, j int
	}
	var expected []row
	for i, batch := range []scopejob.EnumerationBatch{a, b} {
		for j, r := range batch.Records {
			if r.Kind == "REGULAR_FILE" {
				expected = append(expected, row{r.Path, i, j})
			}
		}
	}
	if len(expected) != 2 {
		t.Fatal(expected)
	}
	for _, arm := range []string{"exact", "wrong-tail", "swap-files", "missing-file", "extra-file", "wrong-config", "wrong-head", "wrong-batches", "wrong-work", "wrong-steps", "wrong-length", "missing-eof", "invalid-dfs", "work-short", "descriptor-short", "partial-then-final"} {
		t.Run(arm, func(t *testing.T) {
			cfg := c
			if arm == "work-short" {
				w, ok := scopejob.InventoryEnumerationWork(scopejob.InventoryExtensionFunding, c, 256)
				if !ok {
					t.Fatal("quote")
				}
				cfg.Budget.Work = w - 1
			}
			x, e := NewFolderMembershipIndex(run, cfg)
			if e != nil {
				t.Fatal(e)
			}
			if arm == "descriptor-short" {
				x.space = 39
			}
			first := a
			if arm == "partial-then-final" {
				first.Reason = "INTERRUPTED"
			}
			r0, h0, e := x.EncodeBatch(ctx, first, 128)
			if arm == "descriptor-short" {
				if e == nil || len(r0) != 0 {
					t.Fatal("unfunded witness")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if _, ok := x.Closure(run, h0, 1, 128, x.work, x.total); ok {
				t.Fatal("prefix accepted")
			}
			if arm == "invalid-dfs" {
				bad := b
				bad.Frontier = []string{"invented"}
				if _, _, e = x.EncodeBatch(ctx, bad, 128); e == nil {
					t.Fatal("invented EOF")
				}
				return
			}
			if arm == "missing-eof" {
				return
			}
			r1, h1, e := x.EncodeBatch(ctx, b, 128)
			if arm == "work-short" || arm == "partial-then-final" {
				if e == nil || len(r1) != 0 {
					t.Fatal("invalid extension")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			var header struct {
				Previous string
				Index    int
			}
			if json.Unmarshal(r1, &header) != nil || header.Index != 1 || header.Previous != h0 {
				t.Fatal("wrong encoded order")
			}
			base := t.TempDir()
			if e = os.Chmod(base, 0700); e != nil {
				t.Fatal(e)
			}
			r, e := publication.OpenRoot(base)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			dir := filepath.Join(base, "inventory-scope-"+run)
			if e = os.Mkdir(dir, 0700); e != nil {
				t.Fatal(e)
			}
			if arm == "swap-files" {
				r0, r1 = r1, r0
			}
			if arm == "wrong-tail" {
				r1 = slices.Clone(r1)
				r1[len(r1)-1] = ' '
			}
			for i, v := range [][]byte{r0, r1} {
				if arm == "missing-file" && i == 1 {
					continue
				}
				if e = os.WriteFile(filepath.Join(dir, fmt.Sprintf("segment-%08d.json", i)), v, 0600); e != nil {
					t.Fatal(e)
				}
			}
			if arm == "extra-file" {
				if e = os.WriteFile(filepath.Join(dir, "other"), nil, 0600); e != nil {
					t.Fatal(e)
				}
			}
			en := retainedEnumerationV1{Policy: scopejob.InventoryExtensionFunding, Claims: 2, Batches: 2, Last: h1, Closed: true, Steps: 256, PolicyWork: x.work, MetadataBytes: uint64(len(r0) + len(r1))}
			if arm == "wrong-head" {
				en.Last = h0
			}
			switch arm {
			case "wrong-batches":
				en.Batches--
				en.Claims--
			case "wrong-work":
				en.PolicyWork--
			case "wrong-steps":
				en.Steps--
			case "wrong-length":
				en.MetadataBytes--
			}
			if arm == "wrong-config" {
				cfg.Profile = "other"
			}
			projection, n, e := x.verify(ctx, r, cfg, en, run)
			if arm == "exact" {
				if e != nil || n != en.MetadataBytes || len(projection.Files) != 2 || projection.Denominator != "sha256:"+h1 {
					t.Fatal(n, e)
				}
				for k, f := range projection.Files {
					if f.Path != expected[k].path || f.Segment != expected[k].i || f.Record != expected[k].j || f.Size != 6 {
						t.Fatal("false membership", f)
					}
				}
			} else if e == nil || len(projection.Files) != 0 {
				t.Fatal("corruption exposed projection", arm)
			}
			if _, _, e = x.verify(ctx, r, cfg, en, run); e == nil {
				t.Fatal("index reused")
			}
		})
	}
}

func TestIndexedPartitionDebitBoundary(t *testing.T) {
	base := InventoryNativeControlBytesV1 - newFolderControlBudget().segment
	exact := (64 << 20) - base
	for _, tc := range []struct {
		n, want uint64
		ok      bool
	}{{0, 0, false}, {1, base + 1, true}, {exact, 64 << 20, true}, {exact + 1, 0, false}, {^uint64(0), 0, false}} {
		got, ok := IndexedPartitionDebit(tc.n)
		if got != tc.want || ok != tc.ok {
			t.Fatal(tc, got, ok)
		}
	}
}
