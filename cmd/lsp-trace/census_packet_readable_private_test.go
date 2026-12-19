//go:build (darwin || linux) && lsp_trace_packet_view_offline_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Explicitly opt-in, offline retained bytes only. No durable store is opened,
// no semantics are supplied, and no retained source is embedded in this test.
// Source-bearing output is limited to a NEW file inside a verified private dir.
func TestPacketReadablePrivateOffline(t *testing.T) {
	path := os.Getenv("LSP_TRACE_PACKET_VIEW_OFFLINE_INPUT")
	pin := os.Getenv("LSP_TRACE_PACKET_VIEW_OFFLINE_SHA256")
	evidence := os.Getenv("LSP_TRACE_PACKET_VIEW_OFFLINE_EVIDENCE")
	if path == "" || pin == "" || evidence == "" {
		t.Skip("explicit offline input, hash and private evidence directory required")
	}
	if !filepath.IsAbs(path) || !filepath.IsAbs(evidence) {
		t.Fatal("absolute offline paths required")
	}
	canonical, e := filepath.EvalSymlinks(evidence)
	if e != nil || canonical != evidence {
		t.Fatal("canonical evidence directory required")
	}
	info, e := os.Stat(evidence)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		t.Fatal("private evidence directory required")
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal("offline input read failed")
	}
	fileBytes := len(raw)
	hash := func(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
	// CLI packet output has a framing LF; remove it ONLY when the supplied exact
	// native input hash proves the distinction. Never normalize retained bytes.
	if hash(raw) != pin && len(raw) > 0 && raw[len(raw)-1] == '\n' && hash(raw[:len(raw)-1]) == pin {
		raw = raw[:len(raw)-1]
	}
	if hash(raw) != pin {
		t.Fatal("offline input hash mismatch")
	}
	var pretty bytes.Buffer
	if e := json.Indent(&pretty, raw, "", "  "); e != nil {
		t.Fatal("offline input is not JSON")
	}
	view, e := censusPacketPresentation(context.Background(), raw)
	if e != nil {
		t.Fatal("offline rendering refused", e)
	}
	restored, e := censusRestorePacketPresentation(view)
	if e != nil || !bytes.Equal(restored, raw) {
		t.Fatal("offline exact reconstruction failed")
	}
	t.Logf("offline file_bytes=%d input_bytes=%d ordinary_indented_json_bytes=%d presentation_bytes=%d ratio=%.6f exact_roundtrip=true input_hash=%s", fileBytes, len(raw), pretty.Len(), len(view), float64(len(view))/float64(len(raw)), pin)
	if len(view) > 2*len(raw) {
		t.Fatal("offline presentation exceeds 2x input")
	}
	if !strings.HasPrefix(string(view), packetReadableGrammar) {
		t.Fatal("missing grammar")
	}
	// Exercise unchanged native transport over an in-memory accounted test reader,
	// NOT the live inventory or its backing files.
	f := packetViewFixture(raw)
	wire, e := censusPacketView(context.Background(), f, "run", "exact", pin, "-", 0, "text", "/offline/no-store-access")
	if e != nil {
		t.Fatal("offline page refused", e)
	}
	page := decodePacketViewTest(t, wire, "text")
	if page.Total != len(view) || page.Offset != 0 || page.Next != len(page.Content) || page.Content != string(view[:page.Next]) || f.submits != 0 {
		t.Fatal("offline first page mismatch")
	}
	sample := filepath.Join(evidence, "offline-first-page.private.log")
	out, e := os.OpenFile(sample, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal("new private sample file required")
	}
	_, writeErr := out.Write(wire)
	closeErr := out.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal("private sample write failed")
	}
	t.Logf("offline first_page_wire_bytes=%d first_page_next=%d presentation_total=%d first_page_sample=offline-first-page.private.log", len(wire), page.Next, page.Total)
	joined := []byte(page.Content)
	windows, maxWire := 1, len(wire)
	for len(page.NextOperation) > 0 {
		wire, e = censusPacketView(context.Background(), f, "run", "exact", pin, page.RepresentationSHA256, page.Next, "text", "/offline/no-store-access")
		if e != nil {
			t.Fatal("offline continuation refused", e)
		}
		page = decodePacketViewTest(t, wire, "text")
		if page.Offset != len(joined) {
			t.Fatal("offline continuation gap")
		}
		joined = append(joined, page.Content...)
		windows++
		maxWire = max(maxWire, len(wire))
	}
	if !bytes.Equal(joined, view) || f.submits != 0 {
		t.Fatal("offline complete delivery differs")
	}
	t.Logf("offline complete_windows=%d max_wire_bytes=%d exact_concatenation=true fake_accounted_reads=%d submits=%d", windows, maxWire, f.calls, f.submits)
	metrics, e := json.Marshal(map[string]any{"input_bytes": len(raw), "presentation_bytes": len(view), "windows": windows, "max_wire_bytes": maxWire, "exact_roundtrip": true, "exact_concatenation": true, "input_sha256": pin})
	if e != nil {
		t.Fatal(e)
	}
	metricFile, e := os.OpenFile(filepath.Join(evidence, "offline-metrics.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal("new private metrics file required")
	}
	_, writeErr = metricFile.Write(append(metrics, '\n'))
	closeErr = metricFile.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal("private metrics write failed")
	}
}
