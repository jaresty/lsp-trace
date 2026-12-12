//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Independent small-fixture decoder. Start with the terminal range record, not
// the writer's table. Return a verified second page for the fresh-status control.
func checkNativeDocumentChain(t *testing.T, store, run, source string) string {
	t.Helper()
	load := func(path string) []byte {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	dir := filepath.Join(store, "partition-"+run+"-000000")
	var receipt struct {
		Run, Status, Observation string
		Ordinal                  int
	}
	if json.Unmarshal(load(filepath.Join(store, "durable", "folder-range-"+run+"-000000")), &receipt) != nil || receipt.Status != "CAPTURED" || receipt.Ordinal != 0 || receipt.Run != run {
		t.Fatal("terminal p0 receipt required")
	}
	obs := load(filepath.Join(dir, "observation.json"))
	var row struct {
		Documents struct {
			SHA256   [32]byte
			Bytes    int
			ReadWork uint64
		}
	}
	if fmt.Sprintf("sha256:%x", sha256.Sum256(obs)) != receipt.Observation || json.Unmarshal(obs, &row) != nil {
		t.Fatal("observation mismatch")
	}
	m := load(filepath.Join(dir, "census-document-manifest"))
	if len(m) != 72 || len(m) != row.Documents.Bytes || sha256.Sum256(m) != row.Documents.SHA256 {
		t.Fatal("manifest mismatch")
	}
	var orig [32]byte
	var session string
	var page string
	var lastLine uint32
	cost := uint64(len(m)*8 + 1)
	for i := 0; i < 2; i++ {
		key := [32]byte(m[36*i : 36*i+32])
		n := binary.BigEndian.Uint32(m[36*i+32 : 36*i+36])
		b := load(filepath.Join(dir, fmt.Sprintf("census-reference-%x", key)))
		var r struct {
			Format   string
			Original [32]byte
			Size     int
			Request  struct {
				SessionID  string `json:"session_id"`
				Generation uint64
			}
			Locator struct {
				URI  string
				Line *uint32
			}
		}
		if len(b) != int(n) || sha256.Sum256(b) != key || json.Unmarshal(b, &r) != nil || r.Format != "census-supply/v1" || r.Size <= 65536 || r.Size > 8<<20 || r.Locator.Line == nil || r.Request.SessionID == "" {
			t.Fatalf("invalid reference at ordered entry %d", i)
		}
		if i != 0 && (orig != r.Original || session != r.Request.SessionID || *r.Locator.Line <= lastLine) {
			t.Fatal("reference order/shared original mismatch")
		}
		orig, session, lastLine = r.Original, r.Request.SessionID, *r.Locator.Line
		var raw []byte
		pages := 0
		for len(raw) < r.Size {
			p := filepath.Join(dir, fmt.Sprintf("census-original-%x-%04d", orig, pages))
			b := load(p)
			if len(b) != min(65536, r.Size-len(raw)) {
				t.Fatal("page length")
			}
			if pages == 1 {
				page = p
			}
			raw = append(raw, b...)
			pages++
		}
		var d struct {
			Format, URI, SessionID string
			Generation             uint64
			DocumentVersion        int
			Content                []byte
		}
		if sha256.Sum256(raw) != orig || json.Unmarshal(raw, &d) != nil || d.Format != "census-document/v1" || d.URI != r.Locator.URI || d.SessionID != session || d.Generation != r.Request.Generation || d.DocumentVersion <= 0 || !bytes.Equal(d.Content, []byte(source)) {
			t.Fatal("original mismatch")
		}
		cost += uint64(8*(int(n)+r.Size) + 1 + pages)
	}
	if cost != row.Documents.ReadWork {
		t.Fatalf("document work %d != %d", cost, row.Documents.ReadWork)
	}
	t.Logf("independent CAPTURED chain: 2 ordered refs, 1 shared original, %d source bytes, %d read work", len(source), cost)
	return page
}
