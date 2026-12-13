//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func ordinaryMemberURI(workspace string) string {
	return (&url.URL{Scheme: "file", Path: filepath.Join(workspace, "member00.go")}).String()
}

// Decode the intact p0 store, not a writer-side table or selected copies.
// Return an authenticated second page for the subsequent missing-page control.
func checkNativeDocumentChain(t *testing.T, store, run, source, workspace string) string {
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
	if fmt.Sprintf("sha256:%x", sha256.Sum256(obs)) != receipt.Observation {
		t.Fatal("unbound observation")
	}
	lines := []uint32{1, 17}
	if hundredConfirmedFixture() {
		obs = readDenseObservation(t, dir, obs)
		count := 100
		if os.Getenv(compactOrdinaryFixture) == "1" {
			count--
		} // B100 has no prepared item.
		lines = make([]uint32, count)
		for i := range lines {
			lines[i] = uint32(i + 1)
		}
	}
	if json.Unmarshal(obs, &row) != nil {
		t.Fatal("observation mismatch")
	}
	m := load(filepath.Join(dir, "census-document-manifest"))
	if len(m) != 36*len(lines) || len(m) != row.Documents.Bytes || sha256.Sum256(m) != row.Documents.SHA256 {
		t.Fatal("manifest mismatch")
	}
	uri := ordinaryMemberURI(workspace)
	seen := make(map[[32]byte]int)
	var request acquisition.AcquisitionContext
	var page string
	cost := uint64(len(m)*8 + 1)
	for i, line := range lines {
		key := [32]byte(m[36*i : 36*i+32])
		n := binary.BigEndian.Uint32(m[36*i+32 : 36*i+36])
		b := load(filepath.Join(dir, fmt.Sprintf("census-reference-%x", key)))
		var r struct {
			Format   string
			Original [32]byte
			Size     int
			Request  acquisition.AcquisitionContext
			Locator  acquisition.Locator
		}
		if len(b) != int(n) || sha256.Sum256(b) != key || json.Unmarshal(b, &r) != nil || r.Format != "census-supply/v1" || r.Size <= 65536 || r.Size > 8<<20 || r.Locator.Line == nil || r.Request.SessionID == "" {
			t.Fatalf("invalid reference at ordered entry %d", i)
		}
		if r.Locator.URI != uri || *r.Locator.Line != line || r.Locator.Character == nil || *r.Locator.Character != 5 || r.Locator.LanguageID != "go" || r.Locator.Symbol != "" {
			t.Fatalf("reference %d does not bind expected target %s:%d:5: %+v", i, uri, line, r.Locator)
		}
		if r.Request.ID != r.Request.SessionID || r.Request.Generation == 0 || r.Request.PositionEncoding != "utf-16" || i > 0 && r.Request != request {
			t.Fatalf("reference %d request mismatch: %+v", i, r.Request)
		}
		request = r.Request
		orig := r.Original
		cost += uint64(8*(int(n)+r.Size) + 1 + (r.Size+65535)/65536)
		if size, ok := seen[orig]; ok {
			if size != r.Size {
				t.Fatal("conflicting original length")
			}
			continue
		}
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
		if sha256.Sum256(raw) != orig || json.Unmarshal(raw, &d) != nil || d.Format != "census-document/v1" || d.URI != r.Locator.URI || d.SessionID != request.SessionID || d.Generation != r.Request.Generation || d.DocumentVersion <= 0 || !bytes.Equal(d.Content, []byte(source)) {
			t.Fatal("original mismatch")
		}
		seen[orig] = r.Size
	}
	if cost != row.Documents.ReadWork {
		t.Fatalf("document work %d != %d", cost, row.Documents.ReadWork)
	}
	if len(seen) != 1 {
		t.Fatalf("expected shared source original, got %d originals", len(seen))
	}
	t.Logf("independent CAPTURED chain: %d ordered refs, %d distinct original, %d source bytes, %d read work", len(lines), len(seen), len(source), cost)
	return page
}
