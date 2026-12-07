package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
)

// Exercise the real encoder, Darwin exact-handle staging/installed callbacks,
// and stamped integrity reader. Do not confuse publisher extent coverage with
// the largest segment currently reachable through a canonical DFS frontier.
func TestFolderSegmentPasses(t *testing.T) {
	ctx := context.Background()
	ws, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	deep := ws
	for range 3 {
		deep = filepath.Join(deep, strings.Repeat("&", 220))
		if e = os.Mkdir(deep, 0700); e != nil {
			t.Fatal(e)
		}
	}
	for i := range 128 {
		if e = os.Mkdir(filepath.Join(deep, fmt.Sprintf("%s%03d", strings.Repeat("&", 200), i)), 0700); e != nil {
			t.Fatal(e)
		}
	}
	sel, _ := scopejob.FreezeSelection([]string{"go"}, nil)
	cfg, e := scopejob.Canonical(scopejob.Config{Workspace: ws, Roots: []string{"."}, Profile: "gopls", Language: "go", Budget: scopejob.DefaultBudget(), Selection: sel})
	if e != nil {
		t.Fatal(e)
	}
	run := strings.Repeat("2", 64)
	idx, e := NewPolicyFolderMembershipIndex(run, cfg, scopejob.InventoryReadbackFunding)
	if e != nil {
		t.Fatal(e)
	}
	cur, e := scopejob.OpenEnumeration(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer cur.Close()
	b := cur.Batch(ctx, scopejob.BatchSteps)
	if b.Reason != "" {
		t.Fatal(b.Reason)
	}
	raw, d, e := idx.EncodeBatch(ctx, b, scopejob.BatchSteps)
	if e != nil || len(raw) < 300000 || fmt.Sprintf("%x", sha256.Sum256(raw)) != d {
		t.Fatal(len(raw), e)
	}
	for _, arm := range []string{"real-dfs", "publisher-bound-minus-one", "publisher-bound"} {
		t.Run(arm, func(t *testing.T) {
			payload := raw
			if arm != "real-dfs" {
				n := int(scopejob.SegmentBytes)
				if arm == "publisher-bound-minus-one" {
					n--
				}
				payload = append(bytes.Clone(raw), bytes.Repeat([]byte{' '}, n-len(raw))...)
			}
			dir := t.TempDir()
			if e := os.Chmod(dir, 0700); e != nil {
				t.Fatal(e)
			}
			r, e := publication.OpenRoot(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			var writes, installed, reads int
			var extents []int
			receipt, e := publication.PublishBoundFileWithTrace(r, "seg.json", payload, func(observed []byte) error {
				reads++
				if !bytes.Equal(observed, payload) || reads == 1 && installed != 0 || reads == 2 && installed != 1 {
					return fmt.Errorf("verification order/bytes")
				}
				extents = append(extents, len(observed))
				return nil
			}, func(ev publication.BoundFileTraceEvent) {
				if ev.OK && ev.Stage == "WRITE_FSYNC" {
					writes++
				}
				if ev.OK && ev.Stage == "HARDLINK" {
					installed++
				}
			})
			if e != nil || receipt == nil || receipt.VerificationStatus != "VERIFIED" || receipt.ByteLength != uint64(len(payload)) || writes != 1 || installed != 1 || reads != 2 {
				t.Fatal(e, receipt, writes, installed, reads)
			}
			if _, e = publication.VerifyPrivateStreamRevision(ctx, r, "seg.json", int64(len(payload)), receipt.Digest); e != nil {
				t.Fatal(e)
			}
			t.Logf("canonical encoding=%d published extent=%d staged-write=%d stage/installed read=%v later verified=%d", len(raw), len(payload), receipt.ByteLength, extents, len(payload))
		})
	}
}
