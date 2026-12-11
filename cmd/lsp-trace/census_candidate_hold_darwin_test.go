//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const candidateHoldFixture = "CENSUS_TEST_SINGLE_CANDIDATE_HOLD"

func TestBareFirstIntervalReceipt(t *testing.T) {
	t.Setenv(candidateHoldFixture, "1")
	runMixedRelationshipFixture(t, "process")
}
func TestBareCandidatePrefixHold(t *testing.T) {
	t.Setenv(candidateHoldFixture, "1")
	runMixedRelationshipFixture(t, "process")
}
func verifyCandidateHold(t *testing.T, home, logDir, ws string, raw []byte, runErr error, diag string) {
	t.Helper()
	if runErr == nil || len(raw) != 0 {
		t.Fatalf("creator advertised a successor: err=%v", runErr)
	}
	if !strings.Contains(diag, `"Reason":"SINGLE_WINDOW_GRANT_SPENT"`) {
		t.Fatal("missing committed hold diagnostic", diag)
	}
	t.Logf("creator refusal: %s", diag)
	var cursor string
	err := filepath.WalkDir(home, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if strings.HasPrefix(d.Name(), "inventory-folder-cursor-v2-") && strings.HasSuffix(path, ".json") {
			if cursor != "" {
				return fmt.Errorf("two cursors")
			}
			cursor = path
		}
		return nil
	})
	if err != nil || cursor == "" {
		t.Fatal("missing cursor", err)
	}
	read := func(path string) []byte {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	hash := func(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
	var s struct {
		Phase, Run         string
		Next, Spent, Limit uint64
		Charged, Ceiling   [14]uint64
		CandidateHold      struct {
			Observation, Grant, Completion string
			Deadline                       int64
			Runtime                        sessionruntime.PrivateDiscoveryLimits
			Capture                        is.RangeCapture
		}
	}
	b := read(cursor)
	if json.Unmarshal(b, &s) != nil || s.Phase != "CANDIDATE_HELD" || s.Next != 0 || s.Spent != 1 || s.Limit != 1 || s.Charged != is.NewInventoryNativeProfileV1().Allocation || s.Charged != s.Ceiling {
		t.Fatalf("not an open prepaid prefix: %s", b)
	}
	if t.Name() == "TestBareFirstIntervalReceipt" {
		var bound struct {
			CandidateHold struct {
				AdmittedHead, Order string
				CheckedEnd, Count   int
			}
		}
		if err := json.Unmarshal(b, &bound); err != nil {
			t.Fatal(err)
		}
		v := bound.CandidateHold
		if len(v.AdmittedHead) != 71 || len(v.Order) != 71 || v.CheckedEnd != 16 || v.Count != 19 {
			t.Fatalf("missing pre-prepare interval receipt: %+v", v)
		}
		t.Logf("predecessor=%s order=%s admitted=[0,%d) count=%d", v.AdmittedHead, v.Order, v.CheckedEnd, v.Count)
	}
	h := s.CandidateHold
	if !h.Runtime.Valid() || h.Runtime.Requests >= is.NewInventoryNativeProfileV1().Limits.Requests || !h.Capture.Ref.Valid() || h.Capture.InlineEmpty || h.Capture.Observation != h.Observation {
		t.Fatal("missing mixed original or runtime balance", h)
	}
	dir := filepath.Join(filepath.Dir(cursor), "partition-"+s.Run+"-000000")
	obs := read(filepath.Join(dir, "observation.json"))
	var o struct {
		Completion string
		Candidates *pa.CandidateCoverage
	}
	if hash(obs) != h.Observation || json.Unmarshal(obs, &o) != nil || o.Completion != h.Completion || o.Candidates == nil || len(o.Candidates.Rows) != 19 {
		t.Fatal("unbound candidate receipt")
	}
	source := sha256.Sum256(read(filepath.Join(ws, "member00.go")))
	for i, r := range o.Candidates.Rows {
		if r.SourceDigest != source || r.Selection.Start.Line != uint32(i+1) || i == 0 && r.Outcome != "CONFIRMED" || i >= 1 && i < 16 && r.Reason != "NO_ITEM" || i >= 16 && r.Reason != "CANDIDATE_LIMIT" {
			t.Fatal("wrong frozen row", i, r)
		}
	}
	var receipt struct {
		Observation, Members string
		Slots                []struct {
			Lead, Unavailable string
			Source            publication.StoredObject
		}
	}
	var capPath string
	err = filepath.WalkDir(home, func(path string, d fs.DirEntry, e error) error {
		if e == nil && d.Name() == "folder-range-receipt-"+h.Capture.Ref.ID+".json" {
			capPath = path
		}
		return e
	})
	if err != nil || capPath == "" {
		t.Fatal("missing captured manifest", err)
	}
	cb := read(capPath)
	if len(cb) != h.Capture.Ref.Bytes || hash(cb) != "sha256:"+h.Capture.Ref.ID || json.Unmarshal(cb, &receipt) != nil || receipt.Observation != h.Observation || receipt.Members != h.Capture.Members || len(receipt.Slots) != 1 || receipt.Slots[0].Unavailable != "" || !receipt.Slots[0].Source.Valid() {
		t.Fatal("invalid original reference chain")
	}
	slot := receipt.Slots[0]
	original := read(filepath.Join(filepath.Dir(capPath), "inventory-preparation-source-"+slot.Source.ID+".json"))
	var staged struct {
		Run, Lead, RequestID string
		Unit                 struct{ ID, Body string }
		Trace                json.RawMessage
	}
	if hash(original) != "sha256:"+slot.Source.ID || len(original) != slot.Source.Bytes || json.Unmarshal(original, &staged) != nil || staged.Run != s.Run || staged.Lead != slot.Lead || staged.RequestID == "" || hash(staged.Trace) != staged.Unit.ID || !strings.Contains(staged.Unit.Body, "LocalRun") {
		t.Fatal("original typed trace/source/request missing")
	}
	grantOK := false
	err = filepath.WalkDir(dir, func(path string, v fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if v.IsDir() {
			return nil
		}
		vraw := read(path)
		if hash(vraw) != h.Grant {
			return nil
		}
		var g struct {
			Schema        string
			RuntimeShares struct {
				First, Successor sessionruntime.PrivateDiscoveryLimits
			}
			Authorization []byte
			Tranche       struct {
				WriteBytes uint64 `json:"write_bytes"`
			}
		}
		var a struct {
			MaxWindows uint64 `json:"max_windows"`
			Expires    int64  `json:"expires_unix_nano"`
			Ceiling    struct {
				WriteBytes uint64 `json:"write_bytes"`
			} `json:"currency_ceiling"`
		}
		if json.Unmarshal(vraw, &g) != nil || json.Unmarshal(g.Authorization, &a) != nil || a.MaxWindows != 1 || a.Expires != h.Deadline || g.Tranche.WriteBytes == 0 || a.Ceiling.WriteBytes != g.Tranche.WriteBytes {
			t.Fatal("bad grant", string(g.Authorization))
		}
		first, next := g.RuntimeShares.First, g.RuntimeShares.Successor
		if g.Schema != "lsp-trace.partition-range-grant.v2" || !first.Valid() || !next.Valid() || first.Requests+next.Requests != is.NewInventoryNativeProfileV1().Limits.Requests || h.Runtime.Requests >= first.Requests {
			t.Fatal("missing preissued disjoint runtime shares or A did not pay its requests", first, next, h.Runtime)
		}
		grantOK = true
		t.Logf("single window: write tranche=%d, original deadline=%d", g.Tranche.WriteBytes, h.Deadline)
		return nil
	})
	if err != nil || !grantOK {
		t.Fatal("missing original grant", h.Grant, err)
	}
	var start struct{ StatusOperation []string }
	if json.Unmarshal([]byte(strings.SplitN(diag, "\n", 2)[0]), &start) != nil || len(start.StatusOperation) != 7 {
		t.Fatal("missing status operation")
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, start.StatusOperation[1:]...)...)
	cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer", "PARTITION_COMMAND_PEER_LOG="+logDir)
	status, e := cmd.Output()
	if e != nil || !bytes.Equal(read(cursor), b) {
		t.Fatal("fresh status changed checkpoint or failed", e, string(status))
	}
	var view struct {
		Operations   map[string][]string
		Status, Head string
	}
	if json.Unmarshal(status, &view) != nil || view.Status == "" {
		t.Fatal("invalid fresh status", string(status))
	}
	for k := range view.Operations {
		if k != "status" {
			t.Fatal("unexpected advertised activity", k)
		}
	}
	if view.Head == "" {
		t.Fatal("missing outer head", string(status))
	}
	refuse := func(label, head string) {
		t.Helper()
		a := []string{"-test.run=^TestFirstDescribeProcess$", "--", "census", "durable", "next-range", s.Run, head, "--store", start.StatusOperation[6]}
		c := exec.CommandContext(ctx, exe, a...)
		c.Env = cmd.Env
		out, err := c.Output()
		if err == nil || ctx.Err() != nil || len(out) != 0 {
			t.Fatalf("%s unexpectedly advanced: %s %v", label, out, err)
		}
	}
	if t.Name() != "TestBareFirstIntervalReceipt" {
		refuse("held", view.Head)
		stale := view.Head[:len(view.Head)-1] + "0"
		if stale == view.Head {
			stale = view.Head[:len(view.Head)-1] + "1"
		}
		refuse("stale", stale)
		sourcePath := filepath.Join(ws, "member00.go")
		originalSource := read(sourcePath)
		if err = os.WriteFile(sourcePath, append(bytes.Clone(originalSource), '\n'), 0600); err != nil {
			t.Fatal(err)
		}
		refuse("changed source", view.Head)
		if err = os.WriteFile(sourcePath, originalSource, 0600); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, read(cursor)) {
			t.Fatal("refusal changed held cursor")
		}
		bad := bytes.Replace(b, []byte("CANDIDATE_HELD"), []byte("BATCH_READY"), 1)
		if err = os.WriteFile(cursor, bad, 0600); err != nil {
			t.Fatal(err)
		}
		refuse("tampered inner phase", view.Head)
		if !bytes.Equal(read(cursor), bad) {
			t.Fatal("tampered head advanced")
		}
		if err = os.WriteFile(cursor, b, 0600); err != nil {
			t.Fatal(err)
		}
		refuse("restored replay", view.Head)
		if !bytes.Equal(b, read(cursor)) {
			t.Fatal("replay changed head")
		}
		t.Logf("fresh status: %s; held/stale/source-drift/tampered/restored next-range refused", view.Status)
	} else {
		t.Logf("fresh status (no execution): %s head=%s", view.Status, view.Head)
	}
	logs, e := os.ReadDir(logDir)
	if e != nil || len(logs) != 1 {
		t.Fatal("expected one peer", logs, e)
	}
	var requests []peerRequest
	if json.Unmarshal(read(filepath.Join(logDir, logs[0].Name())), &requests) != nil {
		t.Fatal("bad peer journal")
	}
	if t.Name() == "TestBareFirstIntervalReceipt" {
		t.Logf("creator peer journal %s", read(filepath.Join(logDir, logs[0].Name())))
	}
	n := 0
	for _, q := range requests {
		if q.Method != "textDocument/prepareCallHierarchy" {
			continue
		}
		var p lsp.PrepareCallHierarchyParams
		n++
		if json.Unmarshal(q.Params, &p) != nil || p.Position.Line != uint32(n) || p.Position.Character != 5 {
			t.Fatal("unexpected prepare", n, p)
		}
	}
	if n != 16 {
		t.Fatal("expected 16 prepares", n)
	}
	t.Log("one source, 19 frozen rows, first 16 prepares; 1 confirmed, 15 NO_ITEM, 3 unqueried")
}
