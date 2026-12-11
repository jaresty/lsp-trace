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

func TestCandidateBatchCursor(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	plan, e := firstFolderPartitions("/frozen", []censusacquisition.SourceFile{{Path: "a.go", URI: "file:///frozen/a.go", LanguageID: "go"}}, censusacquisition.Filters{})
	if e != nil {
		t.Fatal(e)
	}
	alloc := NewInventoryNativeProfileV1().Allocation
	cap := alloc
	for i := range cap {
		cap[i] *= 2
	}
	c, s, e := newFolderCursorV2(r, strings.Repeat("a", 64), hashLabelV2("den"), plan, 1, cap)
	if e != nil {
		t.Fatal(e)
	}
	q, e := c.reserve(ctx, s)
	if e != nil {
		t.Fatal(e)
	}
	set := hashLabelV2("source and order")
	admission := candidateAdmission{owner: c, initial: &q}
	start, end, e := admission.claim(ctx, set, 19)
	if start != 0 || end != 16 {
		t.Fatal(start, end, e)
	}
	p, b := admission.proof, admission.claimed
	if e != nil || b.CandidateEnd != 16 {
		t.Fatal(b, e)
	}
	if _, _, e = q.beginCandidateBatch(ctx, set, 19); e == nil {
		t.Fatal("replayed initial claim")
	}
	calls := uint64(0)
	check := func(_ context.Context, i uint64) (candidateOutcome, error) {
		if i != calls {
			t.Fatalf("duplicate or skipped call %d, want %d", i, calls)
		}
		calls++
		return candidateOutcome{Candidate: hashLabelV2(fmt.Sprint(i)), Status: "NO_ITEM"}, nil
	}
	ready, e := c.finishCandidateBatch(ctx, p, b, check)
	if e != nil {
		t.Fatal(e)
	}
	rr, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer rr.Close()
	fresh := folderCursorV2{root: rr, key: c.key, plan: plan}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, rr, c.key, 8192)
	if e != nil {
		t.Fatal(e)
	}
	var head folderCursorState
	if e = json.Unmarshal(raw, &head); e != nil || head != ready {
		t.Fatal(head, e)
	}
	if _, _, e = fresh.reserveCandidateBatch(ctx, head, hashLabelV2("edited")); e == nil {
		t.Fatal("accepted source mismatch")
	}
	resume := candidateAdmission{owner: &fresh, head: head}
	if _, _, e := resume.claim(ctx, set, 18); e == nil {
		t.Fatal("accepted changed count")
	}
	start, end, e = resume.claim(ctx, set, 19)
	if start != 16 || end != 19 {
		t.Fatal(start, end, e)
	}
	p, b = resume.proof, resume.claimed
	if e != nil || b.CandidateOffset != 16 || b.CandidateEnd != 19 || b.Charged != cap || b.Next != 0 {
		t.Fatal(b, e)
	}
	if _, _, e = fresh.reserveCandidateBatch(ctx, head, set); e == nil {
		t.Fatal("accepted spent head")
	}
	done, e := fresh.finishCandidateBatch(ctx, p, b, check)
	if e != nil || done.Phase != "BATCH_CHECKED" || done.Next != 0 || done.CandidateOffset != 19 {
		t.Fatal(done, e)
	}
	if _, e = fresh.finishCandidateBatch(ctx, p, b, check); e == nil || calls != 19 {
		t.Fatal("replayed checked batch", calls, e)
	}
	ref := publication.StoredObject{ID: done.CandidateReceipt, Bytes: done.CandidateReceiptBytes}
	for _, start := range []int{16, 0} {
		data, e := publication.ReadObject(rr, batchObjectPrefix, ref)
		if e != nil {
			t.Fatal(e)
		}
		var receipt candidateBatchReceipt
		if e = json.Unmarshal(data, &receipt); e != nil || receipt.Offset != uint64(start) || len(receipt.Outcomes) != min(16, 19-start) {
			t.Fatal(receipt, e)
		}
		for i, o := range receipt.Outcomes {
			if o.Status != "NO_ITEM" || o.Candidate != hashLabelV2(fmt.Sprint(start+i)) {
				t.Fatal(i, o)
			}
		}
		ref = receipt.Previous
	}
	if ref != (publication.StoredObject{}) {
		t.Fatal(ref)
	}
}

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
