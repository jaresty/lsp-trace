//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
)

func TestIntegrityWindowMutationBoundary(t *testing.T) {
	ctx := context.Background()
	ws, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	sel, _ := scopejob.FreezeSelection([]string{"go"}, nil)
	cfg, e := scopejob.Canonical(scopejob.Config{Workspace: ws, Roots: []string{"."}, Profile: "gopls", Language: "go", Budget: scopejob.DefaultBudget(), Selection: sel})
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(ws, "f.go"), []byte("package f"), 0600); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 4100; i++ {
		if e = os.Mkdir(filepath.Join(ws, fmt.Sprintf("d%04d", i)), 0700); e != nil {
			t.Fatal(e)
		}
	}
	cur, e := scopejob.OpenEnumeration(cfg)
	if e != nil {
		t.Fatal(e)
	}
	var batches []scopejob.EnumerationBatch
	for {
		b := cur.Batch(ctx, scopejob.BatchSteps)
		if b.Reason != "" {
			t.Fatal(b.Reason)
		}
		batches = append(batches, b)
		if b.Done {
			break
		}
	}
	if cur.Close() != nil || len(batches) != 65 {
		t.Fatal("bad count-bound fixture", len(batches))
	}
	if e = os.RemoveAll(ws); e != nil {
		t.Fatal(e)
	}
	run := strings.Repeat("7", 64)
	for _, arm := range []string{"exact", "reserve-short", "cancel-between", "interrupt-after-last", "rewrite-earlier", "replace-earlier", "add-name", "replace-directory", "bad-later"} {
		t.Run(arm, func(t *testing.T) {
			base := t.TempDir()
			if e := os.Chmod(base, 0700); e != nil {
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
			x, e := NewPolicyFolderMembershipIndex(run, cfg, scopejob.InventoryReadbackFunding)
			if e != nil {
				t.Fatal(e)
			}
			path := func(i int) string { return filepath.Join(dir, fmt.Sprintf("segment-%08d.json", i)) }
			for i, b := range batches {
				raw, _, err := x.EncodeBatch(ctx, b, 128)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path(i), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			expected, ok := x.WindowPlan()
			if !ok || expected.Count != 2 {
				t.Fatal("wrong windows", expected)
			}
			en := retainedEnumerationV1{ReadbackReserved: uint64(len(batches)) * scopejob.SegmentBytes, Policy: x.policy, Claims: len(batches), Batches: len(batches), Closed: true, Last: x.last, Steps: x.steps, PolicyWork: x.work, MetadataBytes: x.total}
			if arm == "reserve-short" {
				en.ReadbackReserved--
			}
			cc, cancel := context.WithCancel(ctx)
			defer cancel()
			ended := uint64(0)
			out, n, err := x.verifyWindows(cc, r, cfg, en, run, func(window uint64) error {
				ended = window
				if arm == "interrupt-after-last" && window == 2 {
					return errors.New("cut before seal")
				}
				if window != 1 {
					return nil
				}
				switch arm {
				case "cancel-between":
					cancel()
				case "rewrite-earlier", "replace-earlier", "bad-later":
					name := path(0)
					if arm == "bad-later" {
						name = path(64)
					}
					st, err := os.Stat(name)
					if err != nil {
						t.Fatal(err)
					}
					buf, err := os.ReadFile(name)
					if err != nil {
						t.Fatal(err)
					}
					if arm == "replace-earlier" {
						if err = os.Rename(name, name+".old"); err != nil {
							t.Fatal(err)
						}
					} else {
						buf[len(buf)-1] = ' '
					}
					if err = os.WriteFile(name, buf, 0600); err != nil {
						t.Fatal(err)
					}
					if err = os.Chtimes(name, st.ModTime(), st.ModTime()); err != nil {
						t.Fatal(err)
					}
					if arm == "replace-earlier" {
						if err = os.Remove(name + ".old"); err != nil {
							t.Fatal(err)
						}
					}
				case "add-name":
					if err := os.WriteFile(filepath.Join(dir, "extra"), nil, 0600); err != nil {
						t.Fatal(err)
					}
				case "replace-directory":
					if err := os.Rename(dir, dir+".old"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(dir, 0700); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			})
			if arm == "exact" {
				if err != nil || n != x.total || x.windows != 2 || x.peak != expected.Peak || len(out.Files) != 1 || out.Files[0].Path != "f.go" {
					t.Fatal(n, x.windows, err)
				}
			} else {
				if err == nil || len(out.Files) != 0 || x.windows != 0 {
					t.Fatal("exposed unsealed prefix", arm, ended, n)
				}
				if arm == "reserve-short" && (ended != 0 || n != 0) {
					t.Fatal("read before funding", ended, n)
				}
				if arm == "cancel-between" && (ended != 1 || n == 0 || n >= x.total) {
					t.Fatal("unexpected canceled progress", ended, n)
				}
			}
			if _, _, err = x.verify(ctx, r, cfg, en, run); err == nil {
				t.Fatal("revived retired verifier")
			}
		})
	}
}

func TestReadbackWindowQuote(t *testing.T) {
	S := scopejob.SegmentBytes
	for _, c := range []struct {
		lengths []uint64
		end     int
		cost    uint64
	}{{[]uint64{S - 1, 1, 1}, 2, S}, {[]uint64{S - 1, 2}, 1, S - 1}, {[]uint64{S + 1}, 0, 0}, {[]uint64{0}, 0, 0}} {
		var w []segmentWitness
		for _, n := range c.lengths {
			w = append(w, segmentWitness{length: n})
		}
		end, n := nextWindow(w, 0)
		if end != c.end || n != c.cost {
			t.Fatal(end, n)
		}
	}
	const claims = 424
	reserve := uint64(claims) * S
	for _, test := range []struct {
		p    string
		r, n uint64
		ok   bool
	}{{scopejob.InventoryReadbackFunding, reserve, 65706517, true}, {scopejob.InventoryReadbackFunding, reserve - 1, 65706517, false}, {scopejob.InventoryReadbackFunding, reserve, reserve + 1, false}, {scopejob.InventoryExtensionFunding, reserve, 65706517, false}, {scopejob.InventoryExtensionFunding, 0, 65706517, false}} {
		_, ok := IndexedOwnerDebit(test.p, claims, test.r, test.n)
		if ok != test.ok {
			t.Fatal(test)
		}
	}
}
