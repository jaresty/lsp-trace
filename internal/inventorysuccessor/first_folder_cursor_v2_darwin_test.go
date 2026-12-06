package inventorysuccessor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
	"os"
	"strings"
	"testing"
)

func TestFolderCursorV2(t *testing.T) {
	for _, tc := range []struct {
		name                string
		operations, vectors int
		interrupt           bool
	}{{"three", 3, 3, false}, {"operation ceiling", 2, 3, false}, {"vector ceiling", 3, 2, false}, {"interrupt", 3, 3, true}} {
		t.Run(tc.name, func(t *testing.T) {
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
			const ws = "/frozen"
			var files []censusacquisition.SourceFile
			for i := 0; i < 33; i++ {
				p := fmt.Sprintf("f%02d.go", i)
				files = append(files, censusacquisition.SourceFile{Path: p, URI: "file://" + ws + "/" + p, LanguageID: "go"})
			}
			plan, e := firstFolderPartitions(ws, files, censusacquisition.Filters{})
			if e != nil {
				t.Fatal(e)
			}
			alloc := NewInventoryNativeProfileV1().Allocation
			cap := alloc
			for i, n := range cap {
				cap[i] = n * uint64(tc.vectors)
			}
			c, s, e := newFolderCursorV2(r, strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64), plan, uint64(tc.operations), cap)
			if e != nil {
				t.Fatal(e)
			}
			next := 0
			effects := 0
			read := func() folderCursorState {
				t.Helper()
				raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, c.key, 8192)
				if e != nil {
					t.Fatal(e)
				}
				var got folderCursorState
				if e = json.Unmarshal(raw, &got); e != nil {
					t.Fatal(e)
				}
				return got
			}
			for i := 0; i < 3; i++ {
				q, e := c.reserve(ctx, s)
				if i >= min(tc.operations, tc.vectors) {
					if !errors.Is(e, errFolderCeiling) || read() != s || effects != i {
						t.Fatal("ceiling reset", e)
					}
					return
				}
				if e != nil {
					t.Fatal(e)
				}
				if _, e := c.reserve(ctx, s); e == nil {
					t.Fatal("stale reserve")
				}
				alias := q
				interrupted := errors.New("injected interruption")
				var err error
				s, err = q.consume(ctx, func(_ context.Context, members []censusacquisition.SourceFile) error {
					got := read()
					effects++
					if got.Phase != "CLAIMED" || got.Spent != uint64(effects) {
						t.Fatal("effect before debit", got)
					}
					for j, n := range alloc {
						if got.Charged[j] != uint64(effects)*n {
							t.Fatal("currency reset", j)
						}
					}
					for _, m := range members {
						if m != files[next] {
							t.Fatal("membership", m, next)
						}
						next++
					}
					if tc.interrupt {
						return interrupted
					}
					return nil
				})
				if _, e := alias.consume(ctx, func(context.Context, []censusacquisition.SourceFile) error { t.Fatal("replayed effect"); return nil }); e == nil {
					t.Fatal("replayed claim")
				}
				if tc.interrupt {
					got := read()
					if _, _, freshErr := newFolderCursorV2(r, got.Run, got.Denominator, plan, uint64(tc.operations), cap); !errors.Is(freshErr, os.ErrExist) {
						t.Fatal("interruption permitted fresh cursor", freshErr)
					}
					if !errors.Is(err, interrupted) || got.Phase != "CLAIMED" || got.Next != 0 || got.Spent != 1 {
						t.Fatal(got, err)
					}
					if _, e := c.reserve(ctx, got); e == nil {
						t.Fatal("refunded interruption")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if s.Phase != "DONE" || next != len(files) || effects != 3 {
				t.Fatal(s, next, effects)
			}
		})
	}
}
