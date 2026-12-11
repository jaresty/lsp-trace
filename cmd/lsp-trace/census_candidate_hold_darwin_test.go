//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	ai "lsp-trace/internal/applicationinventory"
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

func candidateFixtureCount() int {
	if os.Getenv("CENSUS_TEST_35") == "1" {
		return 35
	}
	return 19
}
func TestAbandonPaidCandidateClaim(t *testing.T) {
	dir := os.Getenv("TEST_CLAIM_ONLY_STORE")
	if dir == "" {
		t.Skip("fresh claim-only process")
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	child, e := r.OpenPrivateChild("durable", false)
	if e != nil {
		t.Fatal(e)
	}
	defer child.Close()
	s := ai.DurableStore{Root: r, Directory: dir}
	_, _, _, _, e = s.ClaimNextRange(context.Background(), os.Getenv("TEST_CLAIM_RUN"), os.Getenv("TEST_CLAIM_HEAD"), child)
	if e != nil {
		t.Fatal(e)
	}
}
func TestMiddleClaimDamage(t *testing.T) {
	for _, mode := range []string{"receipt", "drift", "abandon"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(candidateHoldFixture, "1")
			t.Setenv("CENSUS_TEST_35", "1")
			runMixedRelationshipFixture(t, "process")
		})
	}
}
func TestIndexedCandidateShutdownACK(t *testing.T) {
	for _, mode := range []string{"slow", "silent"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(candidateHoldFixture, "1")
			t.Setenv("CENSUS_TEST_35", "1")
			t.Setenv("CENSUS_TEST_B17", "1")
			runMixedRelationshipFixture(t, "process")
		})
	}
}

func TestThreeCandidateBatches(t *testing.T) {
	t.Setenv(candidateHoldFixture, "1")
	t.Setenv("CENSUS_TEST_35", "1")
	t.Setenv("CENSUS_TEST_B17", "1")
	runMixedRelationshipFixture(t, "process")
}
func TestMultiSuffixOriginals(t *testing.T) {
	t.Setenv(candidateHoldFixture, "1")
	t.Setenv("CENSUS_TEST_B17", "1")
	t.Setenv("CENSUS_TEST_B18", "1")
	runMixedRelationshipFixture(t, "process")
}
func TestConfirmedSuccessorBoundary(t *testing.T) {
	t.Setenv(candidateHoldFixture, "1")
	t.Setenv("CENSUS_TEST_B17", "1")
	runMixedRelationshipFixture(t, "process")
}
func TestSuccessorOriginalDamage(t *testing.T) {
	for _, mode := range []string{"missing", "tampered", "swapped", "pair-swap", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "pair-swap" || mode == "duplicate" {
				t.Setenv("CENSUS_TEST_B18", "1")
			}
			t.Setenv(candidateHoldFixture, "1")
			t.Setenv("CENSUS_TEST_B17", "1")
			runMixedRelationshipFixture(t, "process")
		})
	}
}
func TestBareFirstIntervalReceipt(t *testing.T) {
	t.Setenv(candidateHoldFixture, "1")
	runMixedRelationshipFixture(t, "process")
}
func TestCandidateSealTamperedSuffix(t *testing.T) {
	t.Setenv(candidateHoldFixture, "1")
	runMixedRelationshipFixture(t, "process")
}
func TestBareCandidatePrefixHold(t *testing.T) {
	t.Setenv(candidateHoldFixture, "1")
	runMixedRelationshipFixture(t, "process")
}
func verifyCandidateHold(t *testing.T, home, logDir, starts, ws string, raw []byte, runErr error, diag string, env []string) {
	t.Helper()
	var issued struct {
		Head       string
		Operations map[string][]string
	}
	if runErr != nil || json.Unmarshal(raw, &issued) != nil || len(issued.Operations["next-range"]) != 8 {
		t.Fatalf("creator handoff: %v %s %s", runErr, raw, diag)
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
	if hash(obs) != h.Observation || json.Unmarshal(obs, &o) != nil || o.Completion != h.Completion || o.Candidates == nil || len(o.Candidates.Rows) != candidateFixtureCount() {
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
		if g.Schema != "lsp-trace.partition-range-grant.v3" || !first.Valid() || !next.Valid() || first.Requests+next.Requests != is.NewInventoryNativeProfileV1().Limits.Requests || h.Runtime.Requests >= first.Requests {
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
	ackCase := strings.HasPrefix(t.Name(), "TestIndexedCandidateShutdownACK/")
	timeout := 10 * time.Second
	if ackCase {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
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
		if k != "status" && k != "next-range" {
			t.Fatal("unexpected advertised activity", k)
		}
	}
	if view.Head != issued.Head || view.Status != "READY_NEXT_RANGE" || fmt.Sprint(view.Operations["next-range"]) != fmt.Sprint(issued.Operations["next-range"]) {
		t.Fatal("missing outer head", string(status))
	}
	t.Logf("fresh status (no execution): %s head=%s", view.Status, view.Head)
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
	t.Logf("one source, %d frozen rows; 16 prepares (1 confirmed, 15 NO_ITEM)", len(o.Candidates.Rows))
	invoke := func(head string) ([]byte, error) {
		args := append([]string(nil), issued.Operations["next-range"][1:]...)
		args[4] = head
		c := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, args...)...)
		c.Env = env
		return c.CombinedOutput()
	}
	if _, e := invoke("sha256:" + strings.Repeat("0", 64)); e == nil {
		t.Fatal("accepted stale")
	}
	afterStale, err := os.ReadDir(logDir)
	if err != nil || len(afterStale) != 1 || !bytes.Equal(b, read(cursor)) {
		t.Fatal("stale invocation changed prefix or started peer")
	}
	t.Log("stale: refused before startup")
	if t.Name() == "TestBareCandidatePrefixHold" {
		p := filepath.Join(ws, "member00.go")
		if e := os.WriteFile(p, append(read(p), '\n'), 0600); e != nil {
			t.Fatal(e)
		}
	}
	mode := filepath.Base(t.Name())
	if ackCase {
		if err := os.WriteFile(logDir+".ack-mode", []byte(mode), 0600); err != nil {
			t.Fatal(err)
		}
		if mode == "silent" {
			time.Sleep(time.Until(time.Unix(0, h.Deadline).Add(-2400 * time.Millisecond)))
		}
	}
	result, err := invoke(issued.Head)
	if ackCase {
		if e := os.Remove(logDir + ".ack-mode"); e != nil {
			t.Fatal(e)
		}
		var shutdown int64
		if _, e := fmt.Sscan(string(read(logDir+".shutdown")), &shutdown); e != nil {
			t.Fatal(e)
		}
		if mode == "silent" {
			var refused struct{ Status string }
			if err == nil || json.Unmarshal(result, &refused) != nil || refused.Status != "SUCCESSOR_SPENT" {
				t.Fatalf("silent B did not refuse: %s %v", result, err)
			}
			residual := time.Duration(h.Deadline - shutdown)
			elapsed := time.Since(time.Unix(0, shutdown))
			if residual <= 0 || residual >= 3*time.Second || elapsed < residual/2-50*time.Millisecond || elapsed >= residual {
				t.Fatalf("silent ACK wait: residual=%v elapsed=%v", residual, elapsed)
			}
			var spent struct {
				Phase, CandidateReceipt string
				CandidateOffset, Spent  uint64
				Charged                 [14]uint64
			}
			if json.Unmarshal(read(cursor), &spent) != nil || spent.Phase != "CANDIDATE_SUCCESSOR_SPENT" || spent.CandidateReceipt != "" || spent.CandidateOffset != 0 || spent.Spent != 1 || spent.Charged != s.Charged {
				t.Fatalf("silent B changed checkpoint: %+v", spent)
			}
			if paths, e := filepath.Glob(filepath.Join(filepath.Dir(cursor), "candidate-suffix-*.json")); e != nil || len(paths) != 0 {
				t.Fatalf("unexpected suffix receipts: %v %v", paths, e)
			}
			if _, e := invoke(issued.Head); e == nil {
				t.Fatal("silent B replayed")
			}
			if peers, e := os.ReadDir(starts); e != nil || len(peers) != 2 {
				t.Fatalf("silent B peer starts %v %v", peers, e)
			}
			t.Logf("silent B spent without receipt; replay refused; original residual=%v elapsed=%v", residual, elapsed)
			return
		}
		if err != nil {
			t.Fatalf("slow matching B ACK refused: %v %s", err, result)
		}
	}
	t.Logf("fresh B: %s err=%v", result, err)
	logs2, _ := os.ReadDir(logDir)
	if t.Name() == "TestBareCandidatePrefixHold" {
		if err == nil {
			t.Fatal("accepted drift")
		}
	} else {
		if (err != nil && t.Name() != "TestThreeCandidateBatches") || len(logs2) != 2 {
			t.Fatal("successor", err, len(logs2), string(result))
		}
	}
	var lines []uint32
	for _, file := range logs2 {
		if file.Name() == logs[0].Name() {
			continue
		}
		var qs []peerRequest
		journal := read(filepath.Join(logDir, file.Name()))
		t.Logf("successor peer journal %s", journal)
		if json.Unmarshal(journal, &qs) != nil {
			t.Fatal("B journal")
		}
		traversal := map[string]int{}
		for _, q := range qs {
			if strings.HasPrefix(q.Method, "callHierarchy/") || q.Method == "textDocument/references" || q.Method == "textDocument/definition" {
				traversal[q.Method]++
			}
			if q.Method == "textDocument/prepareCallHierarchy" {
				var p lsp.PrepareCallHierarchyParams
				if json.Unmarshal(q.Params, &p) != nil {
					t.Fatal("prepare params")
				}
				lines = append(lines, p.Position.Line)
			}
		}
		t.Logf("B traversal requests (not root prepares): %v", traversal)
	}
	t.Log("B prepare lines", lines)
	if t.Name() == "TestBareCandidatePrefixHold" && len(lines) != 0 || candidateFixtureCount() == 19 && t.Name() != "TestBareCandidatePrefixHold" && fmt.Sprint(lines) != "[17 18 19]" {
		t.Fatal("wrong B prepares", lines)
	}
	var final struct {
		Phase, CandidateReceipt string
		CandidateOffset, Spent  uint64
		Charged                 [14]uint64
	}
	if json.Unmarshal(read(cursor), &final) != nil || final.Charged != s.Charged || final.Spent != 1 {
		t.Fatal("outer allocation changed")
	}
	if t.Name() == "TestBareFirstIntervalReceipt" && (final.Phase != "CANDIDATE_SUFFIX_CHECKED" || final.CandidateOffset != 19 || len(final.CandidateReceipt) != 64) {
		t.Fatal("missing completed suffix", final)
	}
	if t.Name() == "TestBareCandidatePrefixHold" && final.Phase != "CANDIDATE_SUCCESSOR_SPENT" {
		t.Fatal("unexpected drift checkpoint", final)
	}
	t.Log("final cursor", final.Phase, "receipt", final.CandidateReceipt)
	if _, e := invoke(issued.Head); e == nil {
		t.Fatal("replayed")
	}
	logs3, _ := os.ReadDir(logDir)
	if len(logs3) != len(logs2) {
		t.Fatal("replay started peer")
	}
	t.Log("replay: refused without new peer")
	if candidateFixtureCount() == 35 {
		if final.Phase != "CANDIDATE_BATCH_CHECKED" || final.CandidateOffset != 32 || fmt.Sprint(lines) != "[17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32]" {
			t.Fatal("wrong middle checkpoint", final, lines)
		}
		var receipt struct {
			Start     int
			Rows      []pa.Candidate
			Remaining *sessionruntime.PrivateDiscoveryLimits
		}
		if json.Unmarshal(read(filepath.Join(filepath.Dir(cursor), "candidate-suffix-"+final.CandidateReceipt+".json")), &receipt) != nil || receipt.Start != 16 || len(receipt.Rows) != 16 || receipt.Remaining == nil || !receipt.Remaining.Valid() {
			t.Fatal("missing paid middle receipt")
		}
		var next struct {
			Head       string
			Operations map[string][]string
		}
		if json.Unmarshal(result, &next) != nil || len(next.Operations["next-range"]) != 8 {
			t.Fatalf("C unadvertised: %s", result)
		}
		damage := strings.HasPrefix(t.Name(), "TestMiddleClaimDamage/")
		if damage && filepath.Base(t.Name()) == "abandon" {
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestAbandonPaidCandidateClaim$")
			cmd.Env = append(env, "TEST_CLAIM_ONLY_STORE="+start.StatusOperation[6], "TEST_CLAIM_RUN="+s.Run, "TEST_CLAIM_HEAD="+next.Head)
			if raw, e := cmd.CombinedOutput(); e != nil {
				t.Fatal(e, string(raw))
			}
		} else if damage {
			path := filepath.Join(filepath.Dir(cursor), "candidate-suffix-"+final.CandidateReceipt+".json")
			if filepath.Base(t.Name()) == "drift" {
				path = filepath.Join(ws, "member00.go")
			}
			if e := os.WriteFile(path, append(read(path), 32), 0600); e != nil {
				t.Fatal(e)
			}
		}
		raw, e := invoke(next.Head)
		peers, _ := os.ReadDir(logDir)
		t.Logf("fresh C peers=%d reply=%s", len(peers), raw)
		if damage {
			if e == nil {
				t.Fatal("accepted damaged middle claim")
			}
			if _, re := invoke(next.Head); re == nil {
				t.Fatal("damaged claim replayed")
			}
			again, _ := os.ReadDir(logDir)
			if len(again) != len(peers) {
				t.Fatal("extra peer after replay")
			}
			return
		}
		if e != nil || len(peers) != 3 {
			t.Fatal("C execution", e)
		}
		var cLines []uint32
		for _, p := range peers {
			if p.Name() == logs2[0].Name() || p.Name() == logs2[1].Name() {
				continue
			}
			var qs []peerRequest
			if json.Unmarshal(read(filepath.Join(logDir, p.Name())), &qs) != nil {
				t.Fatal("C journal")
			}
			for _, q := range qs {
				if q.Method == "textDocument/prepareCallHierarchy" {
					var arg lsp.PrepareCallHierarchyParams
					if json.Unmarshal(q.Params, &arg) != nil {
						t.Fatal("invalid C prepare")
					}
					cLines = append(cLines, arg.Position.Line)
				}
			}
		}
		t.Log("C prepares", cLines)
		if fmt.Sprint(cLines) != "[33 34 35]" {
			t.Fatal("wrong C prepares")
		}
		if _, e := invoke(next.Head); e == nil {
			t.Fatal("C claim replayed")
		}
		if ackCase {
			if peers, err := os.ReadDir(starts); err != nil || len(peers) != 3 {
				t.Fatalf("expected exactly A, B and C peer starts: %v %v", peers, err)
			}
		}
	}
	if t.Name() != "TestBareCandidatePrefixHold" {
		fresh := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, start.StatusOperation[1:]...)...)
		fresh.Env = env
		v, err := fresh.Output()
		var st struct {
			Status, Head, TaskID string
			Operations           map[string][]string
			Enumeration          struct{ InventoryPublished bool }
		}
		if err != nil || json.Unmarshal(v, &st) != nil || st.Head == issued.Head || st.TaskID != "" || st.Enumeration.InventoryPublished || len(st.Operations) != 2 || st.Operations["status"] == nil || st.Status != "READY_CANDIDATE_SEAL" || len(st.Operations["seal"]) != 8 {
			t.Fatal("unexpected post-suffix publication or operation", string(v), err)
		}
		if t.Name() == "TestCandidateSealTamperedSuffix" {
			f := filepath.Join(filepath.Dir(cursor), "candidate-suffix-"+final.CandidateReceipt+".json")
			data := read(f)
			data[0] ^= 1
			if e := os.WriteFile(f, data, 0600); e != nil {
				t.Fatal(e)
			}
		}
		if strings.HasPrefix(t.Name(), "TestSuccessorOriginalDamage/") {
			var rec struct {
				Original  publication.StoredObject
				Originals []publication.StoredObject
			}
			if json.Unmarshal(read(filepath.Join(filepath.Dir(cursor), "candidate-suffix-"+final.CandidateReceipt+".json")), &rec) != nil {
				t.Fatal("missing original ref")
			}
			multi := os.Getenv("CENSUS_TEST_B18") == "1"
			if multi {
				if len(rec.Originals) != 2 || rec.Originals[0] == rec.Originals[1] {
					t.Fatal("missing distinct originals")
				}
				rec.Original = rec.Originals[0]
			}
			if !rec.Original.Valid() {
				t.Fatal("invalid original")
			}
			p := filepath.Join(filepath.Dir(capPath), "inventory-preparation-source-"+rec.Original.ID+".json")
			switch filepath.Base(t.Name()) {
			case "pair-swap", "duplicate":
				q := filepath.Join(filepath.Dir(capPath), "inventory-preparation-source-"+rec.Originals[1].ID+".json")
				a, b := read(p), read(q)
				err = os.WriteFile(p, b, 0600)
				if err == nil && filepath.Base(t.Name()) == "pair-swap" {
					err = os.WriteFile(q, a, 0600)
				}
			case "missing":
				err = os.Remove(p)
			case "tampered":
				b := read(p)
				b[0] ^= 1
				err = os.WriteFile(p, b, 0600)
			case "swapped":
				err = os.WriteFile(p, original, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		seal := exec.CommandContext(ctx, exe, "-test.run=^TestFirstDescribeProcess$", "--", "census", "durable", "seal", s.Run, st.Head, "--store", start.StatusOperation[6])
		seal.Env = env
		out, err := seal.CombinedOutput()
		if strings.HasPrefix(t.Name(), "TestSuccessorOriginalDamage/") {
			var failure struct{ Status string }
			if err == nil || json.Unmarshal(out, &failure) != nil || failure.Status != "REFUSED_OR_UNCERTAIN" {
				t.Fatal("accepted damaged B original", err, string(out))
			}
			return
		}
		if t.Name() == "TestConfirmedSuccessorBoundary" {
			var suffix struct {
				Rows     []pa.Candidate
				Original publication.StoredObject
			}
			if json.Unmarshal(read(filepath.Join(filepath.Dir(cursor), "candidate-suffix-"+final.CandidateReceipt+".json")), &suffix) != nil || len(suffix.Rows) != 3 || suffix.Rows[0].Name != "B17" || suffix.Rows[0].Outcome != "CONFIRMED" || suffix.Rows[1].Reason != "NO_ITEM" || suffix.Rows[2].Reason != "NO_ITEM" {
				t.Fatal("missing authenticated B17 row", suffix)
			}
			if !suffix.Original.Valid() {
				t.Fatal("missing B source reference")
			}
			orig := read(filepath.Join(filepath.Dir(capPath), "inventory-preparation-source-"+suffix.Original.ID+".json"))
			var bOriginal struct {
				Lead, RequestID string
				Unit            struct{ Body, ID string }
				Trace           json.RawMessage
			}
			if hash(orig) != "sha256:"+suffix.Original.ID || json.Unmarshal(orig, &bOriginal) != nil || bOriginal.Unit.Body != "func B17() {}" || bOriginal.Unit.ID != hash(bOriginal.Trace) || bOriginal.RequestID == "" || bOriginal.Lead == slot.Lead {
				t.Fatal("wrong B original", string(orig))
			}
			t.Logf("B17 retained original=%s lead=%s body=%q", suffix.Original.ID, bOriginal.Lead, bOriginal.Unit.Body)
			if dest := os.Getenv("CENSUS_STRICT_EXPORT_ARTIFACTS"); dest != "" {
				if e := os.WriteFile(filepath.Join(dest, "b17-"+suffix.Original.ID+".json"), orig, 0600); e != nil {
					t.Fatal(e)
				}
			}
			peers, e := os.ReadDir(logDir)
			if ctx.Err() != nil || e != nil || len(peers) != 2 || fmt.Sprint(lines) != "[17 18 19]" || final.Phase != "CANDIDATE_SUFFIX_CHECKED" || final.CandidateOffset != 19 || suffix.Rows[0].Selection != o.Candidates.Rows[16].Selection || suffix.Rows[0].SourceDigest != source {
				t.Fatal("unqualified seal or unbound suffix", err, string(out), lines)
			}
			t.Log("B original bound before seal")
		}
		if t.Name() == "TestCandidateSealTamperedSuffix" {
			if err == nil || ctx.Err() != nil {
				t.Fatal("accepted tampered receipt", err)
			}
			t.Log("tampered suffix refused before controller")
			return
		}
		if err != nil {
			t.Fatal("seal failed", err, string(out))
		}
		var first struct{ Phase, Status, RunID string }
		if json.Unmarshal(out, &first) != nil || first.Phase != "Describe" || first.Status != "PENDING" {
			t.Fatal("missing Describe", string(out))
		}
		t.Log("fresh range seal issued grounded Describe")
		dest := t.ArtifactDir()
		if base := os.Getenv("CENSUS_STRICT_EXPORT_ARTIFACTS"); base != "" {
			dest, err = os.MkdirTemp(base, "candidate-inventory-")
			if err != nil {
				t.Fatal(err)
			}
		}
		driver := func(args []string, in []byte) ([]byte, error) {
			cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, args[1:]...)...)
			cmd.Env = env
			cmd.Stdin = bytes.NewReader(in)
			var diag bytes.Buffer
			cmd.Stderr = &diag
			raw, e := cmd.Output()
			if diag.Len() > 0 {
				t.Logf("semantic child diagnostic: %s", diag.Bytes())
			}
			return raw, e
		}
		if _, e := driver([]string{"lsp-trace", "census", "durable", "seal", s.Run, st.Head, "--store", start.StatusOperation[6]}, nil); e == nil {
			t.Fatal("replayed seal")
		}
		verifyScopedRanges(t, home, ws, map[string]string{"member00.go": string(read(filepath.Join(ws, "member00.go")))}, nil, out, "candidate-export", advertisedExportRun{start.StatusOperation[6], dest, driver})
		files, e := os.ReadDir(logDir)
		if e != nil || len(files) != (candidateFixtureCount()+15)/16 {
			t.Fatal("unexpected third peer", e)
		}
		var inv struct{ PartitionAccounting pa.Coverage }
		if json.Unmarshal(read(filepath.Join(dest, "inventory.json")), &inv) != nil || len(inv.PartitionAccounting.Ranges) != 1 {
			t.Fatal("missing range")
		}
		vrows := inv.PartitionAccounting.Ranges[0].Candidates
		if vrows == nil || vrows.Partial || len(vrows.Rows) != candidateFixtureCount() {
			t.Fatal("wrong denominator")
		}
		for i, row := range vrows.Rows {
			confirmed := i == 0 || i == 17 && os.Getenv("CENSUS_TEST_B18") == "1" || i == 16 && os.Getenv("CENSUS_TEST_B17") == "1"
			if row.Selection.Start.Line != uint32(i+1) || confirmed && (row.Outcome != "CONFIRMED" || row.Evidence == "") || !confirmed && (row.Outcome != "QUERIED_NOT_CONFIRMED" || row.Reason != "NO_ITEM" || row.Evidence != "") {
				t.Fatal("incorrect portable row", i, row)
			}
		}
		if os.Getenv("CENSUS_TEST_B17") == "1" && vrows.Rows[0].Evidence == vrows.Rows[16].Evidence {
			t.Fatal("roots share evidence")
		}
		if os.Getenv("CENSUS_TEST_B18") == "1" {
			if vrows.Rows[17].Evidence == vrows.Rows[16].Evidence || vrows.Rows[17].Evidence == vrows.Rows[0].Evidence {
				t.Fatal("suffix shares evidence")
			}
		}
		t.Logf("standalone %d verified rows / %d peers; %s", len(vrows.Rows), len(files), dest)
	}
}
