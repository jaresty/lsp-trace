package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"testing"
)

func TestPreparedPageRowRead(t *testing.T) {
	for _, mode := range []string{"exact", "short", "wrong-receipt", "corrupt-after-debit"} {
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
			file := censusacquisition.SourceFile{Path: "a", URI: "file:///a"}
			page := frozenRangePage{Members: []frozenRangeMember{{File: file, Digest: [32]byte{1}, Size: 1}}}
			b, _ := json.Marshal(map[string]any{"Run": "test", "Members": []PreparedMember{{File: file, Size: 1, Digest: page.Members[0].Digest}}})
			ref, e := publication.StoreObject(r, "folder-prepared-page-", b)
			if e != nil {
				t.Fatal(e)
			}
			name := "partition-test-000000"
			child, e := r.OpenPrivateChild(name, true)
			if e != nil {
				t.Fatal(e)
			}
			row := pa.Candidate{Path: file.Path, URI: file.URI, SourceDigest: [32]byte{1}, Name: string(bytes.Repeat([]byte{'a'}, 320))}
			var rows []pa.Candidate
			for i := range 129 {
				row.Ordinal = i
				rows = append(rows, row)
			}
			raw, _ := json.Marshal(map[string]any{"Schema": "lsp-trace.partition-observation.v2", "Run": "test", "Completion": digest(b), "Candidates": pa.CandidateCoverage{Rows: rows}, "Members": []censusacquisition.SourceFile{file}, "DocumentSymbols": []string{"ok"}})
			d := candidateObservationDebit{cap: countersV2{WriteBytes: 1 << 20, ReadHashBytes: 8 << 20}}
			m, e := d.publishPages(ctx, child, raw)
			if e != nil {
				t.Fatal(e)
			}
			if e = child.Close(); e != nil {
				t.Fatal(e)
			}
			var meta observationPages
			json.Unmarshal(m, &meta)
			aggregate := len(raw) + len(m)
			cost := uint64(2*aggregate + len(raw) + len(meta.Pages) + 1 - 2*folderPriorObservationMax)
			budget := cost
			if mode == "short" {
				budget--
			}
			calls := 0
			paid := uint64(0)
			receipt := digest(m)
			if mode == "wrong-receipt" {
				receipt = digest(raw)
			}
			var index PreparedIndex
			index.Stage = "PREPARED"
			index.Plan.PrepPageBound = 4096
			index.Plan.Ranges = 1
			index.Cursor.RangePricing = true
			index.Cursor.Ranges = 1
			index.Cursor.Pages = 1
			q := uint64(2*(ref.Bytes+1) + 512)
			index.Cursor.Peaks = []PrepPeak{{Pages: 1, End: 1, Ref: ref, Low: q, High: q, Max: q}}
			w, _, _, _, _, e := VerifyPreparedAuditRow(ctx, r, "test", "", index, CapturedRangePrefix{Completion: digest(b), Observation: receipt, Captured: RangeCapture{Observation: receipt}}, publication.StoredObject{}, [32]byte{}, "", func(n uint64) error {
				calls++
				if n != cost {
					t.Fatalf("debit %d want %d", n, cost)
				}
				if n > budget {
					return ErrDiscoveryProvenance
				}
				paid += n
				if mode == "corrupt-after-debit" {
					p := filepath.Join(dir, name, "observation-page-"+meta.Pages[0].ID)
					if e := os.WriteFile(p, bytes.Repeat([]byte{'z'}, meta.Pages[0].Bytes), 0600); e != nil {
						t.Fatal(e)
					}
				}
				return nil
			})
			if mode == "exact" {
				if e != nil || calls != 1 || paid != cost || w.ObservationBytes != uint64(aggregate) {
					t.Fatalf("exact: aggregate=%d calls=%d paid=%d err=%v", w.ObservationBytes, calls, paid, e)
				}
				return
			}
			if e == nil || mode == "short" && (calls != 1 || paid != 0) || mode == "wrong-receipt" && calls != 0 || mode == "corrupt-after-debit" && (calls != 1 || paid != cost) {
				t.Fatalf("%s calls=%d paid=%d err=%v", mode, calls, paid, e)
			}
		})
	}
}
