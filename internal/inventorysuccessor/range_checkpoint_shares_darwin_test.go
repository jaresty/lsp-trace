package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
	"os"
	"strings"
	"testing"
)

func TestRangeCheckpointSharedAdmission(t *testing.T) {
	for _, mode := range []string{"exact", "short-write", "short-read", "stale"} {
		t.Run(mode, func(t *testing.T) {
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
			c, s, e := newFolderCursorV2(r, strings.Repeat("a", 64), hashLabelV2("den"), plan, 1, NewInventoryNativeProfileV1().Allocation)
			if e != nil {
				t.Fatal(e)
			}
			q, e := c.reserve(ctx, s)
			if e != nil {
				t.Fatal(e)
			}
			q.checkpoint.limit = countersV2{WriteBytes: 147456, ReadHashBytes: 11*65536 + 2 + 64*8194}
			old, _ := json.Marshal(q.state)
			if mode == "short-write" {
				q.checkpoint.limit.WriteBytes--
			}
			if mode == "short-read" {
				q.checkpoint.limit.ReadHashBytes--
			}
			if mode == "stale" {
				newHead := append(bytes.Clone(old), ' ')
				if _, e = publication.CommitBoundFile(ctx, r, c.key, old, newHead); e != nil {
					t.Fatal(e)
				}
				old = newHead
			}
			starts := 0
			effect := func(context.Context, []censusacquisition.SourceFile) error {
				starts++
				return q.checkpoint.observation.publish(r, []byte("fixture"), nil)
			}
			var hold candidateRangeHold
			next, e := q.consumeWithHold(ctx, effect, &hold)
			got, readErr := publication.ReadVerifiedBoundFile(r, c.key, 8192)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if mode == "exact" {
				want, _ := json.Marshal(next)
				if e != nil || starts != 1 || next.Phase != "DONE" || next.Spent != 1 || !bytes.Equal(want, got) {
					t.Fatalf("exact starts=%d head=%s err=%v", starts, got, e)
				}
			} else if e == nil || starts != 0 || !bytes.Equal(got, old) || (mode != "stale" && !errors.Is(e, errFolderCeiling)) {
				t.Fatalf("denial: starts=%d unchanged=%v err=%v", starts, bytes.Equal(got, old), e)
			}
			before := starts
			if _, e = q.consumeWithHold(ctx, effect, &hold); e == nil || starts != before {
				t.Fatal("replay")
			}
		})
	}
}
