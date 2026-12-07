package inventorysuccessor

import (
	"context"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAuthenticatedFolderMembershipPages(t *testing.T) {
	ctx := context.Background()
	ws, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 600; i++ {
		if err = os.WriteFile(filepath.Join(ws, fmt.Sprintf("f%03d.go", i)), []byte("package x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sel, _ := scopejob.FreezeSelection([]string{"go"}, nil)
	cfg, err := scopejob.Canonical(scopejob.Config{Workspace: ws, Roots: []string{"."}, Profile: "gopls", Language: "go", Budget: scopejob.DefaultBudget(), Selection: sel})
	if err != nil {
		t.Fatal(err)
	}
	cur, err := scopejob.OpenEnumeration(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var batches []scopejob.EnumerationBatch
	var order []string
	for {
		b := cur.Batch(ctx, 128)
		if b.Reason != "" {
			t.Fatal(b.Reason)
		}
		for j, r := range b.Records {
			if r.Kind == "REGULAR_FILE" {
				order = append(order, fmt.Sprintf("%d:%d:%s:%d", len(batches), j, r.Path, r.Size))
			}
		}
		batches = append(batches, b)
		if b.Done {
			break
		}
	}
	if err = cur.Close(); err != nil || len(order) != 600 || len(batches) != 5 {
		t.Fatal(err, len(order))
	}
	if err = os.RemoveAll(ws); err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat("a", 64)
	for _, arm := range []string{"exact", "prefix", "bad-tail", "missing", "extra", "cancel-before-audit", "underfunded"} {
		t.Run(arm, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			r, err := publication.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			d := filepath.Join(dir, "inventory-scope-"+run)
			if err = os.Mkdir(d, 0700); err != nil {
				t.Fatal(err)
			}
			x, err := NewPolicyFolderMembershipIndex(run, cfg, scopejob.InventoryReadbackFunding)
			if err != nil {
				t.Fatal(err)
			}
			for i, b := range batches {
				if arm == "prefix" && b.Done {
					break
				}
				raw, _, e := x.EncodeBatch(ctx, b, 128)
				if e != nil {
					t.Fatal(e)
				}
				if arm == "bad-tail" && b.Done {
					raw[len(raw)-1] = ' '
				}
				if arm == "missing" && i == 2 {
					continue
				}
				if e = os.WriteFile(filepath.Join(d, fmt.Sprintf("segment-%08d.json", i)), raw, 0600); e != nil {
					t.Fatal(e)
				}
			}
			if !x.paged || x.files != nil || x.space+uint64(len(x.chain))*40 != 32768 {
				t.Fatal("held descriptor pages")
			}
			if arm == "extra" {
				if err = os.WriteFile(filepath.Join(d, "extra"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			en := retainedEnumerationV1{Policy: x.policy, Claims: len(x.chain), Batches: len(x.chain), Last: x.last, Closed: true, Steps: x.steps, PolicyWork: x.work, MetadataBytes: x.total, ReadbackReserved: uint64(len(x.chain)) * scopejob.SegmentBytes}
			if arm == "underfunded" {
				en.ReadbackReserved--
			}
			if _, e := x.preview(cfg, en, run); e == nil {
				t.Fatal("unclaimed paged preview")
			}
			cc, cancel := context.WithCancel(ctx)
			defer cancel()
			var tentative []string
			out, n, e := x.verifyPages(cc, r, cfg, en, run, func(uint64) error {
				if arm == "cancel-before-audit" {
					cancel()
				}
				return nil
			}, func(f FrozenFolderFileV1) error {
				tentative = append(tentative, fmt.Sprintf("%d:%d:%s:%d", f.Segment, f.Record, f.Path, f.Size))
				return nil
			})
			if arm == "exact" {
				if e != nil || out.Counts.Regular != 600 || out.Denominator != "sha256:"+x.last || len(out.Files) != 0 || n != x.total || !reflect.DeepEqual(tentative, order) {
					t.Fatal("membership/order", len(tentative), e)
				}
				p, ok := x.WindowPlan()
				if !ok {
					t.Fatal("no plan")
				}
				if spent, ok := p.AddPageDebit((64<<20)-p.PageControl, true); !ok || spent != 64<<20 {
					t.Fatal("exact page charge")
				}
				if _, ok := p.AddPageDebit((64<<20)-p.PageControl+1, true); ok {
					t.Fatal("borrowed page charge")
				}
			} else if e == nil || out.Denominator != "" || out.Counts.Regular != 0 || x.windows != 0 {
				t.Fatal("returned unsealed membership", arm)
			}
			if arm == "bad-tail" && (len(tentative) == 0 || len(tentative) >= 600) {
				t.Fatal("bad tail exposed", len(tentative))
			}
			if _, _, e = x.verifyPages(ctx, r, cfg, en, run, nil, func(FrozenFolderFileV1) error { return nil }); e == nil {
				t.Fatal("reused proof")
			}
		})
	}
}
