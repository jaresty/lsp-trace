//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/scopejob"

	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Real command and starter, with PATH containing only the synthetic wire peer.
func TestIndexedStderrRefusal(t *testing.T) {
	for _, mode := range []string{"burst", "held", "no-ack", "partial-ack", "failed-exit", "paired", "acquisition-only"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("INDEXED_STDERR_FIXTURE", mode)
			t.Setenv(candidateHoldFixture, "1")
			t.Setenv("CENSUS_TEST_35", "1")
			t.Setenv("CENSUS_TEST_B17", "1")
			runMixedRelationshipFixture(t, "process")
		})
	}
}

func TestExplicit64PacketBareCommand(t *testing.T) {
	runMixedRelationshipFixture(t, "process-packets-capped")
}
func TestCorruptProposalView(t *testing.T) { runMixedRelationshipFixture(t, "process-corrupt-view") }
func TestSparse600InterruptedClaimStatus(t *testing.T) {
	t.Setenv(enumFixture, "sparse600")
	t.Setenv("PINNED_PREP_CONTROL", "interrupt-capture")
	runMixedRelationshipFixture(t, "process-sparse600")
}
func TestInterruptedCapturedPrefix(t *testing.T) {
	t.Setenv("PINNED_PREP_PATH", "range-capture")
	t.Setenv("PINNED_PREP_CONTROL", "interrupt-capture")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPreparationPacketRefusal(t *testing.T) {
	t.Setenv("PINNED_PREP_CONTROL", "packets")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPreparationBytesRefusal(t *testing.T) {
	t.Setenv("PINNED_PREP_CONTROL", "bytes")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPreparationSpentHandoff(t *testing.T) {
	t.Setenv("PINNED_PREP_CONTROL", "handoff")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPreparationSpentInput(t *testing.T) {
	t.Setenv("PINNED_PREP_CONTROL", "spent")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPinnedFirstDelivery35(t *testing.T) {
	t.Setenv("PINNED_PREP_PATH", "first-delivery")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPinnedPreparation35(t *testing.T) { runMixedRelationshipFixture(t, "process-prep35") }
func TestAllFolderPrepareFailures(t *testing.T) {
	for _, kind := range []string{"all", "disconnect"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv("CENSUS_TEST_PREPARE_SITE", kind)
			runMixedRelationshipFixture(t, "process-aggregate")
		})
	}
}
func TestPublishOutgoingReplyDisposition(t *testing.T) {
	for _, arm := range []string{"disconnect", "empty"} {
		t.Run(arm, func(t *testing.T) {
			t.Setenv("CENSUS_TEST_PREPARE_SITE", "single")
			t.Setenv("CENSUS_TEST_OUTGOING_DISPOSITION", arm)
			runMixedRelationshipFixture(t, "process-aggregate")
		})
	}
}

func TestPublishSinglePrepareGap(t *testing.T) {
	t.Setenv("CENSUS_TEST_PREPARE_SITE", "single")
	runMixedRelationshipFixture(t, "process-aggregate")
}

func TestFirstFailedPrepareSite(t *testing.T) {
	for _, kind := range []string{"standard", "custom", "stop-no-item", "stop-category"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv("CENSUS_TEST_PREPARE_SITE", kind)
			runMixedRelationshipFixture(t, "process-aggregate")
		})
	}
}
func checkFirstFailedPrepareSite(t *testing.T, kind, log, diagnostic string, next []string) {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	type params struct {
		TextDocument struct{ URI string }
		Position     struct{ Line, Character int }
	}
	var first, last params
	if len(lines) < 2 || json.Unmarshal(lines[0], &first) != nil || json.Unmarshal(lines[len(lines)-1], &last) != nil || first.TextDocument.URI == last.TextDocument.URI {
		t.Fatal("need distinct first and last failed requests")
	}
	diag := strings.Split(strings.TrimSpace(diagnostic), "\n")
	var r struct {
		RunID   string
		Refusal struct {
			Acquisition struct {
				First struct {
					Operation, Cause string
					Site             struct {
						Member          int `json:"member_one_based"`
						Line, Character int
						Code            *int
						Category        string
					}
				} `json:"first_rpc_failure"`
			}
		}
	}
	if json.Unmarshal([]byte(diag[len(diag)-1]), &r) != nil || r.RunID != next[4] || strings.Contains(diagnostic, "PRIVATE_TEST_ERROR_MARKER") {
		t.Fatal("invalid refusal or leaked error text")
	}
	failure := r.Refusal.Acquisition.First
	site := failure.Site
	if failure.Operation != "textDocument/prepareCallHierarchy" || failure.Cause != "RPC_SERVER_ERROR" || site.Line != first.Position.Line || site.Character != first.Position.Character {
		t.Fatal("wrong first RPC", failure)
	}
	if kind == "standard" && (site.Code == nil || *site.Code != -32602 || site.Category != "INVALID_PARAMS") || kind == "custom" && (site.Code != nil || site.Category != "OTHER") {
		t.Fatal("wrong code disclosure", site)
	}
	names, err := filepath.Glob(filepath.Join(next[7], "folder-frozen-"+strings.Repeat("?", 64)+".json"))
	if err != nil || len(names) != 1 {
		t.Fatal("missing manifest")
	}
	b, err := os.ReadFile(names[0])
	var m struct {
		Snapshot struct {
			Run   string
			Pages []struct {
				ID    string
				Bytes int
			}
		}
	}
	if err != nil || filepath.Base(names[0]) != fmt.Sprintf("folder-frozen-%x.json", sha256.Sum256(b)) || json.Unmarshal(b, &m) != nil || m.Snapshot.Run != r.RunID || len(m.Snapshot.Pages) < 2 {
		t.Fatal("unbound manifest")
	}
	ref := m.Snapshot.Pages[1]
	b, err = os.ReadFile(filepath.Join(next[7], "folder-frozen-page-"+ref.ID+".json"))
	var page struct {
		Ordinal int
		Members []struct{ File struct{ URI string } }
	}
	if err != nil || len(b) != ref.Bytes || fmt.Sprintf("%x", sha256.Sum256(b)) != ref.ID || json.Unmarshal(b, &page) != nil || page.Ordinal != 1 || site.Member < 1 || site.Member > len(page.Members) || page.Members[site.Member-1].File.URI != first.TextDocument.URI {
		t.Fatal("diagnostic does not identify first failed frozen member", site)
	}
}
func TestContinuationPeerCleanup(t *testing.T) {
	for _, arm := range []string{"intact", "held", "no-ack"} {
		t.Run(arm, func(t *testing.T) {
			t.Setenv("CENSUS_TEST_P1_CLEANUP", arm)
			runMixedRelationshipFixture(t, "process-aggregate")
		})
	}
}

func checkContinuationPeerCleanup(t *testing.T, arm string, next []string, peers int, reply []byte, runErr error, diagnostic string) {
	t.Helper()
	if peers != 2 {
		t.Fatalf("expected two peer starts, got %d", peers)
	}
	dir := filepath.Join(next[7], "durable")
	type ref struct {
		ID    string
		Bytes int
	}
	var prev ref
	for i := 0; i <= 1; i++ {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("folder-range-%s-%06d", next[4], i)))
		if i == 1 && arm != "intact" {
			if runErr == nil || len(reply) != 0 || !os.IsNotExist(err) || !strings.Contains(diagnostic, `"stage":"cleanup"`) {
				t.Fatalf("missing cleanup refusal or unexpected p1 record: %v %v %s", runErr, err, diagnostic)
			}
			return
		}
		var row struct {
			Run, Status       string
			Ordinal           int
			Previous, Receipt ref
		}
		if err != nil || json.Unmarshal(b, &row) != nil || row.Run != next[4] || row.Ordinal != i || row.Status != "CAPTURED" || row.Previous != prev || len(row.Receipt.ID) != 64 {
			t.Fatalf("invalid p%d receipt chain: %v", i, err)
		}
		body, err := os.ReadFile(filepath.Join(dir, "folder-range-receipt-"+row.Receipt.ID+".json"))
		if err != nil || len(body) != row.Receipt.Bytes || fmt.Sprintf("%x", sha256.Sum256(body)) != row.Receipt.ID {
			t.Fatalf("invalid p%d external receipt: %v", i, err)
		}
		prev = row.Receipt
	}
	var v struct{ Status string }
	if runErr != nil || json.Unmarshal(reply, &v) != nil || v.Status != "READY_NEXT_RANGE" {
		t.Fatalf("p1 did not advance: %v %s", runErr, diagnostic)
	}
}

func TestAggregateBareCommand(t *testing.T)     { runMixedRelationshipFixture(t, "process-aggregate") }
func TestAbove64PacketBareCommand(t *testing.T) { runMixedRelationshipFixture(t, "process-packets") }
func TestIntermediateCaptureTamper(t *testing.T) {
	t.Setenv("CENSUS_TEST_INTERMEDIATE_TAMPER", "receipt")
	runMixedRelationshipFixture(t, "process-sparse48")
}
func TestIntermediatePageTamper(t *testing.T) {
	t.Setenv("CENSUS_TEST_INTERMEDIATE_TAMPER", "page")
	runMixedRelationshipFixture(t, "process-sparse48")
}
func TestLargeOrderedBareDrift(t *testing.T) {
	t.Setenv("CENSUS_TEST_ORDERED_SCALE", "1")
	t.Setenv("CENSUS_TEST_ORDERED_DRIFT", "1")
	runMixedRelationshipFixture(t, "process-sparse48")
}
func TestDenseReferenceLauncherExport(t *testing.T) {
	t.Setenv("CENSUS_DENSE_REFERENCE_PEER", "1")
	t.Setenv(freshTerminalFixture, "1")
	if got := is.PreparedRouteThreshold(); got != 3 {
		t.Fatalf("expected four-range fixture threshold, got %d", got)
	}
	runMixedRelationshipFixture(t, "process-sparse48")
}
func TestPublic513Preparation(t *testing.T) {
	if os.Getenv("LSP_TRACE_TEST_513") == "" {
		t.Skip("opt-in strict 513-range preparation fixture")
	}
	t.Setenv("CENSUS_513", "yes")
	t.Setenv("CENSUS_TEST_ORDERED_SCALE", "1")
	runMixedRelationshipFixture(t, "process-sparse48")
}
func TestLargeOrderedBareCommand(t *testing.T) {
	t.Setenv("CENSUS_TEST_ORDERED_SCALE", "1")
	runMixedRelationshipFixture(t, "process-sparse48")
}
func TestEmptyTransferBareCommand(t *testing.T) { runMixedRelationshipFixture(t, "process-sparse48") }
func TestFifteenBareCommand(t *testing.T)       { runMixedRelationshipFixture(t, "process-fifteen") }
func TestBarePartitionExpired(t *testing.T) {
	if os.Getenv("CENSUS_TEST_REAL_JOB_EXPIRY") != "1" {
		t.Skip("requires the real 180-second job lifetime")
	}
	t.Setenv("CENSUS_TEST_BETWEEN_RANGES", "expired")
	runMixedRelationshipFixture(t, "process")
}
func TestBarePartitionKilledResume(t *testing.T) {
	t.Setenv("CENSUS_TEST_BETWEEN_RANGES", "kill")
	runMixedRelationshipFixture(t, "process")
}
func TestBarePartitionDrift(t *testing.T) {
	t.Setenv("CENSUS_TEST_BETWEEN_RANGES", "drift")
	runMixedRelationshipFixture(t, "process")
}
func TestBarePartitionMissingPrefix(t *testing.T) {
	t.Setenv("CENSUS_TEST_BETWEEN_RANGES", "missing")
	runMixedRelationshipFixture(t, "process")
}
func TestBarePartitionCorruptPrefix(t *testing.T) {
	t.Setenv("CENSUS_TEST_BETWEEN_RANGES", "corrupt")
	runMixedRelationshipFixture(t, "process")
}
func TestPartitionCandidateABC(t *testing.T) {
	for _, size := range []string{"one", "multi"} {
		t.Run(size, func(t *testing.T) {
			t.Setenv("CENSUS_TEST_CANDIDATE_ABC", "1")
			t.Setenv("CENSUS_TEST_ABC_SIZE", size)
			runMixedRelationshipFixture(t, "process")
		})
	}
}

// The driver and scripted peer are test processes; the census owner is not.
func TestOrdinaryDocumentReceipt(t *testing.T)      { ordinaryDocumentReceipt(t, false) }
func TestDenseOrdinaryDocumentReceipt(t *testing.T) { ordinaryDocumentReceipt(t, true) }

func ordinaryReceiptDriver(t *testing.T) bool {
	return t.Name() == "TestPagedDocumentReadiness" || t.Name() == "TestOrdinaryCompactSymbolReceipt" || t.Name() == "TestOrdinaryDocumentReceipt" || t.Name() == "TestDenseOrdinaryDocumentReceipt" || t.Name() == "TestOrdinaryBoundDefinitionPrepare"
}
func ordinaryDocumentReceipt(t *testing.T, dense bool) {
	t.Helper()
	binary := os.Getenv("CENSUS_TEST_ORDINARY_CLI")
	if binary == "" {
		t.Skip("requires separately built untagged cmd/lsp-trace")
	}
	info, err := buildinfo.ReadFile(binary)
	if !filepath.IsAbs(binary) || err != nil || info.Path != "lsp-trace/cmd/lsp-trace" {
		t.Fatalf("expected absolute production CLI path: %q (%v)", binary, err)
	}
	for _, setting := range info.Settings {
		if setting.Key == "-tags" && setting.Value != "" {
			t.Fatalf("expected untagged CLI, got %q", setting.Value)
		}
	}
	t.Setenv("CENSUS_TEST_RECEIPT_LARGE", "1")
	if dense {
		t.Setenv("CENSUS_TEST_CONFIRMED_100", "1")
		t.Setenv("CENSUS_TEST_RESPONSIVE_SLOW", "0")
	} else if os.Getenv(boundOrdinaryFixture) == "1" {
		t.Setenv("CENSUS_TEST_RESPONSIVE_SLOW", "0")
	} else if os.Getenv("PARTITION_GROUP_STALL_PREPARE") != "1" {
		t.Setenv("CENSUS_TEST_RESPONSIVE_SLOW", "1")
	}
	runPartitionGroupFixture(t)
}

func TestBarePartitionCommand(t *testing.T)       { runMixedRelationshipFixture(t, "process") }
func TestFourRootIncrementalCommand(t *testing.T) { runMixedRelationshipFixture(t, "process-four") }
func TestFourRootLimitDuringCompletion(t *testing.T) {
	runMixedRelationshipFixture(t, "process-limit-progress")
}
func TestFourRootCumulativeCommand(t *testing.T) { runMixedRelationshipFixture(t, "process-heavy") }
func TestFourRootSpentCommand(t *testing.T)      { runMixedRelationshipFixture(t, "process-spent") }
func TestFourRootFirstSealCappedCommand(t *testing.T) {
	t.Setenv("PINNED_SEAL_SHORT", "boundary")
	runMixedRelationshipFixture(t, "process-capped")
}
func TestFourRootSealCappedCommand(t *testing.T) {
	t.Setenv("PINNED_SEAL_SHORT", "1")
	runMixedRelationshipFixture(t, "process-capped")
}
func TestFourRootCappedCommand(t *testing.T) { runMixedRelationshipFixture(t, "process-capped") }

type peerRequest struct {
	Method, ID string
	Params     json.RawMessage
}

func TestPreparedDirectTwoRanges(t *testing.T) {
	t.Setenv(freshTerminalFixture, "1")
	if is.PreparedRouteThreshold() != 3 {
		t.Skip("requires lsp_trace_fast_terminal")
	}
	for _, mode := range []string{"success", "capture-fail", "cleanup-fail"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("CENSUS_TEST_DIRECT_TWO", mode)
			runMixedRelationshipFixture(t, "process-sparse48")
		})
	}
}

func TestPartitionCommandPeer(t *testing.T) {
	dir := os.Getenv("PARTITION_COMMAND_PEER_LOG")
	if dir == "" {
		t.Skip()
	}
	if os.Getenv("PINNED_PREP_CONTROL") == "interrupt-capture" {
		entries, e := os.ReadDir(dir)
		if e != nil {
			t.Fatal(e)
		}
		if len(entries) == 1 {
			if e = os.WriteFile(filepath.Join(dir, "second-range"), []byte("started"), 0600); e != nil {
				t.Fatal(e)
			}
			_, _ = io.Copy(io.Discard, os.Stdin)
			os.Exit(0)
		}
	}
	if marks := os.Getenv("PARTITION_PEER_START_LOG"); marks != "" {
		if e := os.WriteFile(filepath.Join(marks, fmt.Sprint(os.Getpid())), nil, 0600); e != nil {
			t.Fatal(e)
		}
		if os.Getenv("CENSUS_TEST_BETWEEN_RANGES") == "kill" {
			entries, e := os.ReadDir(marks)
			if e != nil {
				t.Fatal(e)
			}
			if len(entries) == 2 {
				_, _ = io.Copy(io.Discard, os.Stdin)
				os.Exit(0)
			}
		}
	}
	ws, e := os.Getwd()
	if e != nil {
		t.Fatal(e)
	}
	var issued []folderInventoryReply
	mode := os.Getenv("INDEXED_STDERR_FIXTURE")
	if mode == "burst" || mode == "normal" {
		n := 1
		if mode == "burst" {
			n = 65536
		}
		if wrote, err := os.Stderr.Write(make([]byte, n)); err != nil || wrote != n {
			os.Exit(2)
		}
	}
	wire := mixedRangeWire(t, ws, &issued, os.Getenv("PARTITION_PEER_DATA"))
	go func() {
		defer wire.Stdin().Close()
		// Only B has an ACK control file; A and C use the ordinary peer.
		control, _ := os.ReadFile(dir + ".ack-mode")
		if len(control) == 0 && mode != "failed-exit" {
			_, _ = io.Copy(wire.Stdin(), os.Stdin)
			return
		}
		r, w := lspwire.NewReader(os.Stdin, lspwire.DefaultLimits()), lspwire.NewWriter(wire.Stdin(), lspwire.DefaultLimits())
		for {
			m, err := r.Read()
			if err != nil {
				return
			}
			if m.Method == "shutdown" {
				if len(control) != 0 {
					if err := os.WriteFile(dir+".shutdown", []byte(strconv.FormatInt(time.Now().UnixNano(), 10)), 0600); err != nil {
						os.Exit(2)
					}
					switch string(control) {
					case "slow":
						time.Sleep(time.Second)
					case "silent":
						_, _ = io.Copy(io.Discard, os.Stdin)
						return
					default:
						os.Exit(2)
					}
					if w.Write(m) != nil {
						return
					}
					continue
				}
				if os.Stdin.Close() != nil {
					os.Exit(2)
				}
				_ = w.Write(m)
				return
			}
			if w.Write(m) != nil {
				return
			}
		}
	}()
	finished := make(chan struct{})
	go func() { io.Copy(os.Stdout, wire.Stdout()); close(finished) }()
	<-wire.done
	wire.output.Close()
	<-finished
	rows := make([]peerRequest, 0, len(issued))
	for _, q := range issued {
		rows = append(rows, peerRequest{q.method, q.id, q.params})
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, fmt.Sprint(os.Getpid())), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if os.Getenv("CENSUS_TEST_DIRECT_TWO") == "cleanup-fail" {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 2 {
			time.Sleep(5 * time.Second) // natural cleanup must not complete
		}
	}
	if mode == "held" || mode == "failed-exit" || mode == "paired" {
		time.Sleep(5 * time.Second)
	}
	if mode == "exit" {
		if _, err := os.Stderr.Write([]byte{0}); err != nil {
			os.Exit(2)
		}
	}
	os.Exit(0)
}
func verifyBareCommand(t *testing.T, ws, home, bin string, files map[string]string, mode string, observeCurrent ...func([]byte, error)) {
	t.Helper()
	freshTerminal := os.Getenv(freshTerminalFixture) == "1"
	if !freshTerminal && os.Getenv("CENSUS_513") != "" && os.Getenv("LSP_TRACE_513_FAULT") == "" && os.Getenv("LSP_TRACE_513_DRIFT") == "" && os.Getenv("CENSUS_TEST_DIRECT_TWO") == "" && os.Getenv("LSP_TRACE_513_PREVIOUS_CREATOR") == "" && os.Getenv("LSP_TRACE_513_PREPOLICY_CREATOR") == "" {
		base := os.Getenv("CENSUS_STRICT_EXPORT_ARTIFACTS")
		if info, err := os.Stat(base); !filepath.IsAbs(base) || err != nil || !info.IsDir() {
			t.Fatal("set CENSUS_STRICT_EXPORT_ARTIFACTS to an existing absolute artifact parent")
		}
	}
	expectedRanges := 513
	if freshTerminal {
		expectedRanges = 4
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	logDir := t.TempDir()
	failureLog := filepath.Join(t.TempDir(), "failed.jsonl")
	starts := t.TempDir()
	peer := filepath.Join(bin, "gopls")
	script := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run='^TestPartitionCommandPeer$'\n"
	if e = os.WriteFile(peer, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	if ordinaryReceiptDriver(t) || freshTerminal {
		// The untagged CLI requires an explicit trusted provider. Keep the
		// existing peer, receipt expectations and fault injection unchanged.
		cfg := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", cfg)
		dir := filepath.Join(cfg, "lsp-trace")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		names := []string{"PATH", "HOME", "TMPDIR", "PARTITION_COMMAND_PEER_LOG", "PARTITION_PEER_START_LOG", "PARTITION_PEER_DATA", "CENSUS_FIRST_DESCRIBE_CHILD", "CENSUS_TEST_SUPPLY_HASH_DIR"}
		if _, present := os.LookupEnv("GORACE"); present {
			names = append(names, "GORACE")
		}
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if strings.HasPrefix(key, "CENSUS_TEST_") || strings.HasPrefix(key, "PARTITION_GROUP_") {
				names = append(names, key)
			}
		}
		decl, err := json.Marshal(names)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(fmt.Sprintf("[profiles.fixture]\ncommand=%q\nlanguage_ids=[\"go\"]\nenv=%s\n", peer, decl)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	watchdog := 30 * time.Second
	if ordinaryReceiptDriver(t) {
		watchdog = 185 * time.Second
	}
	if os.Getenv("CENSUS_TEST_ORDERED_SCALE") == "1" {
		for i := 0; i < 52600; i++ {
			dir := filepath.Join(ws, fmt.Sprintf("tree-%03d", i/256))
			if i%256 == 0 {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("e%03d", i%256)), 0700); err != nil {
				t.Fatal(err)
			}
		}
		watchdog = 150 * time.Second
	}
	if mode == "process-sparse600" {
		watchdog = 200 * time.Second
	}
	if os.Getenv("CENSUS_TEST_BETWEEN_RANGES") == "expired" {
		watchdog = 195 * time.Second
	}
	if os.Getenv("CENSUS_TEST_LARGE_INTEGRITY") != "" {
		watchdog = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), watchdog)
	defer cancel()
	args := []string{"-test.run=^TestFirstDescribeProcess$", "--", "census"}
	if os.Getenv("CENSUS_TEST_EXPLICIT_TIMEOUT") == "1" {
		args = append(args, "--timeout", "45s")
	}

	if os.Getenv("CENSUS_513") != "" && os.Getenv("LSP_TRACE_513_FAULT") == "expired" && os.Getenv("LSP_TRACE_513_PREVIOUS_CREATOR") == "" && os.Getenv("LSP_TRACE_513_PREPOLICY_CREATOR") == "" {
		args = append(args, "--timeout", "45s")
	}
	if freshTerminal && os.Getenv(freshTerminalFault) == "explicit-expiry" {
		args = append(args, "--timeout", "45s")
	}
	creator := exe
	old := os.Getenv("LSP_TRACE_513_PREVIOUS_CREATOR")
	legacy := os.Getenv("CENSUS_513") != "" && os.Getenv("LSP_TRACE_513_PREPOLICY_CREATOR") != ""
	lifetime := os.Getenv("CENSUS_513") != "" && (old != "" || legacy)
	if lifetime && legacy {
		if old != "" {
			t.Fatal("ambiguous creator")
		}
		creator = os.Getenv("LSP_TRACE_513_PREPOLICY_CREATOR")
	} else if lifetime {
		creator = old
		args = append(args, "--acquisition-byte-limit", "67108864")
	}
	if mode == "process-capped" {
		args = append(args, "--completion-byte-limit", "10000000")
	}
	if mode == "process-limit-progress" {
		args = append(args, "--completion-byte-limit", "67108864")
	}
	if mode == "process-packets-capped" {
		args = append(args, "--completion-packet-limit", "64")
	}
	if mode == "process-prep35" {
		if os.Getenv("STREAM_CONTROL") == "cap" {
			args = append(args, "--completion-byte-limit", "565000000")
		}
		if os.Getenv("REVIEW_CONTROL") == "cap" {
			args = append(args, "--completion-byte-limit", "510000000")
		}
		switch os.Getenv("PINNED_PREP_CONTROL") {
		case "handoff":
			args = append(args, "--completion-packet-limit", "43")
		case "packets":
			args = append(args, "--completion-packet-limit", "8")
		case "bytes":
			args = append(args, "--completion-byte-limit", "106000000")
		}
	}
	ownerCommand := func(binary string, argv []string) *exec.Cmd {
		if ordinaryReceiptDriver(t) || (strings.HasPrefix(t.Name(), "TestIndexedStderrRefusal/") && os.Getenv("CENSUS_TEST_ORDINARY_CLI") != "") {
			return exec.CommandContext(ctx, os.Getenv("CENSUS_TEST_ORDINARY_CLI"), argv[2:]...)
		}
		return exec.CommandContext(ctx, binary, argv...)
	}
	cmd := ownerCommand(creator, append(args, ws))
	variant := "scoped"
	if mode != "process" {
		variant = ""
	}
	sources, _ := numberedFolder(mode)
	if sources > 0 {
		variant = strings.TrimPrefix(mode, "process-")
	}
	cmd.Env = append(os.Environ(), "PARTITION_COMMAND_PEER_LOG="+logDir, "PARTITION_PEER_START_LOG="+starts, "PARTITION_PEER_DATA="+variant, "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
	supplyDir := t.TempDir()
	seenPeer := map[string]bool{}
	scale := freshTerminal || os.Getenv("CENSUS_TEST_ORDERED_SCALE") == "1"
	if scale {
		cmd.Env = append(cmd.Env, "CENSUS_TEST_SUPPLY_HASH_DIR="+supplyDir)
	}
	checkSupply := func(ordinal int) {
		if !scale {
			return
		}
		logs, err := os.ReadDir(supplyDir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for name := range files {
			names = append(names, name)
		}
		slices.Sort(names)
		expected := names[ordinal*16 : min((ordinal+1)*16, len(names))]
		newLogs := 0
		for _, log := range logs {
			if seenPeer[log.Name()] {
				continue
			}
			seenPeer[log.Name()] = true
			newLogs++
			f, err := os.Open(filepath.Join(supplyDir, log.Name()))
			if err != nil {
				t.Fatal(err)
			}
			dec := json.NewDecoder(f)
			opened := map[string]bool{}
			for {
				var pair [2]string
				err = dec.Decode(&pair)
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				u, err := url.Parse(pair[0])
				if err != nil || u.Scheme != "file" {
					t.Fatal(pair)
				}
				name := filepath.Base(u.Path)
				if !slices.Contains(expected, name) || fmt.Sprintf("%x", sha256.Sum256([]byte(files[name]))) != pair[1] {
					t.Fatal("peer received wrong member/bytes", ordinal, pair, expected)
				}
				if !opened[name] && name != expected[len(opened)] {
					t.Fatal("noncanonical peer input order", ordinal, name, expected[len(opened)])
				}
				opened[name] = true
			}
			f.Close()
			if len(opened) != len(expected) {
				t.Fatal("incomplete peer range", ordinal, opened, expected)
			}
		}
		if newLogs != 1 {
			t.Fatal("missing distinct peer", ordinal, newLogs)
		}
	}
	var diag strings.Builder
	cmd.Stderr = &diag
	if t.Name() == "TestDenseReferenceLauncherExport" {
		cmd.Stderr = io.MultiWriter(&diag, os.Stderr)
	}
	if (mode == "process-prep35" || mode == "process-sparse600") && os.Getenv("PINNED_PREP_CONTROL") == "interrupt-capture" {
		initial, e := cmd.Output()
		var y struct{ Operations map[string][]string }
		if e != nil || json.Unmarshal(initial, &y) != nil || len(y.Operations["next-range"]) != 8 {
			t.Fatal("missing first capture continuation", e, string(initial))
		}
		adv := y.Operations["next-range"]
		env := cmd.Env
		cmd = exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, adv[1:]...)...)
		cmd.Env = env
		cmd.Stderr = &diag
		var output bytes.Buffer
		cmd.Stdout = &output
		if e := cmd.Start(); e != nil {
			t.Fatal(e)
		}
		for {
			if _, e := os.Stat(filepath.Join(logDir, "second-range")); e == nil {
				break
			}
			select {
			case <-ctx.Done():
				_ = cmd.Wait()
				t.Fatal("second range never started")
			case <-time.After(time.Millisecond * 10):
			}
		}
		if e = cmd.Process.Kill(); e != nil {
			t.Fatal(e)
		}
		e = cmd.Wait()
		x, ok := e.(*exec.ExitError)
		if !ok || x.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || output.Len() != 0 {
			t.Fatal("unexpected start result", e, output.String())
		}
		var own struct {
			RunID, Store    string
			StatusOperation []string
		}
		if e = json.NewDecoder(strings.NewReader(diag.String())).Decode(&own); e != nil {
			t.Fatal(e)
		}
		dir := filepath.Join(own.Store, "durable")
		first, e := os.ReadFile(filepath.Join(dir, "folder-range-"+own.RunID+"-000000"))
		var rec struct {
			Status string
			Used   uint64
		}
		if e != nil || json.Unmarshal(first, &rec) != nil || rec.Status != "CAPTURED" || rec.Used == 0 {
			t.Fatal("missing actual paid prefix", e)
		}
		for _, pattern := range []string{"folder-range-" + own.RunID + "-000001", "folder-range-seal-*", "inventory-run-*", "inventory-output-*"} {
			paths, e := filepath.Glob(filepath.Join(dir, pattern))
			if e != nil || len(paths) > 0 {
				t.Fatal("prefix exposed successor", paths, e)
			}
		}
		if mode == "process-sparse600" {
			if len(own.StatusOperation) != 7 || own.StatusOperation[0] != "lsp-trace" || own.StatusOperation[3] != "status" {
				t.Fatal("missing advertised status", own.StatusOperation)
			}
			status := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, own.StatusOperation[1:]...)...)
			status.Env = cmd.Env
			b, e := status.Output()
			if e != nil {
				t.Fatal("fresh advertised status", e)
			}
			var view struct {
				RunID, Status, Capability, TaskID string
				Operations                        map[string][]string
				Enumeration                       struct {
					Closed, InventoryPublished bool
					Counts                     struct{ Regular int }
				}
			}
			if json.Unmarshal(b, &view) != nil || view.RunID != own.RunID || view.Status != "PARTIAL_UNCERTAIN" || view.Capability != "SPENT_OR_IN_PROGRESS_NO_REPLAY" || view.TaskID != "" || !view.Enumeration.Closed || view.Enumeration.InventoryPublished || view.Enumeration.Counts.Regular != 600 || len(view.Operations) != 1 || !slices.Equal(view.Operations["status"], own.StatusOperation) {
				t.Fatal("unexpected authority after interrupted claim", string(b))
			}
			t.Log("600 regular files, range 0 CAPTURED, second peer started; fresh-process status-only, no task or published result")
		}
		return
	}
	invoke := func(c *exec.Cmd) ([]byte, error) {
		if os.Getenv("PARTITION_GROUP_INTERRUPT") != "1" {
			return c.Output()
		}
		var out bytes.Buffer
		c.Stdout = &out
		if err := c.Start(); err != nil {
			return nil, err
		}
		done := make(chan error, 1)
		go func() { done <- c.Wait() }()
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case err := <-done:
				return out.Bytes(), err
			case <-tick.C:
				samples, _ := os.ReadFile(logDir + ".heads")
				if bytes.Count(samples, []byte("\n")) == 16 {
					if err := c.Process.Kill(); err != nil {
						t.Fatal(err)
					}
					return nil, <-done
				}
			}
		}
	}
	startedTrial := time.Now()
	raw, e := invoke(cmd)
	// Current-route witnesses can inspect the real command result without inheriting
	// historical fixture expectations about intermediate continuation replies.
	if len(observeCurrent) == 1 {
		observeCurrent[0](raw, e)
		return
	}
	trialElapsed := time.Since(startedTrial)
	if ordinaryReceiptDriver(t) && e != nil && os.Getenv("PARTITION_GROUP_STALL_PREPARE") != "1" {
		if os.Getenv("CENSUS_TEST_RESPONSIVE_SLOW") == "1" {
			trace, err := os.ReadFile(logDir + ".wire")
			t.Logf("responsive peer trace (read=%v):\n%s", err, trace)
		}
		t.Fatalf("ordinary census begin: %v stdout=%s stderr=%s", e, raw, &diag)
	}
	if mode := os.Getenv("INDEXED_STDERR_FIXTURE"); mode == "paired" || mode == "acquisition-only" || mode == "held" {
		want := "succeeded"
		if mode != "held" {
			want = "failed"
		}
		if strings.Contains(diag.String(), "private-fixture-message") || e == nil || len(raw) != 0 {
			t.Fatalf("acquisition refusal: %s", diag.String())
		}
		if strings.Contains(diag.String(), `"child_condition":"stderr_delivery_error"`) != (mode != "acquisition-only") {
			t.Fatalf("cleanup outcome: %s", diag.String())
		}
		var own struct{ Store, RunID string }
		dec := json.NewDecoder(strings.NewReader(diag.String()))
		if dec.Decode(&own) != nil {
			t.Fatal("missing owner")
		}
		var record struct {
			Schema            string
			ConfirmedProgress struct{ Next, Spent, Captured int }
			Refusal           struct {
				Acquisition struct {
					Outcome string
					Failure *struct{ Operation, Cause string } `json:"first_rpc_failure"`
				}
				Stage            string
				CleanupUncertain bool `json:"cleanup_uncertain"`
			}
		}
		stage := "consume"
		if mode == "held" {
			stage = "cleanup"
		}
		if dec.Decode(&record) != nil || record.Schema != "lsp-trace.partition-refusal.v2" || record.ConfirmedProgress != (struct{ Next, Spent, Captured int }{0, 1, 0}) || record.Refusal.Stage != stage || record.Refusal.CleanupUncertain != (mode != "acquisition-only") {
			t.Fatalf("refusal progress: %+v", record)
		}
		a := record.Refusal.Acquisition
		if a.Outcome != want || (a.Failure != nil) != (want == "failed") || (a.Failure != nil && (a.Failure.Operation != "textDocument/documentSymbol" || a.Failure.Cause != "RPC_SERVER_ERROR")) {
			t.Fatalf("unexpected acquisition: %s", &diag)
		}
		t.Logf("%s: %s; stage=%s cleanup_uncertain=%t next=0 spent=1 captured=0", mode, want, record.Refusal.Stage, record.Refusal.CleanupUncertain)
		var cursor struct {
			Phase       string
			Spent, Next int
		}
		b, err := os.ReadFile(filepath.Join(own.Store, "inventory-folder-cursor-v2-"+own.RunID+".json"))
		if err != nil || json.Unmarshal(b, &cursor) != nil || cursor.Phase != "CLAIMED" || cursor.Spent != 1 || cursor.Next != 0 {
			t.Fatalf("cursor: %+v %v", cursor, err)
		}
		if mode != "held" {
			return
		}
	}
	if mode := os.Getenv("INDEXED_STDERR_FIXTURE"); mode == "held" || mode == "burst" || mode == "no-ack" || mode == "partial-ack" || mode == "failed-exit" {
		peers, err := os.ReadDir(starts)
		if err != nil || len(peers) != 1 {
			t.Fatal("expected exactly one peer")
		}
		read, exit, close := "MATCHED_SUCCESS", "SUCCEEDED", "SUCCEEDED"
		if mode == "failed-exit" {
			exit, close = "FAILED", "NOT_ATTEMPTED"
		}
		const byteKey = `"shutdown_read_bytes_at_deadline":`
		if mode == "no-ack" || mode == "partial-ack" {
			want := "0"
			if mode == "partial-ack" {
				want = "23"
			}
			if !strings.Contains(diag.String(), byteKey+want+",") && !strings.Contains(diag.String(), byteKey+want+"}") {
				t.Fatalf("deadline count: want %s: %s", want, &diag)
			}
			read, exit, close = "TIMEOUT", "NOT_ATTEMPTED", "NOT_ATTEMPTED"
		} else if strings.Contains(diag.String(), byteKey) {
			t.Fatal("deadline field without a snapshot")
		}
		for key, want := range map[string]string{"shutdown_read": read, "exit_write": exit, "early_stdin_close": close} {
			if !strings.Contains(diag.String(), `"`+key+`":"`+want+`"`) {
				t.Errorf("%s: want %s; diagnostic=%s", key, want, diag.String())
			}
		}
		want := "reader_closed"
		if mode == "burst" {
			want = "reader_admission_denied"
		}
		if e == nil || !strings.Contains(diag.String(), `"first_failed":"child"`) || !strings.Contains(diag.String(), `"child_condition":"stderr_delivery_error"`) || !strings.Contains(diag.String(), `"stderr_delivery_cause":"`+want+`"`) {
			t.Fatalf("missing formatted stderr refusal: %s", want)
		}
		if mode == "held" && (!strings.Contains(diag.String(), `"prepared_direct_trigger":"grace_timer"`) || !strings.Contains(diag.String(), `"private_stderr_close_initiated":true`)) {
			t.Fatalf("missing forced teardown observations: %s", diag.String())
		}
		if mode == "burst" && (strings.Contains(diag.String(), `"prepared_direct_trigger"`) || strings.Contains(diag.String(), `"private_stderr_close_initiated"`)) {
			t.Fatalf("unexpected forced teardown observations: %s", diag.String())
		}
		t.Log(diag.String())
		return
	}
	if os.Getenv(candidateHoldFixture) == "1" {
		if os.Getenv("CENSUS_PARTITION_GROUP_TEST") == "1" {
			var own struct {
				Store, RunID    string
				StatusOperation []string
			}
			if err := json.NewDecoder(strings.NewReader(diag.String())).Decode(&own); err != nil {
				t.Fatal(err)
			}
			var v struct {
				Status     string
				Operations map[string][]string
			}
			peers, err := os.ReadDir(starts)
			if err != nil {
				t.Fatal(err)
			}
			if os.Getenv(compactOrdinaryFixture) == "1" {
				if e != nil || len(own.StatusOperation) != 7 || own.StatusOperation[3] != "status" {
					t.Fatal("missing compact p0", e)
				}
				checkOrdinaryCompactReceipt(t, own.Store, own.RunID, files["member00.go"], ws)
				x := exec.CommandContext(ctx, os.Getenv("CENSUS_TEST_ORDINARY_CLI"), own.StatusOperation[1:]...)
				x.Env = cmd.Env
				checkBoundOrdinaryStatus(t, own.Store, own.RunID, x)
				return
			}
			if len(peers) == 0 && e == nil {
				if json.Unmarshal(raw, &v) != nil || len(v.Operations["next-range"]) != 8 {
					t.Fatalf("missing p0: %s", raw)
				}
				x := ownerCommand(exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, v.Operations["next-range"][1:]...))
				x.Env = cmd.Env
				x.Stderr = &diag
				raw, e = invoke(x)
			}
			if os.Getenv(boundOrdinaryFixture) == "1" {
				checkBoundOrdinary(t, own.Store, own.RunID, logDir, ws, e, diag.String())
				checkNativeDocumentChain(t, own.Store, own.RunID, files["member00.go"], ws)
				if len(own.StatusOperation) != 7 || own.StatusOperation[3] != "status" {
					t.Fatal("invalid status operation", own.StatusOperation)
				}
				x := exec.CommandContext(ctx, os.Getenv("CENSUS_TEST_ORDINARY_CLI"), own.StatusOperation[1:]...)
				x.Env = cmd.Env
				checkBoundOrdinaryStatus(t, own.Store, own.RunID, x)
				return
			}
			peers, err = os.ReadDir(starts)
			cursor, ce := os.ReadFile(filepath.Join(own.Store, "inventory-folder-cursor-v2-"+own.RunID+".json"))
			var cs struct {
				Phase       string
				Next, Spent int
			}
			if ce != nil || json.Unmarshal(cursor, &cs) != nil || cs.Spent != 1 {
				t.Fatalf("cursor: %v %s", ce, cursor)
			}
			if fault := os.Getenv("CENSUS_FIXTURE_PRECAS_DOCUMENT"); fault != "" {
				want := map[string]string{"missing": "fixture: removed original page 1 before seal verification", "short": "fixture: pre-CAS verification one work unit short"}[fault]
				if want == "" || !strings.Contains(diag.String(), want) || e == nil || err != nil || len(peers) != 1 || cs.Next != 0 || cs.Phase != "CLAIMED" {
					t.Fatalf("fault %s: %+v %v %s", fault, cs, e, &diag)
				}
				for _, path := range []string{"durable/folder-range-" + own.RunID + "-000000", "partition-" + own.RunID + "-000000/observation.json", "partition-" + own.RunID + "-000001"} {
					if _, err := os.Stat(filepath.Join(own.Store, path)); !os.IsNotExist(err) {
						t.Fatalf("unexpected %s: %v", path, err)
					}
				}
				t.Logf("fault=%s cursor=%+v receipt/observation/p1 absent: %s", fault, cs, &diag)
				return
			}
			if os.Getenv("PARTITION_GROUP_STALL_PREPARE") == "1" {
				mark, me := os.ReadFile(logDir + ".stalled")
				_, re := os.Stat(filepath.Join(own.Store, "durable", "folder-range-"+own.RunID+"-000000"))
				if string(mark) != "prepare:2" || me != nil || e == nil || err != nil || len(peers) != 1 || cs.Phase != "CLAIMED" || cs.Next != 0 || !os.IsNotExist(re) {
					t.Fatalf("stalled prepare: child=%v cursor=%+v receipt=%v diagnostics=%s", e, cs, re, diag.String())
				}
				if _, err := os.Stat(filepath.Join(own.Store, "partition-"+own.RunID+"-000001")); !os.IsNotExist(err) {
					t.Fatal("unexpected p1", err)
				}
				t.Logf("stalled prepare: %s", diag.String())
				if t.Name() == "TestOrdinaryDocumentReceipt" && (trialElapsed < 119*time.Second || trialElapsed > 135*time.Second) {
					t.Fatalf("silent partition duration %s outside qualification window", trialElapsed)
				}
				return
			}
			samples, se := os.ReadFile(logDir + ".heads")
			lines := strings.Fields(string(samples))
			want := candidateFixtureCount()
			if os.Getenv("PARTITION_GROUP_INTERRUPT") == "1" {
				want = 16
			}
			if se != nil || len(lines) != 2*want {
				t.Fatalf("want %d prepare samples, got %d: %v child=%v diag=%s", want, len(lines)/2, se, e, diag.String())
			}
			for i := 0; i < want; i++ {
				if lines[2*i] != strconv.Itoa(i+1) || lines[2*i+1] != lines[1] {
					t.Fatalf("intermediate cursor or prepare order changed: %s", samples)
				}
			}
			if os.Getenv("PARTITION_GROUP_INTERRUPT") == "1" {
				_, ne := os.Stat(filepath.Join(own.Store, "durable", "folder-range-"+own.RunID+"-000000"))
				ee, ok := e.(*exec.ExitError)
				if !ok || ee.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || cs.Next != 0 || cs.Phase != "CLAIMED" || !os.IsNotExist(ne) || fmt.Sprintf("%x", sha256.Sum256(cursor)) != lines[1] {
					t.Fatalf("interrupt: %v %+v receipt=%v", e, cs, ne)
				}
				if len(own.StatusOperation) != 7 || own.StatusOperation[3] != "status" {
					t.Fatal(own)
				}
				status := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, own.StatusOperation[1:]...)...)
				status.Env = cmd.Env
				b, err := status.Output()
				if err != nil || json.Unmarshal(b, &v) != nil || len(v.Operations) != 1 || v.Operations["status"] == nil {
					t.Fatalf("interrupted authority: %v %s", err, b)
				}
				return
			}
			if os.Getenv("CENSUS_TEST_OVERSIZE_OUTGOING") == "1" {
				if e == nil || err != nil || len(peers) != 1 || cs.Next != 0 || cs.Phase != "CLAIMED" || !strings.Contains(diag.String(), `"first_rpc_failure":{"operation":"callHierarchy/outgoingCalls"`) || !strings.Contains(diag.String(), `"mixed_prepare":{"hits":100}`) || !strings.Contains(diag.String(), `"slice_pre_dispatch":0`) {
					t.Fatalf("oversize reply: child=%v cursor=%+v diagnostics=%s", e, cs, &diag)
				}
				for _, path := range []string{filepath.Join(own.Store, "partition-"+own.RunID+"-000001"), filepath.Join(own.Store, "durable", "folder-range-"+own.RunID+"-000000"), filepath.Join(own.Store, "partition-"+own.RunID+"-000000", "observation.json")} {
					if _, e := os.Stat(path); !os.IsNotExist(e) {
						t.Fatalf("unexpected artifact %s: %v", path, e)
					}
				}
				return
			}
			if os.Getenv("CENSUS_TEST_EXPLICIT_TIMEOUT") == "1" { // Strict Darwin cleanup requires a bounded process-group observation; direct reap alone is insufficient.
				_, re := os.Stat(filepath.Join(own.Store, "durable", "folder-range-"+own.RunID+"-000000"))
				_, oe := os.Stat(filepath.Join(own.Store, "partition-"+own.RunID+"-000000", "observation.json"))
				if e == nil || want != 129 || len(peers) != 1 || cs.Next != 0 || cs.Phase != "CLAIMED" || !os.IsNotExist(re) || !os.IsNotExist(oe) || !strings.Contains(diag.String(), `"first_failed":"child"`) || !strings.Contains(diag.String(), `"cleanup_uncertain":true`) {
					t.Fatalf("strict cleanup boundary: %v %+v %s", e, cs, diag.String())
				}
				t.Logf("129 admitted prepares; strict cleanup unconfirmed, no receipt, Next=0")
				return
			}
			if os.Getenv("PARTITION_GROUP_INCOMPLETE_SAVE") == "1" {
				if _, err := os.Stat(filepath.Join(own.Store, "partition-"+own.RunID+"-000001")); !os.IsNotExist(err) {
					t.Fatal("unexpected p1", err)
				}
				dir := filepath.Join(own.Store, "partition-"+own.RunID+"-000000")
				b, be := os.ReadFile(filepath.Join(dir, "observation.json"))
				pages, pe := filepath.Glob(filepath.Join(dir, "observation-page-*"))
				_, re := os.Stat(filepath.Join(own.Store, "durable", "folder-range-"+own.RunID+"-000000"))
				if be != nil || string(b) != "{\"Schema\":" || pe != nil || len(pages) != 2 || !os.IsNotExist(re) || e == nil || len(peers) != 1 || cs.Next != 0 || cs.Phase != "CLAIMED" {
					t.Fatalf("partial save: pages=%d read=%v receipt=%v cursor=%+v child=%v", len(pages), be, re, cs, e)
				}
				t.Logf("incomplete manifest: prepares=%d pages=%d cursor=%+v receipt absent", want, len(pages), cs)
				return
			}
			if os.Getenv("PARTITION_GROUP_DROP_ACK") == "1" {
				_, noReceipt := os.Stat(filepath.Join(own.Store, "durable", "folder-range-"+own.RunID+"-000000"))
				mark, me := os.ReadFile(logDir + ".dropped")
				if err != nil || len(peers) != 1 || e == nil || me != nil || string(mark) != "shutdown" || !os.IsNotExist(noReceipt) || cs.Phase != "CLAIMED" || cs.Next != 0 {
					t.Fatalf("dropped ACK: child=%v cursor=%+v receipt=%v mark=%v %s", e, cs, noReceipt, me, diag.String())
				}
				return
			}
			obs, oe := os.ReadFile(filepath.Join(own.Store, "partition-"+own.RunID+"-000000", "observation.json"))
			var ob struct {
				Completion string
				Candidates struct {
					Rows []struct {
						Ordinal               int
						Name, Outcome, Reason string
						Path, URI             string
						FileOrdinal           int
						Selection             struct {
							Start struct{ Line, Character uint32 }
						}
						SourceDigest [32]byte
					}
				}
			}
			payload := obs
			if (candidateFixtureCount() == 129 || hundredConfirmedFixture()) && oe == nil {
				payload = readDenseObservation(t, filepath.Join(own.Store, "partition-"+own.RunID+"-000000"), obs)
			}
			if parseErr := json.Unmarshal(payload, &ob); oe != nil || parseErr != nil || len(ob.Candidates.Rows) != candidateFixtureCount() || ob.Completion == "" {
				t.Fatalf("p0 observation: read=%v parse=%v rows=%d wantRows=%d completion=%q prepares=%d cursor=%+v child=%v diag=%s", oe, parseErr, len(ob.Candidates.Rows), candidateFixtureCount(), ob.Completion, want, cs, e, diag.String())
			}
			for i, row := range ob.Candidates.Rows {
				name := fmt.Sprintf("B%02d", i+1)
				if i == 0 {
					name = "LocalRun"
				}
				outcome, reason := "QUERIED_NOT_CONFIRMED", "NO_ITEM"
				if hundredConfirmedFixture() || i == 0 || i == 16 {
					outcome, reason = "CONFIRMED", ""
				}
				if t.Name() == "TestDenseOrdinaryDocumentReceipt" && (row.Path != "member00.go" || row.URI != ordinaryMemberURI(ws) || row.FileOrdinal != 1 || row.Selection.Start.Line != uint32(i+1) || row.Selection.Start.Character != 5) {
					t.Fatalf("candidate %d target mismatch: %+v", i, row)
				}
				if row.Ordinal != i || row.Name != name || row.Outcome != outcome || row.Reason != reason || row.SourceDigest != sha256.Sum256([]byte(files["member00.go"])) {
					t.Fatalf("p0 row %d: %+v", i, row)
				}
			}
			if os.Getenv("CENSUS_TEST_RECEIPT_LARGE") == "1" {
				var anchor struct {
					Documents struct {
						SHA256 [32]byte
						Bytes  int
					}
				}
				dir := filepath.Join(own.Store, "partition-"+own.RunID+"-000000")
				manifest, me := os.ReadFile(filepath.Join(dir, "census-document-manifest"))
				if json.Unmarshal(payload, &anchor) != nil || me != nil || len(manifest) == 0 || len(manifest) != anchor.Documents.Bytes || sha256.Sum256(manifest) != anchor.Documents.SHA256 {
					t.Fatalf("p0 manifest binding missing: bytes=%d error=%v", len(manifest), me)
				}
				record, re := os.ReadFile(filepath.Join(own.Store, "durable", "folder-range-"+own.RunID+"-000000"))
				var state struct {
					Status      string
					Observation string
				}
				if re == nil {
					_ = json.Unmarshal(record, &state)
				}
				_, p1err := os.Stat(filepath.Join(own.Store, "partition-"+own.RunID+"-000001"))
				t.Logf("p0 manifest=%x bytes=%d entries=%d observation=%x range-status=%s range-observation=%s p1-absent=%v", anchor.Documents.SHA256, len(manifest), len(manifest)/36, sha256.Sum256(obs), state.Status, state.Observation, os.IsNotExist(p1err))
			}
			if cs.Next != 1 || cs.Phase != "READY" {
				t.Fatalf("p0 cursor: %+v", cs)
			}
			if err != nil || len(peers) != 1 || e != nil {
				t.Fatalf("p0 peers=%d err=%v child=%v: %s %s", len(peers), err, e, raw, diag.String())
			}
			receipt, err := os.ReadFile(filepath.Join(own.Store, "durable", "folder-range-"+own.RunID+"-000000"))
			var rec struct {
				Status string
				Used   uint64
			}
			if err != nil || json.Unmarshal(receipt, &rec) != nil || rec.Status != "CAPTURED" || rec.Used == 0 {
				t.Fatalf("missing p0 receipt: %v %s", err, receipt)
			}
			if os.Getenv("CENSUS_TEST_RESPONSIVE_SLOW") == "1" {
				b, err := os.ReadFile(logDir + ".timings")
				if err != nil {
					t.Fatal(err)
				}
				var total int64
				var lookup bool
				for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
					var method string
					var ms int64
					if _, err := fmt.Sscan(line, &method, &ms); err != nil {
						t.Fatal(err)
					}
					total += ms
					lookup = lookup || (method == "textDocument/definition" && ms > 1000)
				}
				t.Logf("serial traversal RPC service=%dms: %s", total, b)
				if !lookup || total <= 15000 {
					t.Fatal("slow traversal not exercised")
				}
			}
			checkPartitionGroupEvidence(t, own.Store, own.RunID, logDir, receipt, obs)
			var originalPage string
			if os.Getenv("CENSUS_TEST_RECEIPT_LARGE") == "1" {
				originalPage = checkNativeDocumentChain(t, own.Store, own.RunID, files["member00.go"], ws)
			}
			if len(own.StatusOperation) != 7 || own.StatusOperation[3] != "status" {
				t.Fatal(own)
			}
			x := ownerCommand(exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, own.StatusOperation[1:]...))
			x.Env = cmd.Env
			status, err := x.Output()
			var current struct {
				RunID, Head, Status string
				Operations          map[string][]string
			}
			if err != nil || json.Unmarshal(status, &current) != nil || json.Unmarshal(raw, &v) != nil || current.Status != "READY_NEXT_RANGE" || current.RunID != own.RunID || len(current.Head) != 71 || !slices.Equal(current.Operations["next-range"], v.Operations["next-range"]) || len(current.Operations["next-range"]) != 8 || current.Operations["next-range"][5] != current.Head {
				t.Fatalf("read-only status: %v %s", err, status)
			}
			after, readErr := os.ReadFile(filepath.Join(own.Store, "inventory-folder-cursor-v2-"+own.RunID+".json"))
			if _, statErr := os.Stat(filepath.Join(own.Store, "partition-"+own.RunID+"-000001")); !os.IsNotExist(statErr) || readErr != nil || !bytes.Equal(after, cursor) {
				t.Fatalf("status changed cursor or created p1: %v %v", readErr, statErr)
			}
			if hundredConfirmedFixture() {
				var m struct {
					Pages          []struct{ ID string }
					StatusPageWork uint64
					Bytes          int
				}
				if json.Unmarshal(obs, &m) != nil || len(m.Pages) != 2 || m.StatusPageWork != uint64(3*m.Bytes+len(m.Pages)) {
					t.Fatal("missing exact status page-work reservation")
				}
				p := filepath.Join(own.Store, "partition-"+own.RunID+"-000000", "observation-page-"+m.Pages[1].ID)
				page, err := os.ReadFile(p)
				if err != nil || len(page) == 0 {
					t.Fatal("read control page", err)
				}
				for _, fault := range []string{"missing", "substituted"} {
					if fault == "missing" {
						err = os.Remove(p)
					} else {
						wrong := bytes.Clone(page)
						wrong[0] ^= 1
						err = os.WriteFile(p, wrong, 0600)
					}
					if err != nil {
						t.Fatal(err)
					}
					check := ownerCommand(exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, own.StatusOperation[1:]...))
					check.Env = cmd.Env
					reply, err := check.Output()
					var refused struct {
						Status, Capability string
						Operations         map[string][]string
					}
					if err != nil || json.Unmarshal(reply, &refused) != nil || refused.Status != "PARTIAL_UNCERTAIN" || refused.Capability != "SPENT_OR_IN_PROGRESS_NO_REPLAY" || len(refused.Operations) != 1 || refused.Operations["status"] == nil {
						t.Fatalf("%s page: %v %s", fault, err, reply)
					}
					again, err := os.ReadFile(filepath.Join(own.Store, "inventory-folder-cursor-v2-"+own.RunID+".json"))
					if err != nil || !bytes.Equal(again, cursor) {
						t.Fatal("cursor changed", fault)
					}
					if _, err = os.Stat(filepath.Join(own.Store, "partition-"+own.RunID+"-000001")); !os.IsNotExist(err) {
						t.Fatal("p1 present", fault, err)
					}
					t.Logf("%s observation page: %s, byte-identical cursor, p1 absent", fault, refused.Status)
				}
				if err = os.WriteFile(p, page, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if os.Getenv("CENSUS_TEST_RECEIPT_LARGE") == "1" {
				if err := os.Remove(originalPage); err != nil {
					t.Fatal(err)
				}
				check := ownerCommand(exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, own.StatusOperation[1:]...))
				check.Env = cmd.Env
				reply, err := check.Output()
				var refused struct {
					Status     string
					Operations map[string][]string
				}
				if err != nil || json.Unmarshal(reply, &refused) != nil || refused.Status == "READY_NEXT_RANGE" || refused.Operations["next-range"] != nil {
					t.Fatalf("fresh status accepted missing receipted original: %v %s", err, reply)
				}
				again, err := os.ReadFile(filepath.Join(own.Store, "inventory-folder-cursor-v2-"+own.RunID+".json"))
				if err != nil || !bytes.Equal(again, cursor) {
					t.Fatal("read-only control changed cursor")
				}
				t.Logf("after removal: fresh status=%s, next-range absent, cursor still Next=1", refused.Status)
			}
			t.Logf("p0 run=%s receipt=%x observation=%x unchanged prepare head=%s prepares=%d providers=%d cursor=%+v status=%s", own.RunID, sha256.Sum256(receipt), sha256.Sum256(obs), lines[1], want, len(peers), cs, current.Status)
			return
		}
		t.Fatal("unexpected candidate fixture mode")
	}
	if freshTerminal || os.Getenv("CENSUS_513") != "" {
		var v struct {
			Status, Head string
			Operations   map[string][]string
		}
		if e != nil || json.Unmarshal(raw, &v) != nil || v.Status != "READY_PREPARE_SOURCE_PAGE" {
			t.Fatalf("begin prep %v %s %s", e, raw, diag.String())
		}
		adv := v.Operations["prepare-source-page"]
		if len(adv) != 8 {
			t.Fatal(v)
		}
		type ref struct {
			ID    string
			Bytes int
		}
		read := func() (uint64, int64, int, ref, ref) {
			var h struct {
				Content struct {
					Used       uint64
					NativePrep struct {
						Deadline int64
						Plan     struct{ Ranges int }
						Cursor   struct {
							Rows       int
							Tail, Next ref
						}
					}
				}
			}
			b, e := os.ReadFile(filepath.Join(adv[7], "inventory-run-"+adv[4]+".json"))
			if e != nil || json.Unmarshal(b, &h) != nil || h.Content.NativePrep.Plan.Ranges != expectedRanges {
				t.Fatal("bad head", e)
			}
			x := h.Content.NativePrep
			return h.Content.Used, x.Deadline, x.Cursor.Rows, x.Cursor.Tail, x.Cursor.Next
		}
		run := func(a []string) ([]byte, error) {
			caller, stop := context.WithTimeout(context.Background(), fixtureRangeEmergencyWatchdog)
			defer stop()
			c := exec.CommandContext(caller, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, a[1:]...)...)
			c.Env = cmd.Env
			if freshTerminal {
				c.Env = append(append([]string(nil), c.Env...), freshTerminalFault+"="+os.Getenv(freshTerminalFault), "LSP_TRACE_FIXTURE_LOCK_CONTROL="+os.Getenv("LSP_TRACE_FIXTURE_LOCK_CONTROL"))
				c.WaitDelay = 2 * time.Second
			}
			return runFixtureChild(caller, c, t.Logf)
		}
		u, d, _, _, _ := read()
		remainingJob := func() string {
			if d == 0 {
				return "none"
			}
			return time.Until(time.Unix(0, d)).String()
		}
		if freshTerminal || os.Getenv("LSP_TRACE_FULL_PREP") != "" {
			var issued struct {
				Content struct {
					NativePrep struct {
						InitialClaimDeadline int64
						OperationOnly        bool
					}
				}
			}
			b, err := os.ReadFile(filepath.Join(adv[7], "inventory-run-"+adv[4]+".json"))
			if err != nil || json.Unmarshal(b, &issued) != nil {
				t.Fatal("missing creation head", err)
			}
			initial := issued.Content.NativePrep.InitialClaimDeadline
			if initial < 0 || freshTerminal && initial != 0 || issued.Content.NativePrep.OperationOnly != (d == 0) || d != 0 && initial >= d {
				t.Fatal("missing distinct request and job deadlines", initial, d)
			}
			if !freshTerminal {
				waitUntil := time.Unix(0, initial)
				if d == 0 && os.Getenv("LSP_TRACE_513_FAULT") == "" && os.Getenv("LSP_TRACE_513_DRIFT") == "" {
					waitUntil = waitUntil.Add(180 * time.Second)
				}
				time.Sleep(max(0, time.Until(waitUntil)) + time.Millisecond)
				t.Logf("original claim expired=%d before fresh command; immutable job expiry=%d", initial, d)
			}
			names := make([]string, 0, len(files))
			for n := range files {
				names = append(names, n)
			}
			slices.Sort(names)
			if t.Name() == "TestDenseReferenceLauncherExport" {
				profile := denseProfile()
				if len(names) != profile.sources+1 || expectedRanges != 4 {
					t.Fatal("wrong dense member or range count", len(names), expectedRanges)
				}
				counts := [4]int{}
				for index, name := range names {
					var k int
					if _, err := fmt.Sscanf(name, "s%03d.go", &k); err == nil && selectedNumberedSource(mode, k) {
						counts[index/16]++
						t.Logf("dense root index=%d ordinal=%d file=%s", index, index/16, name)
					}
				}
				if counts != profile.ranges {
					t.Fatal("wrong dense root distribution", counts, profile.ranges)
				}
			}
			start := time.Now()
			for i := 0; i < 66; i++ {
				adv = v.Operations["prepare-source-page"]
				if len(adv) != 8 {
					t.Fatal("missing advertised source-page head")
				}
				b, e := run(adv)
				if e != nil {
					u2, _, rows, _, _ := read()
					bb, er := os.ReadFile(filepath.Join(adv[7], "inventory-run-"+adv[4]+".json"))
					var h struct {
						Content struct {
							Limit, Used uint64
							Enumeration struct {
								Policy string
								Claims int
								Config ref
							}
							NativePrep struct {
								Stage string
								Debit uint64
								Plan  struct {
									PrepPageBound          int
									ScanBytes, SourceDebit uint64
								}
								Cursor struct {
									Pages, InputBytes uint64
									Next              ref
								}
							}
						}
					}
					if er != nil || json.Unmarshal(bb, &h) != nil {
						t.Fatal("read refused head", er)
					}
					acq := scopejob.InventoryAcquisitionUsed(h.Content.Enumeration.Policy, h.Content.Enumeration.Config.Bytes, h.Content.Enumeration.Claims, h.Content.Used)
					t.Logf("refused head %+v acquisition used %d / %d", h.Content, acq, h.Content.Limit)
					t.Fatalf("source-page %d refused: rows=%d cumulative=%d remaining=%v elapsed=%v %v %s", i, rows, u2, remainingJob(), time.Since(start), e, b)
				}
				if json.Unmarshal(b, &v) != nil {
					t.Fatal(string(b))
				}
				if v.Status == "READY_PREPARED_RANGE" {
					break
				}
			}
			spent, deadline, rows, tail, _ := read()
			if rows != len(names) || deadline != d || v.Status != "READY_PREPARED_RANGE" {
				t.Fatal("incomplete", rows, v)
			}
			pos := rows
			var secondPage ref
			var actualLookup [4]uint64
			for i := (rows+127)/128 - 1; i >= 0; i-- {
				raw, err := os.ReadFile(filepath.Join(adv[7], "folder-prepared-page-"+tail.ID+".json"))
				var p struct {
					Page     int
					Previous ref
					Children []is.PrepPeak
					Members  []struct {
						Ordinal  uint64
						File     struct{ Path, URI, LanguageID string }
						Digest   [32]byte
						Eligible bool
						Size     uint32
					}
				}
				if err != nil || len(raw) != tail.Bytes || fmt.Sprintf("%x", sha256.Sum256(raw)) != tail.ID || json.Unmarshal(raw, &p) != nil || p.Page != i || len(p.Members) == 0 {
					t.Fatal("invalid page", i)
				}
				// Independent fixture oracle: a frozen node contributes one read to each
				// ordinal spanned by its local members or committed child intervals.
				first, last := p.Members[0].Ordinal, p.Members[len(p.Members)-1].Ordinal
				for _, ch := range p.Children {
					if ch.End > 0 {
						first = min(first, ch.First)
						last = max(last, ch.End-1)
					}
				}
				for n := range actualLookup {
					if first <= uint64(n) && uint64(n) <= last {
						actualLookup[n] += 2*uint64(len(raw)+1) + 512
					}
				}
				for j := len(p.Members) - 1; j >= 0; j-- {
					pos--
					m := p.Members[j]
					if pos == 16 {
						secondPage = tail
					}
					n := names[pos]
					if m.Ordinal != uint64(pos/16) || m.File.Path != n || m.File.URI != (&url.URL{Scheme: "file", Path: filepath.Join(ws, n)}).String() || m.Size != uint32(len(files[n])) || m.Digest != sha256.Sum256([]byte(files[n])) || m.Eligible != strings.HasSuffix(n, ".go") {
						t.Fatal("oracle mismatch", pos, n)
					}

				}
				tail = p.Previous
			}
			if pos != 0 || tail != (ref{}) {
				t.Fatal("incomplete oracle")
			}
			peers, err := os.ReadDir(starts)
			if err != nil || len(peers) != 0 {
				t.Fatal("premature peer")
			}
			t.Logf("oracle lookup debits (ordinals 0..3): %v", actualLookup)
			t.Logf("complete %d identities, cumulative %d delta %d deadline remaining %v", rows, spent, spent-u, remainingJob())
			if err := os.WriteFile(filepath.Join(ws, "000-late.go"), []byte("package late"), 0600); err != nil {
				t.Fatal(err)
			}
			type priceView struct {
				Used, Limit uint64
				Enumeration struct {
					Policy string
					Claims int
					Config ref
				}
				PreparedPeer is.PreparedPeerHead
				NativePrep   struct{ Cursor is.NativePrepCursor }
			}
			readPrice := func() priceView {
				var h struct{ Content priceView }
				b, err := os.ReadFile(filepath.Join(adv[7], "inventory-run-"+adv[4]+".json"))
				if err != nil || json.Unmarshal(b, &h) != nil {
					t.Fatal("missing ledger", err)
				}
				return h.Content
			}
			crossedOnCapture := false
			directMode := os.Getenv("CENSUS_TEST_DIRECT_TWO")
			var directArtifacts string
			if base := os.Getenv("CENSUS_DIRECT_ARTIFACTS"); directMode != "" && base != "" {
				directArtifacts, e = os.MkdirTemp(base, "ordinary-cleanup-"+directMode+"-")
				if e != nil {
					t.Fatal(e)
				}
				t.Logf("artifacts: %s", directArtifacts)
			}
			retain := func(name string, data []byte) {
				if directArtifacts != "" {
					if err := os.WriteFile(filepath.Join(directArtifacts, name), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			for ord := 0; ord < expectedRanges; ord++ {
				before := readPrice()
				bound, ok := before.NativePrep.Cursor.LookupQuote(uint64(ord))
				if !ok || ord < len(actualLookup) && bound < actualLookup[ord] {
					t.Fatal("no adequate quote")
				}
				argv := v.Operations["prepared-range"]
				if len(argv) != 8 || argv[4] != adv[4] || argv[7] != adv[7] {
					t.Fatal("no exact peer operation", v)
				}
				if ord == 0 && directMode == "" && t.Name() != "TestDenseReferenceLauncherExport" {
					// The projected lifetime is not authority: require the original config even on reopen.
					path := filepath.Join(adv[7], "inventory-owned-config-"+before.Enumeration.Config.ID+".json")
					original, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					var policy struct{ AcquisitionLifetime *uint64 }
					if json.Unmarshal(original, &policy) != nil || legacy != (policy.AcquisitionLifetime == nil) || !legacy && lifetime && *policy.AcquisitionLifetime != 64<<20 || !lifetime && *policy.AcquisitionLifetime != 0 {
						t.Fatal("wrong creation policy", policy)
					}
					corrupt := bytes.Clone(original)
					corrupt[0] ^= 1
					if err = os.WriteFile(path, corrupt, 0600); err != nil {
						t.Fatal(err)
					}
					if _, e := run(argv); e == nil || readPrice().Used != before.Used {
						t.Fatal("corrupt authority accepted or charged")
					}
					if err = os.WriteFile(path, original, 0600); err != nil {
						t.Fatal(err)
					}
					switch os.Getenv("LSP_TRACE_513_FAULT") {
					case "cuts", "cancel-after":
						for _, cut := range []string{"cancel-before", "kill-before", os.Getenv("LSP_TRACE_513_FAULT")} {
							c := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...)...)
							c.Env = append(slices.Clone(cmd.Env), "CENSUS_PREPARED_CUT="+cut)
							out, err := c.CombinedOutput()
							if cut == "kill-before" || cut == "cuts" {
								if err == nil || c.ProcessState == nil || c.ProcessState.String() != "signal: killed" {
									t.Fatal(cut, err, string(out))
								}
							} else if err != nil {
								t.Fatal(cut, err, string(out))
							}
							h := readPrice()
							if cut == "cancel-before" || cut == "kill-before" {
								if h.Used != before.Used {
									t.Fatal("charge before claim", cut)
								}
								continue
							}
							if !h.PreparedPeer.Spent || h.Used <= before.Used {
								t.Fatal("missing spent claim", cut)
							}
							if _, e := run(argv); e == nil || readPrice().Used != h.Used {
								t.Fatal("spent replay", cut)
							}
						}
						peers, err := os.ReadDir(starts)
						if err != nil || len(peers) != 0 {
							t.Fatal("cut started peer", err)
						}
						return
					case "expired":
						if d <= 0 || time.Until(time.Unix(0, d)) <= 0 {
							t.Fatal("no live explicit absolute job expiry", d)
						}
						time.Sleep(max(0, time.Until(time.Unix(0, d))) + time.Millisecond)
						// A fresh caller, not an expired fixture watchdog, must receive the refusal.
						fresh, stop := context.WithTimeout(context.Background(), 15*time.Second)
						defer stop()
						c := exec.CommandContext(fresh, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...)...)
						c.Env = cmd.Env
						if _, err := c.CombinedOutput(); err == nil || fresh.Err() != nil || readPrice().Used != before.Used {
							t.Fatal("expired lookup accepted or charged")
						}
						peers, _ := os.ReadDir(starts)
						if len(peers) != 0 {
							t.Fatal("expired peer")
						}
						t.Logf("expired exact head refused: unchanged Used=%d; zero peer starts", before.Used)
						return
					}
				}
				fault := os.Getenv("LSP_TRACE_513_DRIFT")
				if ord == 1 && (fault == "1" || fault == "page") {
					f := filepath.Join(ws, names[16])
					if fault == "page" {
						f = filepath.Join(argv[7], "folder-prepared-page-"+secondPage.ID+".json")
					}
					old, e := os.ReadFile(f)
					if e != nil {
						t.Fatal(e)
					}
					if e = os.WriteFile(f, []byte("changed"), 0600); e != nil {
						t.Fatal(e)
					}
					if _, e = run(argv); e == nil {
						t.Fatal("fault accepted")
					}
					raw, e := os.ReadFile(filepath.Join(argv[7], "inventory-run-"+argv[4]+".json"))
					var h struct {
						Content struct {
							PreparedPeer struct {
								Spent bool
								Price *is.RangeSpend
								Next  uint64
							}
						}
					}
					if e != nil || json.Unmarshal(raw, &h) != nil || !h.Content.PreparedPeer.Spent || h.Content.PreparedPeer.Next != 1 || h.Content.PreparedPeer.Price == nil || h.Content.PreparedPeer.Price.Looking != (fault == "page") || time.Now().UnixNano() >= d {
						t.Fatal("not an in-lifetime spent fault", h, e)
					}
					if e = os.WriteFile(f, old, 0600); e != nil {
						t.Fatal(e)
					}
					if _, e = run(argv); e == nil {
						t.Fatal("spent replay")
					}
					peers, e := os.ReadDir(starts)
					if e != nil || len(peers) != 1 {
						t.Fatal("second peer after fault")
					}
					t.Logf("fault %s spent ordinal 1 before second peer; restore/replay refused", fault)
					return
				}
				capturePath := filepath.Join(argv[7], "durable", fmt.Sprintf("folder-range-%s-%06d", argv[4], ord))
				if ord == 1 && directMode == "capture-fail" {
					if e := os.WriteFile(capturePath, []byte("incomplete fixture claim"), 0600); e != nil {
						t.Fatal(e)
					}
				}
				raw, e := run(argv)
				if directMode != "" {
					encoded, _ := json.Marshal(argv)
					retain(fmt.Sprintf("%d-argv.json", ord), encoded)
					retain(fmt.Sprintf("%d-response.json", ord), raw)
					head, he := os.ReadFile(filepath.Join(argv[7], "inventory-run-"+argv[4]+".json"))
					if he != nil {
						t.Fatal(he)
					}
					retain(fmt.Sprintf("%d-owner.json", ord), head)
					started, se := os.ReadDir(starts)
					if se != nil || len(started) != ord+1 {
						t.Fatalf("unexpected exact peer count: %d, %v", len(started), se)
					}
					var reaped []int
					for _, process := range started {
						pid, pe := strconv.Atoi(process.Name())
						if pe != nil || pid <= 0 || !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
							t.Fatalf("direct child still present at return: %s", process.Name())
						}
						reaped = append(reaped, pid)
					}
					t.Logf("ordinal=%d direct child PIDs absent on return: %v", ord, reaped)
				}
				if ord == 1 && (directMode == "capture-fail" || directMode == "cleanup-fail") {
					after := readPrice().PreparedPeer
					peers, pe := os.ReadDir(starts)
					if e == nil || pe != nil || len(peers) != 2 || !after.Spent || after.Next != 1 || after.Prefix != before.PreparedPeer.Prefix || bytes.Contains(raw, []byte("READY_PREPARED_RANGE")) {
						t.Fatalf("%s authorized a successor: starts=%d head=%+v err=%v output=%s", directMode, len(peers), after, e, raw)
					}
					capture, ce := os.ReadFile(capturePath)
					if directMode == "capture-fail" && (ce != nil || string(capture) != "incomplete fixture claim") || directMode == "cleanup-fail" && !os.IsNotExist(ce) {
						t.Fatalf("%s yielded unexpected capture: %q %v", directMode, capture, ce)
					}
					if ce == nil {
						retain("1-incomplete-capture", capture)
					}
					t.Logf("%s: ordinal 1 spent, prior prefix unchanged, two starts, no successor: %s", directMode, raw)
					return
				}
				if e != nil && t.Name() == "TestDenseReferenceLauncherExport" {
					t.Fatalf("dense peer %d: %v %s", ord, e, raw)
				}
				if e != nil && ord >= 2 {
					h := readPrice()
					acq := scopejob.InventoryAcquisitionUsed(h.Enumeration.Policy, h.Enumeration.Config.Bytes, h.Enumeration.Claims, h.Used)
					left := h.Limit
					if lifetime {
						if acq > left {
							t.Fatal("lifetime overspend")
						}
						left -= acq
					} else if !crossedOnCapture {
						t.Fatal("no committed capture above old cumulative boundary", acq, string(raw))
					}
					var source uint64
					for _, name := range names[ord*16 : min((ord+1)*16, len(names))] {
						source += 4 * uint64(len(files[name])+1)
					}
					remaining := time.Until(time.Unix(0, d))
					if d == 0 {
						t.Fatalf("unexplained no-age operation refusal: %s", raw)
					}
					if remaining > 0 && (!h.PreparedPeer.Spent || h.PreparedPeer.Price == nil || !h.PreparedPeer.Price.Looking || left >= source+is.RangeServiceControl(h.PreparedPeer.Prefix.Bytes)) {
						t.Fatal("unexplained refusal", string(raw), h.PreparedPeer, remaining, left)
					}
					peers, _ := os.ReadDir(starts)
					t.Logf("stop ordinal=%d completed=%d peer starts=%d remaining=%v acquisition cumulative=%d next-operation ceiling or tighter lifetime allowance=%d spent=%t ledger=%+v", ord, ord, len(peers), remaining, acq, left, h.PreparedPeer.Spent, h.PreparedPeer.Price)
					return
				}
				peers, pe := os.ReadDir(starts)
				if e != nil || pe != nil || len(peers) != ord+1 || json.Unmarshal(raw, &v) != nil {
					t.Fatalf("peer %d failed starts=%d remaining=%v %v %s", ord, len(peers), remainingJob(), e, raw)
				}
				checkSupply(ord)
				used, dl, _, _, _ := read()
				var sourceQuote uint64
				for _, n := range names[ord*16 : min(len(names), (ord+1)*16)] {
					sourceQuote += 4 * (uint64(len(files[n])) + 1)
				}
				grant := is.LookupHeadControl + bound + is.RangeServiceControl(before.PreparedPeer.Prefix.Bytes) + sourceQuote
				t.Logf("ordinal=%d lookup allowance=%d service source=%d service control=%d", ord, bound, sourceQuote, is.RangeServiceControl(before.PreparedPeer.Prefix.Bytes))
				if dl != d || used-spent != grant {
					t.Fatal("peer grant or deadline mismatch", ord, used, spent, d, dl)
				}
				spent = used
				for _, pattern := range []string{"inventory-run-*", "inventory-output-*", "folder-range-seal-*"} {
					if paths, err := filepath.Glob(filepath.Join(argv[7], "durable", pattern)); err != nil || len(paths) != 0 {
						t.Fatal("prefix exposed review or publication", pattern, paths, err)
					}
				}
				post := readPrice()
				bp, er := os.ReadFile(filepath.Join(argv[7], "folder-prefix-"+post.PreparedPeer.Prefix.ID+".json"))
				var prefix is.CapturedRangePrefix
				if er != nil || json.Unmarshal(bp, &prefix) != nil || prefix.Ordinal != ord || prefix.Captured.Used <= prefix.Before.Used {
					t.Fatal("missing capture receipt", er)
				}
				if t.Name() == "TestDenseReferenceLauncherExport" && (prefix.Captured.InlineEmpty != (denseProfile().ranges[ord] == 0) || !prefix.Captured.Ref.Valid()) {
					t.Fatal("dense prefix missing genuine receipt", ord)
				}
				acq := scopejob.InventoryAcquisitionUsed(post.Enumeration.Policy, post.Enumeration.Config.Bytes, post.Enumeration.Claims, used)
				crossedOnCapture = crossedOnCapture || acq > 64<<20
				t.Logf("serviced ordinal=%d operationDebit=%d aggregateUsed=%d acquisitionCumulative=%d captureDebit=%d status=%s jobRemaining=%v", ord, grant, used, acq, prefix.Captured.Used-prefix.Before.Used, v.Status, remainingJob())
				if directMode != "" {
					if v.Status != "READY_PREPARED_RANGE" || post.PreparedPeer.Next != uint64(ord+1) || post.PreparedPeer.Spent || !prefix.Captured.Ref.Valid() {
						t.Fatalf("prepared successor lacks validated capture: %+v %+v", v, prefix)
					}
					if digest := fmt.Sprintf("%x", sha256.Sum256(bp)); digest != post.PreparedPeer.Prefix.ID {
						t.Fatalf("immutable prefix digest = %s, want %s", digest, post.PreparedPeer.Prefix.ID)
					}
					record, re := os.ReadFile(capturePath)
					if re != nil {
						t.Fatal(re)
					}
					retain(fmt.Sprintf("%d-prefix.json", ord), bp)
					retain(fmt.Sprintf("%d-capture.json", ord), record)
					if !prefix.Captured.InlineEmpty {
						ref := prefix.Captured.Ref
						receipt, err := os.ReadFile(filepath.Join(argv[7], "durable", "folder-range-receipt-"+ref.ID+".json"))
						if err != nil || len(receipt) != ref.Bytes || fmt.Sprintf("%x", sha256.Sum256(receipt)) != ref.ID {
							t.Fatalf("invalid immutable receipt %s: %v", ref.ID, err)
						}
						retain(fmt.Sprintf("%d-receipt.json", ord), receipt)
					}
					if ord == 1 {
						return
					}
					continue
				}
				if ord != 383 && t.Name() != "TestDenseReferenceLauncherExport" {
					if _, e = run(argv); e == nil {
						t.Fatal("peer replay")
					}
				}
				if freshTerminal && ord == expectedRanges-2 {
					var smallExport func([]string, []byte, []byte)
					if t.Name() == "TestDenseReferenceLauncherExport" {
						smallExport = func(step []string, handoff, capture []byte) {
							verifyStrict513Export(t, exe, cmd.Env, step, handoff, capture, starts, files, 4)
						}
					}
					verifyFreshTerminal(t, v.Operations, run, starts, checkSupply, smallExport)
					return
				}
				if ord == 511 && !lifetime && d == 0 {
					for windows := 0; ; windows++ {
						step := v.Operations["verify-prepared"]
						if len(step) == 0 {
							if windows != 128 {
								t.Fatal("missing paid prefix windows", windows, v)
							}
							break
						}
						if len(step) != 8 || windows >= 128 {
							t.Fatal("invalid verification step", step)
						}
						body, err := run(step)
						if err != nil {
							t.Fatal("paid verification", windows, err, string(body))
						}
						v.Operations = nil
						if json.Unmarshal(body, &v) != nil {
							t.Fatal("bad verification output", string(body))
						}
						if _, err = run(step); err == nil {
							t.Fatal("verification replay")
						}
					}
					step := v.Operations["terminal-prepared"]
					if len(step) != 8 {
						t.Fatal("missing terminal authority", v)
					}
					body, err := run(step)
					p, pe := os.ReadDir(starts)
					if pe != nil || len(p) != 513 {
						t.Fatalf("terminal peer count=%d err=%v response=%s", len(p), err, body)
					}
					checkSupply(512)
					path := filepath.Join(step[7], "durable", "folder-range-"+step[4]+"-000512")
					record, re := os.ReadFile(path)
					var rec struct {
						Status  string
						Ordinal int
						Receipt ref
					}
					if re != nil || json.Unmarshal(record, &rec) != nil || rec.Status != "CAPTURED" || rec.Ordinal != 512 || rec.Receipt.ID == "" {
						t.Fatal("missing terminal receipt", re, string(record))
					}
					t.Logf("terminal supply %s sha256:%x; committed receipt %s", names[8192], sha256.Sum256([]byte(files[names[8192]])), rec.Receipt.ID)
					if err != nil {
						t.Fatal("terminal handoff", err, string(body))
					}
					if _, err = run(step); err == nil {
						t.Fatal("terminal replay")
					}
					t.Logf("handoff: %s", body)
					verifyStrict513Export(t, exe, cmd.Env, step, body, record, starts, files, 513)
					return
				}
				if v.Status == "CAPTURED_PREFIX_NO_NEXT_AUTHORITY" {
					if ord < 1 {
						t.Fatal("second service missing")
					}
					if lifetime {
						read, ok := post.NativePrep.Cursor.LookupQuote(uint64(ord + 1))
						next := is.LookupHeadControl + read
						if !ok || acq > 64<<20 || next > 64<<20 || next <= 64<<20-acq {
							t.Fatal("not a lifetime-only refusal", acq, next)
						}
						wouldBe := censusOwnerArgv(argv[7], "prepared-range", argv[4], v.Head)
						if _, e := run(wouldBe); e == nil || readPrice().Used != used {
							t.Fatal("lifetime exhausted head accepted or charged")
						}
						after, err := os.ReadDir(starts)
						if err != nil || len(after) != len(peers) {
							t.Fatal("lifetime refusal started peer", err)
						}
						t.Logf("next lookup=%d lifetime remaining=%d", next, 64<<20-acq)
					} else if acq <= 64<<20 || d == 0 && ord != 511 {
						t.Fatal("unexpected terminal prefix", ord, acq)
					}
					t.Logf("stopped after %d captures, %d peer starts, cumulative acquisition=%d, job remaining=%v", ord+1, len(peers), acq, remainingJob())
					return
				}
			}

			return
		}
		b, err := run(adv)
		if err != nil || json.Unmarshal(b, &v) != nil {
			t.Fatal("prepare first", err, string(b))
		}
		u2, d2, rows, tail, next := read()
		if rows < 1 || rows > 128 || u2 <= u || d != d2 || tail.Bytes <= 0 {
			t.Fatal("invalid preparation", rows, u, u2, d, d2)
		}
		if _, e := run(adv); e == nil {
			t.Fatal("stale head replay")
		}
		page, e := os.ReadFile(filepath.Join(adv[7], "folder-prepared-page-"+tail.ID+".json"))
		var p struct {
			Members []struct {
				File   struct{ Path string }
				Digest [32]byte
			}
		}
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(page)) != tail.ID || json.Unmarshal(page, &p) != nil || len(p.Members) != rows {
			t.Fatal("page digest")
		}
		for _, m := range p.Members {
			if body, ok := files[m.File.Path]; !ok || sha256.Sum256([]byte(body)) != m.Digest {
				t.Fatal("wrong digest", m.File.Path)
			}
		}
		adv = v.Operations["prepare-source-page"]
		b, err = run(adv)
		if err != nil || json.Unmarshal(b, &v) != nil {
			t.Fatal("prepare second", err, string(b))
		}
		u3, d3, rows3, tail3, next3 := read()
		if u3 <= u2 || d3 != d || rows3 <= rows || rows3-rows > 128 {
			t.Fatal("second head", u3, d3, rows3)
		}
		bp, err := os.ReadFile(filepath.Join(adv[7], "folder-prepared-page-"+tail3.ID+".json"))
		var pp struct {
			Previous ref
			Members  []struct {
				File   struct{ Path string }
				Digest [32]byte
			}
		}
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(bp)) != tail3.ID || json.Unmarshal(bp, &pp) != nil || pp.Previous != tail || len(pp.Members) != rows3-rows {
			t.Fatal("broken page chain")
		}
		names := make([]string, 0, len(files))
		for n := range files {
			names = append(names, n)
		}
		slices.Sort(names)
		for i, m := range pp.Members {
			if m.File.Path != names[rows+i] || m.Digest != sha256.Sum256([]byte(files[m.File.Path])) {
				t.Fatal("wrong planned identity", m.File.Path)
			}
		}
		t.Logf("second page: rows %d, encoded %d, cumulative Used %d", len(pp.Members), len(bp), u3)
		next = next3
		adv = v.Operations["prepare-source-page"]
		path := filepath.Join(adv[7], "folder-native-run-"+next.ID+".json")
		orig, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, []byte("corrupt"), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = run(adv); e == nil {
			t.Fatal("corrupt page accepted")
		}
		if e = os.WriteFile(path, orig, 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = run(adv); e == nil {
			t.Fatal("spent retry")
		}
		peers, e := os.ReadDir(starts)
		if e != nil || len(peers) != 0 {
			t.Fatal("prep started peer")
		}
		t.Logf("513 ranges, prepared %d identities, %d encoded bytes; Used %d -> %d; deadline %d unchanged; stale/corrupt/restored refused", rows, len(page), u, u2, d)
		return
	}
	var yielded struct {
		Status     string
		Operations map[string][]string
	}
	if e == nil && json.Unmarshal(raw, &yielded) == nil && yielded.Status == "READY_NEXT_RANGE" {
		next := yielded.Operations["next-range"]
		if len(next) != 8 || next[0] != "lsp-trace" || next[3] != "next-range" {
			t.Fatal("missing genuine next-range command", string(raw))
		}
		count := func() int {
			v, e := os.ReadDir(starts)
			if e != nil {
				t.Fatal(e)
			}
			return len(v)
		}
		if os.Getenv("CENSUS_TEST_ORDERED_SCALE") == "1" {
			var h struct {
				Content struct {
					Enumeration struct {
						Batches int
						Closed  bool
					}
					IndexWindows struct{ OrderedReadback uint64 }
					Used, Work   uint64
					TwoRange     struct {
						Debit    uint64
						Snapshot struct{ ID string }
					}
				}
			}
			b, err := os.ReadFile(filepath.Join(next[7], "inventory-run-"+next[4]+".json"))
			if err != nil || json.Unmarshal(b, &h) != nil || !h.Content.Enumeration.Closed || h.Content.Enumeration.Batches <= 820 || h.Content.IndexWindows.OrderedReadback == 0 {
				t.Fatal("not large verified owner", err, h)
			}
			manifest, err := os.ReadFile(filepath.Join(next[7], "folder-frozen-"+h.Content.TwoRange.Snapshot.ID+".json"))
			var m struct {
				Snapshot struct {
					NativeOrder struct{ Members, Ranges, SourceDebit, StageDebit, StageReserved, ScanDebit, ScanBytes, WrittenBytes, ReadBytes uint64 }
					Pages       []struct {
						ID    string
						Bytes int
					}
				}
			}
			if err != nil || json.Unmarshal(manifest, &m) != nil {
				t.Fatal("no frozen manifest", err)
			}
			var names []string
			for f := range files {
				names = append(names, f)
			}
			slices.Sort(names)
			offset := 0
			for i, ref := range m.Snapshot.Pages {
				b, e := os.ReadFile(filepath.Join(next[7], "folder-frozen-page-"+ref.ID+".json"))
				var page struct {
					Ordinal int
					Members []struct {
						File     struct{ Path, URI, LanguageID string }
						Size     uint32
						Eligible bool
						Digest   [32]byte
					}
				}
				if e != nil || len(b) != ref.Bytes || fmt.Sprintf("%x", sha256.Sum256(b)) != ref.ID || json.Unmarshal(b, &page) != nil || page.Ordinal != i || len(page.Members) != 16 {
					t.Fatal("invalid frozen page", i, e)
				}
				for _, m := range page.Members {
					f := m.File
					if offset >= len(names) || names[offset] != f.Path || f.URI != (&url.URL{Scheme: "file", Path: filepath.Join(ws, f.Path)}).String() || m.Digest != sha256.Sum256([]byte(files[f.Path])) || m.Size != uint32(len(files[f.Path])) || m.Eligible != strings.HasSuffix(f.Path, ".go") {
						t.Fatal("wrong frozen source or order", i, f)
					}
					offset++
				}
			}
			if offset != len(files) {
				t.Fatal("missing frozen suffix")
			}
			p := m.Snapshot.NativeOrder
			var source uint64
			for _, body := range files {
				source += 4 * uint64(max(1, len(body))+1)
			}
			const continuation = 8*(64<<10) + 12*(16<<10) + 4*(16<<10) + 12*(4<<10) + (64 << 10) + 4*(16<<10) + (80 << 10)
			if p.Ranges != 3 || p.Members != uint64(len(files)) || p.StageReserved != uint64(h.Content.Enumeration.Batches)<<20 || p.StageDebit == 0 || p.StageDebit > p.StageReserved || p.ScanDebit == 0 || p.SourceDebit != source || h.Content.Work != 32*h.Content.Used || h.Content.TwoRange.Debit != (4<<20)+continuation+source || len(m.Snapshot.Pages) != 3 {
				t.Fatal("wrong frozen accounting", h.Content, m)
			}
			t.Logf("large branch %d retained segments; staged %+v freeze debit=%d cumulative Used=%d next=%q", h.Content.Enumeration.Batches, p, h.Content.TwoRange.Debit, h.Content.Used, next)
			if err = os.WriteFile(filepath.Join(ws, "000-late.go"), []byte("package late"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		checkSupply(0)
		if count() != 1 {
			t.Fatal("Start did not yield after exactly one serviced range")
		}
		if mode == "process" && os.Getenv(enumFixture) == "" {
			peerLogs, err := os.ReadDir(logDir)
			if err != nil || len(peerLogs) != 1 {
				t.Fatal("first peer failed to service")
			}
			b, err := os.ReadFile(filepath.Join(logDir, peerLogs[0].Name()))
			var calls []peerRequest
			if err != nil || json.Unmarshal(b, &calls) != nil {
				t.Fatal("missing first peer traffic")
			}
			seen := map[string]bool{}
			for _, q := range calls {
				if q.Method == "textDocument/documentSymbol" {
					var req struct{ TextDocument struct{ URI string } }
					if json.Unmarshal(q.Params, &req) != nil {
						t.Fatal("invalid document request")
					}
					seen[filepath.Base(req.TextDocument.URI)] = true
				}
			}
			if len(seen) != 16 || seen["price.go"] {
				t.Fatal("first process touched wrong membership", seen)
			}
			for path := range files {
				if path != "price.go" && !seen[path] {
					t.Fatal("missing first range source", path)
				}
			}
		}
		runNext := func() ([]byte, error) {
			child := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, next[1:]...)...)
			child.Env = cmd.Env
			if kind := os.Getenv("CENSUS_TEST_PREPARE_SITE"); kind != "" && ((kind != "all" && kind != "disconnect") || count() == 1) {
				child.Env = append(slices.Clone(cmd.Env), "CENSUS_TEST_OUTGOING_DISPOSITION="+os.Getenv("CENSUS_TEST_OUTGOING_DISPOSITION"), "CENSUS_TEST_FAILED_PREPARE_KIND="+kind, "CENSUS_TEST_FAILED_PREPARE_LOG="+failureLog)
			}
			if arm := os.Getenv("CENSUS_TEST_P1_CLEANUP"); arm == "held" || arm == "no-ack" {
				child.Env = append(slices.Clone(cmd.Env), "INDEXED_STDERR_FIXTURE="+arm)
			}
			child.Stderr = &diag
			if t.Name() == "TestDenseReferenceLauncherExport" {
				child.Stderr = io.MultiWriter(&diag, os.Stderr)
			}
			return child.Output()
		}
		status := yielded.Operations["status"]
		if len(status) != 7 {
			t.Fatal("no advertised status")
		}
		statusCmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, status[1:]...)...)
		statusCmd.Env = cmd.Env
		sb, se := statusCmd.Output()
		var view struct {
			Operations     map[string][]string
			TaskID, Status string
		}
		if se != nil || json.Unmarshal(sb, &view) != nil || view.Status != "READY_NEXT_RANGE" || view.TaskID != "" || !slices.Equal(view.Operations["next-range"], next) || len(view.Operations) != 2 {
			t.Fatal("no exact lost-reply recovery", se, string(sb))
		}
		for _, pat := range []string{"inventory-output-*", "folder-range-seal-*"} {
			paths, err := filepath.Glob(filepath.Join(next[7], "durable", pat))
			if err != nil || len(paths) != 0 {
				t.Fatal("interim result", paths, err)
			}
		}
		if os.Getenv("CENSUS_TEST_ORDERED_DRIFT") == "1" {
			path := filepath.Join(ws, "s015.go")
			before := []byte(files["s015.go"])
			changed := bytes.Clone(before)
			changed[0] ^= 1
			if err := os.WriteFile(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
			if b, e := runNext(); e == nil || len(b) != 0 || count() != 1 {
				t.Fatal("future drift reached peer/task", e, count())
			}
			if e := os.WriteFile(path, before, 0600); e != nil {
				t.Fatal(e)
			}
			if _, e := runNext(); e == nil || count() != 1 {
				t.Fatal("restoration replayed spent head")
			}
			return
		}
		if cut := os.Getenv("CENSUS_TEST_BETWEEN_RANGES"); cut == "expired" {
			head, err := os.ReadFile(filepath.Join(next[7], "inventory-run-"+next[4]+".json"))
			var env struct {
				Content struct{ TwoRange struct{ Deadline int64 } }
			}
			if err != nil || json.Unmarshal(head, &env) != nil {
				t.Fatal(err)
			}
			wait := time.Until(time.Unix(0, env.Content.TwoRange.Deadline))
			if wait <= 0 || wait > 180*time.Second {
				t.Fatal("unexpected absolute deadline", wait)
			}
			time.Sleep(wait + time.Millisecond*20)
			if _, err := runNext(); err == nil || count() != 1 {
				t.Fatal("expired job started a peer")
			}
			return
		} else if cut == "kill" {
			killer := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, next[1:]...)...)
			killer.Env = cmd.Env
			if err := killer.Start(); err != nil {
				t.Fatal(err)
			}
			for count() != 2 && ctx.Err() == nil {
				time.Sleep(10 * time.Millisecond)
			}
			if ctx.Err() != nil || killer.Process.Kill() != nil {
				t.Fatal("second peer did not start")
			}
			err := killer.Wait()
			var killed *exec.ExitError
			if !errors.As(err, &killed) || killed.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatal(err)
			}
			if _, err := runNext(); err == nil || count() != 2 {
				t.Fatal("post-kill claim replay")
			}
			return
		} else if cut != "" {
			path := filepath.Join(ws, "price.go")
			if cut != "drift" {
				path = filepath.Join(next[7], "durable", "folder-range-"+next[4]+"-000000")
			}
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if cut == "missing" {
				err = os.Remove(path)
			} else {
				different := bytes.Clone(original)
				different[len(different)/2] ^= 1
				err = os.WriteFile(path, different, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, e := runNext(); e == nil || count() != 1 {
				t.Fatal("bad prefix or source admitted", cut, e, count())
			}
			if err = os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			if _, e := runNext(); e == nil || count() != 1 {
				t.Fatal("restoration revived spent claim", cut)
			}
			t.Log(cut, "refused before second peer; restored input cannot retry")
			return
		}
		verified := 0
		claimed := map[string]bool{}
		for serviced := 2; ; serviced++ {
			if claimed[next[5]] {
				t.Fatal("duplicate successor", next)
			}
			claimed[next[5]] = true
			raw, e = runNext()
			if kind := os.Getenv("CENSUS_TEST_PREPARE_SITE"); serviced == 2 && (kind == "all" || kind == "disconnect") {
				b, err := os.ReadFile(failureLog)
				if err != nil {
					t.Fatal(err)
				}
				lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
				if len(lines) != 5 {
					t.Fatal("expected five attempted requests", len(lines))
				}
				for i, line := range lines {
					var q struct{ TextDocument struct{ URI string } }
					if json.Unmarshal(line, &q) != nil || filepath.Base(q.TextDocument.URI) != fmt.Sprintf("s%03d.go", 16+i) {
						t.Fatal("misbound failed request", i)
					}
				}
				if kind == "disconnect" {
					var r struct {
						Status            string
						ConfirmedProgress struct{ Spent, Captured int }
					}
					parts := strings.Split(strings.TrimSpace(diag.String()), "\n")
					if e == nil || len(raw) != 0 || count() != 2 || json.Unmarshal([]byte(parts[len(parts)-1]), &r) != nil || r.Status != "PARTIAL" || r.ConfirmedProgress.Spent != 2 || r.ConfirmedProgress.Captured != 1 {
						t.Fatal("disconnect did not stop partition", diag.String())
					}
					return
				}
			}
			if kind := os.Getenv("CENSUS_TEST_PREPARE_SITE"); kind == "standard" || kind == "custom" || kind == "stop-no-item" || kind == "stop-category" {
				if e == nil || len(raw) != 0 || count() != 2 {
					t.Fatal("expected refused p1", e)
				}
				if kind == "stop-no-item" || kind == "stop-category" {
					parts := strings.Split(strings.TrimSpace(diag.String()), "\n")
					var r struct {
						Status            string
						ConfirmedProgress struct{ Next, Spent, Captured int }
						Refusal           struct {
							Acquisition struct {
								Stop string `json:"folder_stop"`
							}
						}
					}
					want := "NO_ITEM_IN_FAILED_PREPARE_CHECK"
					if kind == "stop-category" {
						want = "SERVER_CATEGORY_NOT_ADMITTED"
					}
					if json.Unmarshal([]byte(parts[len(parts)-1]), &r) != nil || r.Status != "PARTIAL" || r.ConfirmedProgress.Next != 1 || r.ConfirmedProgress.Spent != 2 || r.ConfirmedProgress.Captured != 1 || r.Refusal.Acquisition.Stop != want {
						t.Fatal("wrong folder stopping condition", diag.String())
					}
					kind = "standard" // both arms share the identical first server error
				}
				checkFirstFailedPrepareSite(t, kind, failureLog, diag.String(), next)
				return
			}
			if arm := os.Getenv("CENSUS_TEST_P1_CLEANUP"); arm != "" {
				checkContinuationPeerCleanup(t, arm, next, count(), raw, e, diag.String())
				return
			}
			checkSupply(serviced - 1)
			if count() != serviced || (e != nil && mode != "process-capped" && mode != "process-packets-capped" && mode != "process-prep35") {
				t.Fatal("next-range", serviced, e, count(), diag.String())
			}
			var v struct {
				Status     string
				Operations map[string][]string
			}
			for e == nil && json.Unmarshal(raw, &v) == nil && v.Status == "VERIFY_FROZEN_PREFIX" {
				verify := v.Operations["verify-ranges"]
				if len(verify) != 8 || verify[3] != "verify-ranges" || verify[4] != next[4] || verify[7] != next[7] {
					t.Fatal("invalid verification operation", verify)
				}
				next = verify
				if verified == 0 {
					sc := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, status[1:]...)...)
					sc.Env = cmd.Env
					sb, err := sc.Output()
					var visible struct {
						Status, TaskID string
						Operations     map[string][]string
					}
					if err != nil || json.Unmarshal(sb, &visible) != nil || visible.Status != "VERIFY_FROZEN_PREFIX" || visible.TaskID != "" || len(visible.Operations) != 2 || !slices.Equal(visible.Operations["verify-ranges"], verify) {
						t.Fatal("status did not recover verification only", string(sb), err)
					}
				}
				if os.Getenv("CENSUS_TEST_FINAL_VERIFY_CUT") == "document" {
					paths, err := filepath.Glob(filepath.Join(next[7], "partition-"+next[4]+"-000000", "census-original-*-0000"))
					if err != nil || len(paths) == 0 {
						t.Fatal("missing original", err)
					}
					b, err := os.ReadFile(paths[0])
					if err != nil || len(b) == 0 {
						t.Fatal("unreadable original", err)
					}
					b[0] ^= 1
					if err = os.WriteFile(paths[0], b, 0600); err != nil {
						t.Fatal(err)
					}
					if rb, err := runNext(); err == nil || len(rb) != 0 || count() != serviced {
						t.Fatal("substitution not refused")
					}
					path := filepath.Join(next[7], "inventory-run-"+next[4]+".json")
					before, err := os.ReadFile(path)
					var h struct {
						Content struct {
							TwoRange struct {
								Stage string
								Audit struct{ Supplement uint64 }
							}
						}
					}
					if err != nil || json.Unmarshal(before, &h) != nil || h.Content.TwoRange.Stage != "VERIFY_SPENT" || h.Content.TwoRange.Audit.Supplement == 0 {
						t.Fatal("missing spent document reservation", err)
					}
					b[0] ^= 1
					if err = os.WriteFile(paths[0], b, 0600); err != nil {
						t.Fatal(err)
					}
					if rb, err := runNext(); err == nil || len(rb) != 0 || count() != serviced {
						t.Fatal("restoration revived spent audit")
					}
					after, err := os.ReadFile(path)
					if err != nil || !bytes.Equal(before, after) {
						t.Fatal("stale replay changed head", err)
					}
					return
				}
				if cut := os.Getenv("CENSUS_TEST_FINAL_VERIFY_CUT"); cut == "kill" || cut == "before" {
					if cut == "before" {
						if err := os.Remove(filepath.Join(next[7], "durable", "folder-range-"+next[4]+"-000000")); err != nil {
							t.Fatal(err)
						}
					} else {
						cmd.Env = append(cmd.Env, "CENSUS_TEST_DROP_VERIFY_CLAIM=1")
					}
					rb, err := runNext()
					if err == nil || len(rb) != 0 || count() != serviced {
						t.Fatal("unverified work appeared", err, string(rb))
					}
					if cut == "kill" {
						var ex *exec.ExitError
						if !errors.As(err, &ex) || ex.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
							t.Fatal("expected killed claim", err)
						}
					}
					if cut == "kill" {
						cmd.Env = cmd.Env[:len(cmd.Env)-1]
					}
					if rb, err = runNext(); err == nil || len(rb) != 0 || count() != serviced {
						t.Fatal("spent audit replay", err)
					}
					return
				}
				verified++
				raw, e = runNext()
				if e != nil || count() != serviced {
					t.Fatal("verification failed or started peer", e, count(), diag.String())
				}
				if _, err := runNext(); err == nil || count() != serviced {
					t.Fatal("verification claim replayed")
				}
				v.Operations = nil
			}
			if e != nil || json.Unmarshal(raw, &v) != nil || v.Status != "READY_NEXT_RANGE" {
				break
			}
			if cut := os.Getenv("CENSUS_TEST_FINAL_VERIFY_CUT"); (cut == "after-page" || cut == "after-witness") && verified > 0 {
				next = v.Operations["next-range"]
				path := filepath.Join(next[7], "folder-verified-"+next[4]+"-000000")
				if cut == "after-page" {
					var w struct{ Page struct{ ID string } }
					b, err := os.ReadFile(path)
					if err != nil || json.Unmarshal(b, &w) != nil || w.Page.ID == "" {
						t.Fatal(err)
					}
					path = filepath.Join(next[7], "folder-frozen-page-"+w.Page.ID+".json")
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				b, err := runNext()
				if err == nil || len(b) != 0 || count() != serviced+1 {
					t.Fatal("changed input crossed semantic boundary", cut, err, string(b), count())
				}
				if _, err = runNext(); err == nil || count() != serviced+1 {
					t.Fatal("final range replay")
				}
				return
			}
			adv := v.Operations["next-range"]
			if len(adv) != 8 || adv[4] != next[4] || adv[7] != next[7] || adv[3] != "next-range" {
				t.Fatal("bad next command", adv)
			}
			if serviced == 2 {
				if _, err := runNext(); err == nil || count() != 2 {
					t.Fatal("intermediate predecessor replay")
				}
			}
			next = adv
			if cut := os.Getenv("CENSUS_TEST_INTERMEDIATE_TAMPER"); cut != "" && serviced == 2 {
				path := filepath.Join(next[7], "durable", "folder-range-"+next[4]+"-000001")
				if cut == "page" {
					paths, err := filepath.Glob(filepath.Join(next[7], "folder-frozen-page-*.json"))
					if err != nil || len(paths) != 3 {
						t.Fatal("expected three source pages", paths)
					}
					path = ""
					for _, f := range paths {
						b, e := os.ReadFile(f)
						var page struct{ Ordinal int }
						if e != nil || json.Unmarshal(b, &page) != nil {
							t.Fatal(e)
						}
						if page.Ordinal == 2 {
							path = f
							break
						}
					}
				}
				orig, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path, []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err = runNext(); err == nil || count() != 2 {
					t.Fatal("tamper admitted third peer")
				}
				if err = os.WriteFile(path, orig, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err = runNext(); err == nil || count() != 2 {
					t.Fatal("restoration revived spent third claim")
				}
				return
			}
		}
		if mode == "process-sparse48" && len(claimed) != 2 || mode == "process-sparse600" && len(claimed) != 37 {
			t.Fatal("wrong fresh consumer count", len(claimed))
		}
		n := count()
		if _, err := runNext(); err == nil || count() != n {
			t.Fatal("stale command replayed")
		}
		if want := (expectedAuditWindows(mode)); want >= 0 && verified != want {
			t.Fatalf("verification windows: got %d want %d", verified, want)
		}
		t.Logf("%d independent verification windows", verified)
		t.Logf("Start one peer, %d fresh ordinal consumers, %d total peer starts", len(claimed), n)
	} else if mode == "process-sparse600" && os.Getenv("CENSUS_REQUIRE_SPARSE600_RESUME") == "1" {
		n, _ := os.ReadDir(starts)
		t.Fatalf("strict resumable Start: wanted READY_NEXT_RANGE after one peer, got status=%q peers=%d err=%v", yielded.Status, len(n), e)
	} else if mode == "process" && os.Getenv(enumFixture) == "" && os.Getenv("CENSUS_TEST_ABC_SIZE") != "one" || mode == "process-sparse48" {
		t.Fatal("bare two-range start did not yield", e, string(raw), diag.String())
	}
	if verifyEnumerationBoundary(t, ws, files, raw, e, diag.String(), logDir) {
		return
	}

	if mode == "process-capped" {
		var owner struct{ RunID, Store string }
		var payload json.RawMessage
		dec := json.NewDecoder(strings.NewReader(diag.String()))
		if e == nil || len(raw) != 0 || dec.Decode(&owner) != nil || owner.RunID == "" || dec.Decode(&payload) != nil {
			t.Fatal("expected pre-task capacity refusal", e, string(raw), diag.String())
		}
		var d struct {
			Operation, Status, Action, Reason, RunID, Scope, Schema string
			RunSpent                                                uint64
			Ordinal                                                 int
			Metrics                                                 *ai.CapacityMetrics
		}
		err := json.Unmarshal(payload, &d)
		if os.Getenv("PINNED_SEAL_SHORT") != "" {
			dir := filepath.Join(owner.Store, "durable")
			readUsed := func(path string) uint64 {
				t.Helper()
				raw, e := os.ReadFile(path)
				var row struct{ Used uint64 }
				if e != nil || json.Unmarshal(raw, &row) != nil || row.Used == 0 {
					t.Fatal("missing committed receipt", path, e)
				}
				return row.Used
			}
			captured := readUsed(filepath.Join(dir, "folder-range-"+owner.RunID+"-000001"))
			spent := captured
			status := "NOT_CLAIMED"
			seal := filepath.Join(dir, "folder-range-seal-"+owner.RunID)
			if os.Getenv("PINNED_SEAL_SHORT") == "boundary" {
				if _, e = os.Stat(seal); !os.IsNotExist(e) {
					t.Fatal("refused seal wrote journal", e)
				}
			} else {
				spent = readUsed(seal)
				status = "SPENT_NO_SUCCESSOR"
				if spent <= captured {
					t.Fatal("seal is not spent")
				}
			}
			m := d.Metrics
			if err != nil || d.Schema != "lsp-trace.range-seal-refusal.v1" || d.Scope != "RUN" || d.RunSpent != spent || d.Operation != "range_membership_seal" || d.Status != status || d.RunID != owner.RunID || d.Reason != "CAPACITY_BYTES" || d.Action != "STOP" || m == nil || m.Limit != 10000000 || m.Spent != spent || m.Unit != "bytes" || m.Available != m.Limit-m.Spent || m.Protected <= m.Available || m.Deficit != m.Protected-m.Available {
				t.Fatal("inaccurate seal refusal", string(payload))
			}
			for _, pattern := range []string{"inventory-run-*", "inventory-accepted-*", "inventory-output-*"} {
				matches, e := filepath.Glob(filepath.Join(dir, pattern))
				if e != nil || len(matches) != 0 {
					t.Fatal("seal published prefix", matches, e)
				}
			}
			t.Logf("%s: spent=%d need=%d deficit=%d", status, spent, m.Protected, m.Deficit)
			return
		}
		if err != nil || d.Operation != "range_capture" || d.Status != "NOT_CLAIMED" || d.Ordinal != 1 || d.RunID != owner.RunID || d.Reason != "CAPACITY_BYTES" || d.Metrics == nil || d.Metrics.Limit != 10000000 || d.Metrics.Protected <= d.Metrics.Available || d.Metrics.Spent == 0 || d.Action != "STOP" {
			t.Fatal("not an explicit byte deficit", string(payload), err)
		}
		// The preceding range is durable; the refused range must not have a claim.
		for i := 0; i < 2; i++ {
			path := filepath.Join(owner.Store, "durable", fmt.Sprintf("folder-range-%s-%06d", owner.RunID, i))
			b, e := os.ReadFile(path)
			if i == 0 {
				var rec struct {
					Status string
					Used   uint64
				}
				if e != nil || json.Unmarshal(b, &rec) != nil || rec.Status != "CAPTURED" || rec.Used != d.Metrics.Spent {
					t.Fatal("missing paid prefix", e)
				}
			} else if !os.IsNotExist(e) {
				t.Fatal("refusal wrote claim", e)
			}
		}
		for _, pattern := range []string{"inventory-run-*", "inventory-accepted-*", "inventory-output-*"} {
			matches, err := filepath.Glob(filepath.Join(owner.Store, "durable", pattern))
			if err != nil || len(matches) != 0 {
				t.Fatal("refused completion published state", matches, err)
			}
		}
		peers, err := os.ReadDir(logDir)
		if err != nil || len(peers) != 2 {
			t.Fatal("wrong provider starts", err, len(peers))
		}
		t.Logf("before first task: spent=%d available=%d protected=%d deficit=%d", d.Metrics.Spent, d.Metrics.Available, d.Metrics.Protected, d.Metrics.Deficit)
		return
	}
	if e != nil && mode == "process-prep35" {
		for _, m := range []string{"partition-*/observation.json", "durable/inventory-preparation-source-*.json", "durable/inventory-evidence-*.json", "durable/inventory-state-*.json", "durable/inventory-run-*"} {
			paths, _ := filepath.Glob(filepath.Join(home, "Library/Application Support/lsp-trace/census/durable-quota-v1", m))
			t.Log(m, len(paths))
		}
	}
	if e != nil {
		t.Fatal(e, diag.String())
	}
	ranges := 2
	if os.Getenv("CENSUS_TEST_ABC_SIZE") == "one" {
		ranges = 1
	}
	if sources > 0 {
		ranges = (sources + 16) / 16
	}
	entries, e := os.ReadDir(logDir)
	if e != nil || len(entries) != ranges {
		t.Fatal("wrong synthetic peer count", ranges, entries, e)
	}
	issued := make([][]folderInventoryReply, ranges)
	for _, entry := range entries {
		b, e := os.ReadFile(filepath.Join(logDir, entry.Name()))
		var rows []peerRequest
		if e != nil || json.Unmarshal(b, &rows) != nil {
			t.Fatal("peer log", e)
		}
		seenDocs := map[string]bool{}
		docs := 0
		for _, q := range rows {
			if q.Method == "textDocument/documentSymbol" {
				var params struct{ TextDocument struct{ URI string } }
				if json.Unmarshal(q.Params, &params) != nil || params.TextDocument.URI == "" || seenDocs[params.TextDocument.URI] {
					t.Fatal("duplicate or missing document supply", q)
				}
				seenDocs[params.TextDocument.URI] = true
				docs++
			}
		}
		i := 0
		if sources > 0 {
			i = -1
			for _, q := range rows {
				if q.Method != "textDocument/documentSymbol" {
					continue
				}
				var p struct{ TextDocument struct{ URI string } }
				json.Unmarshal(q.Params, &p)
				file := filepath.Base(p.TextDocument.URI)
				var k int
				r := 0
				if file != "go.mod" {
					if _, e := fmt.Sscanf(file, "s%03d.go", &k); e != nil {
						t.Fatal(file)
					}
					r = (k + 1) / 16
				}
				if i >= 0 && i != r {
					t.Fatal("foreign document", file)
				}
				i = r
			}
			if i < 0 || docs != min(16, sources+1-i*16) {
				t.Fatal("wrong document requests", i, docs)
			}
		} else if ranges == 1 {
			if docs != len(files) {
				t.Fatal("incomplete single range", docs, len(files))
			}
		} else if docs == 1 {
			if mode == "process" && !seenDocs[(&url.URL{Scheme: "file", Path: filepath.Join(ws, "price.go")}).String()] {
				t.Fatal("fresh consumer did not service only price.go", seenDocs)
			}
			i = 1
		} else if docs != 16 {
			t.Fatal("unexpected serviced range", docs)
		}
		if issued[i] != nil {
			t.Fatal("duplicate provider for range", i)
		}
		for _, q := range rows {
			issued[i] = append(issued[i], folderInventoryReply{method: q.Method, id: q.ID, params: q.Params})
		}
	}
	if mode == "process-spent" {
		verifySpentFolder(t, exe, raw)
		return
	}
	if mode == "process-limit-progress" {
		variant = "heavy-capped"
	}
	if mode == "process-corrupt-view" {
		variant = "corrupt-view"
	}
	if mode == "process-heavy" {
		variant = "heavy"
	}
	if e := os.Remove(peer); e != nil {
		t.Fatal(e)
	}
	if mode == "process-prep35" {
		var first ai.DurableTask
		if json.Unmarshal(raw, &first) != nil || first.Packets != uint64(ranges) {
			t.Fatal("missing paid range packets", first.Packets)
		}
		dir := filepath.Join(home, "Library/Application Support/lsp-trace/census/durable-quota-v1/durable")
		var used uint64
		var last struct {
			ID    string
			Bytes int
		}
		for i := 0; i < ranges; i++ {
			content, e := os.ReadFile(filepath.Join(dir, fmt.Sprintf("folder-range-%s-%06d", first.RunID, i)))
			var row struct {
				Before, Used            uint64
				Status                  string
				Ordinal                 int
				Deadline, OwnerDeadline int64
				Previous, Receipt       struct {
					ID    string
					Bytes int
				}
			}
			if e != nil || json.Unmarshal(content, &row) != nil || row.Status != "CAPTURED" || row.Ordinal != i || row.Previous != last || row.Before != used || row.Used <= used || row.Used-used > 64<<20 || row.Deadline != first.RunDeadlineUnixNano || row.OwnerDeadline <= 0 {
				t.Fatal("bad range custody", i, e)
			}
			used, last = row.Used, row.Receipt
		}
		content, e := os.ReadFile(filepath.Join(dir, "folder-range-seal-"+first.RunID))
		var journal struct {
			Used uint64
			Last struct {
				ID    string
				Bytes int
			}
		}
		if e != nil || json.Unmarshal(content, &journal) != nil || journal.Last != last || journal.Used != first.Used || first.Used <= used || first.Work != first.Used*32 {
			t.Fatal("first task did not inherit paid seal", e, journal.Used, first.Used)
		}
		if e := os.RemoveAll(ws); e != nil {
			t.Fatal(e)
		}
	}
	if os.Getenv("CENSUS_TEST_PREPARE_SITE") == "single" {
		b, err := os.ReadFile(failureLog)
		var q struct {
			TextDocument struct{ URI string }
			Position     struct{ Line, Character int }
		}
		if err != nil || json.Unmarshal(b, &q) != nil || filepath.Base(q.TextDocument.URI) != "s016.go" || q.Position.Line != 1 || q.Position.Character != 5 {
			t.Fatal("expected exactly one bound failed request", err)
		}
	}
	verifyScopedRanges(t, ws, home, files, issued, raw, variant)
	if os.Getenv("CENSUS_TEST_ABC_SIZE") == "one" {
		peers, err := os.ReadDir(starts)
		if err != nil || len(peers) != 1 {
			t.Fatal("spent operation started another peer", peers, err)
		}
	}
}

// An accepted claim whose semantic body fails must not be repaired by replay.
func verifySpentFolder(t *testing.T, exe string, first []byte) {
	t.Helper()
	var task ai.DurableTask
	if json.Unmarshal(first, &task) != nil || task.Phase != "Describe" {
		t.Fatal("missing task")
	}
	invoke := func(op string, body []byte, success bool) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		args := task.Contract.Operations[op]
		cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, args[1:]...)...)
		cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
		cmd.Stdin = bytes.NewReader(body)
		out, e := cmd.Output()
		if (e == nil) != success || (!success && len(out) != 0) {
			t.Fatal(op, e, string(out))
		}
		return out
	}
	invoke("submit", []byte("{}\n"), false)
	spent := invoke("current_task", nil, true)
	var v ai.DurableTask
	if json.Unmarshal(spent, &v) != nil || v.TaskID != task.TaskID || v.Status != "UNCERTAIN_SPENT" || v.Used <= task.Used || v.Work != v.Used*32 {
		t.Fatal("claim not preserved", v.Status, v.Used)
	}
	invoke("submit", []byte(task.Contract.Example), false)
	invoke("result", nil, false)
	if !bytes.Equal(spent, invoke("current_task", nil, true)) {
		t.Fatal("replayed interrupted claim")
	}
}

// Keep the writer open. The read end becomes non-readable only after the child
// consumed the prefix; EOF and hence an admissible submission cannot occur.
func interruptPartialSubmit(t *testing.T, exe string, argv []string) {
	t.Helper()
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	defer w.Close()
	if _, e = w.Write([]byte("{")); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...)...)
	cmd.Stdin = r
	cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	fds := []unix.PollFd{{Fd: int32(r.Fd()), Events: unix.POLLIN}}
	for {
		ready, e := unix.Poll(fds, 0)
		if e == unix.EINTR && ctx.Err() == nil {
			continue
		}
		if e != nil || ctx.Err() != nil {
			t.Fatal("partial input not consumed", e, ctx.Err())
		}
		if ready == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if e := cmd.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	if e := cmd.Wait(); e == nil {
		t.Fatal("expected interrupted process")
	}
}

// Kill only in this subprocess test after the production handler has closed
// the store and is writing its successful response. No production failpoint.
type lostPrepareReply struct{}

func (lostPrepareReply) Write([]byte) (int, error) {
	if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
		return 0, err
	}
	select {}
}
func TestLostPreparationReplyProcess(t *testing.T) {
	if os.Getenv("PREP_LOST_REPLY_CHILD") == "" {
		t.Skip()
	}
	at := slices.Index(os.Args, "--")
	if at < 0 {
		t.Fatal("missing operation")
	}
	rc := runCensusDurable(os.Args[at+1:], os.Stdin, lostPrepareReply{}, os.Stderr)
	t.Fatal("expected kill during committed reply", rc)
}
func killPreparationBeforeReply(t *testing.T, exe string, argv []string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestLostPreparationReplyProcess$", "--"}, argv[3:]...)...)
	cmd.Env = append(os.Environ(), "PREP_LOST_REPLY_CHILD=1")
	out, e := cmd.Output()
	x, ok := e.(*exec.ExitError)
	if !ok || ctx.Err() != nil || x.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || len(out) != 0 {
		t.Fatal("not a killed reply", e, string(out))
	}
}

func TestFinalVerificationCuts(t *testing.T) {
	for _, cut := range []string{"before", "kill", "after-page", "after-witness", "document"} {
		t.Run(cut, func(t *testing.T) {
			t.Setenv("CENSUS_TEST_FINAL_VERIFY_CUT", cut)
			runMixedRelationshipFixture(t, "process-sparse48")
		})
	}
}

func expectedAuditWindows(mode string) int {
	switch mode {
	case "process-sparse48":
		return 1
	case "process-sparse600":
		return 10
	}
	return -1
}

// Keep the strict path on the exact same executable, consumer environment and store.
func verifyStrict513Export(t *testing.T, exe string, env, terminal []string, handoff, capture []byte, starts string, files map[string]string, expectedPeers int) {
	t.Helper()
	base := os.Getenv("CENSUS_STRICT_EXPORT_ARTIFACTS")
	if !filepath.IsAbs(base) {
		t.Fatal("set CENSUS_STRICT_EXPORT_ARTIFACTS to an absolute artifact parent outside fixture storage")
	}
	store, ownerRun := terminal[7], terminal[4]
	dest, err := os.MkdirTemp(base, "strict513-export-")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("strict export artifacts: %s", dest)
	retain := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dest, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	retain("terminal-response.json", handoff)
	retain("terminal-capture.json", capture)
	envWire, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	envDigest := fmt.Sprintf("%x", sha256.Sum256(envWire))
	provenance, err := os.OpenFile(filepath.Join(dest, "subprocess.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer provenance.Close()
	encode := json.NewEncoder(provenance)
	invoke := func(argv []string, input []byte) ([]byte, error) {
		out, err, provenanceErr := launchStrictExportChild(exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...), env, input, envDigest, fixtureRangeEmergencyWatchdog, encode, t.Logf)
		if provenanceErr != nil {
			t.Fatal(provenanceErr)
		}
		if os.Getenv("ORDINARY_V1_SYNTHETIC_STREAM") == "grammar" {
			for _, prefix := range []string{"fixture prospective upper=", "fixture stage fit="} {
				if bytes.HasPrefix(out, []byte(prefix)) {
					line, remaining, ok := bytes.Cut(out, []byte("\n"))
					if !ok {
						t.Fatal("unterminated fixture diagnostic")
					}
					t.Logf("paid fixture diagnostic: %s", line)
					if err := encode.Encode(map[string]any{"fixture_diagnostic": string(line), "argv": argv}); err != nil {
						t.Fatal(err)
					}
					out = remaining
				}
			}
		}
		return out, err
	}
	var advertisement struct {
		Head       string
		Operations map[string][]string
	}
	prepare := []string(nil)
	if json.Unmarshal(handoff, &advertisement) == nil {
		prepare = advertisement.Operations["prepare-describe"]
	}
	ownerPath := filepath.Join(store, "inventory-run-"+ownerRun+".json")
	before, err := os.ReadFile(ownerPath)
	if err != nil || len(prepare) != 8 || prepare[3] != "prepare-describe" || prepare[4] != ownerRun || prepare[5] != advertisement.Head || prepare[6] != "--store" || prepare[7] != store || advertisement.Head != fmt.Sprintf("sha256:%x", sha256.Sum256(before)) {
		t.Fatal("missing current advertised prepare-describe", prepare, err)
	}
	retain("owner-before.json", before)
	prepared, err := invoke(prepare, nil)
	var task ai.DurableTask
	if err != nil || json.Unmarshal(prepared, &task) != nil || task.RunID == "" || task.TaskID == "" || (task.Phase != "Describe" && task.Phase != "PrepareInputs") || task.Status != "PENDING" {
		t.Fatal("prepare-describe did not yield pending first task", err, string(prepared))
	}
	retain("prepared-task.json", prepared)
	type link struct{ RunID, TaskID string }
	var linked struct {
		Content struct {
			Status               string
			TerminalHandoffSpent bool
			FirstFolderLink      *link
		}
	}
	after, err := os.ReadFile(ownerPath)
	if err != nil || json.Unmarshal(after, &linked) != nil || linked.Content.Status != "LINKED" || !linked.Content.TerminalHandoffSpent || linked.Content.FirstFolderLink == nil || *linked.Content.FirstFolderLink != (link{task.RunID, task.TaskID}) {
		t.Fatal("missing exact frozen first link", err)
	}
	retain("owner-linked.json", after)
	accepted, err := filepath.Glob(filepath.Join(store, "durable", "inventory-accepted-*"))
	accepted = slices.DeleteFunc(accepted, func(p string) bool { return strings.HasSuffix(p, ".receipt") })
	if err != nil || len(accepted) != 1 || filepath.Base(accepted[0]) != "inventory-accepted-"+task.RunID+"-"+task.TaskID {
		t.Fatal("expected precisely one first acceptance", accepted, err)
	}
	firstReceipt, err := os.ReadFile(accepted[0])
	if err != nil {
		t.Fatal(err)
	}
	retain("first-accepted.json", firstReceipt)
	checkPeers := func() {
		peers, err := os.ReadDir(starts)
		if err != nil || len(peers) != expectedPeers {
			t.Fatal("unexpected strict peer starts", len(peers), err)
		}
	}
	checkPeers()
	describe, err := strictPendingDescribe(prepared, task.RunID, store, invoke)
	if err != nil {
		t.Fatal(err)
	}
	verifyScopedRanges(t, "", "", files, nil, describe, "strict-export", advertisedExportRun{store, dest, invoke})
	checkPeers()
	last, err := os.ReadFile(ownerPath)
	if err != nil || !bytes.Equal(after, last) {
		t.Fatal("semantic driver mutated first owner link", err)
	}
	retain("owner-final.json", last)
	if err := provenance.Sync(); err != nil {
		t.Fatal(err)
	}
}

func strictPendingDescribe(raw []byte, run, store string, invoke func([]string, []byte) ([]byte, error)) ([]byte, error) {
	var prior *ai.DurableTask
	seen := map[string]bool{}
	for {
		var task ai.DurableTask
		if err := json.Unmarshal(raw, &task); err != nil {
			return nil, err
		}
		if task.Schema != "lsp-trace.durable-inventory-task.v1" || task.Contract.Version != "lsp-trace.census-task-contract.v1" || task.RunID == "" || task.RunID != run || task.TaskID == "" || seen[task.TaskID] || task.Status != "PENDING" {
			return nil, fmt.Errorf("unexpected pending task %s/%s", task.Phase, task.TaskID)
		}
		if prior != nil && (task.PreviousTaskID != prior.TaskID || task.Used <= prior.Used || task.Work != 32*task.Used || task.Packets != prior.Packets+1 || task.RunDeadlineUnixNano != prior.RunDeadlineUnixNano || task.Phase == "PrepareInputs" && task.Sequence != prior.Sequence+1) {
			return nil, fmt.Errorf("no preparation progress from %s to %s", prior.TaskID, task.TaskID)
		}
		if task.Phase == "Describe" {
			return raw, nil
		}
		argv := task.Contract.Operations["prepare"]
		if task.Phase != "PrepareInputs" || len(task.Contract.Operations) != 2 || !slices.Equal(task.Contract.Operations["current_task"], []string{"lsp-trace", "census", "durable", "task", run, "--publication-root", store}) || !slices.Equal(argv, []string{"lsp-trace", "census", "durable", "prepare", run, task.TaskID, "--publication-root", store}) {
			return nil, fmt.Errorf("unexpected prepare contract for %s/%s", task.Phase, task.TaskID)
		}
		seen[task.TaskID] = true
		prior = &task
		var err error
		raw, err = invoke(argv, nil)
		if err != nil {
			return nil, fmt.Errorf("prepare %s: %w", task.TaskID, err)
		}
	}
}

// This parent-only backstop is deliberately not a CLI request or job deadline.
const fixtureRangeEmergencyWatchdog = 90 * time.Second

type fixtureChildObservation struct {
	elapsed         time.Duration
	err, contextErr error
	process         string
	pid, exit       *int
	signal          string
}

func observeFixtureChild(ctx context.Context, cmd *exec.Cmd, started time.Time, err error) fixtureChildObservation {
	r := fixtureChildObservation{elapsed: time.Since(started), err: err, contextErr: ctx.Err(), process: "not-started"}
	if cmd.Process != nil {
		pid := cmd.Process.Pid
		r.pid = &pid
	}
	if ps := cmd.ProcessState; ps != nil {
		exit := ps.ExitCode()
		r.exit = &exit
		r.process = fmt.Sprintf("exit=%d", exit)
		if status, ok := ps.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			r.signal = status.Signal().String()
			r.process = "signal=" + r.signal
		}
	}
	return r
}

func (r fixtureChildObservation) report(logf func(string, ...any), out []byte) {
	if r.err != nil {
		logf("fixture child: elapsed=%s error=%v process=%s context=%v raw_output=%q", r.elapsed, r.err, r.process, r.contextErr, out)
	}
}

func runFixtureChild(ctx context.Context, cmd *exec.Cmd, logf func(string, ...any)) ([]byte, error) {
	if os.Getenv("DENSE_GROUP_DECISION_DIAGNOSTIC") == "1" {
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		started := time.Now()
		err := cmd.Run()
		out := stdout.Bytes()
		if stderr.Len() != 0 {
			logf("fixture child: stderr=%q", stderr.Bytes())
		}
		observeFixtureChild(ctx, cmd, started, err).report(logf, out)
		return out, err
	}
	started := time.Now()
	out, err := cmd.CombinedOutput()
	observeFixtureChild(ctx, cmd, started, err).report(logf, out)
	return out, err
}

func launchStrictExportChild(exe string, args, env []string, input []byte, envDigest string, watchdog time.Duration, encode *json.Encoder, logf func(string, ...any)) (out []byte, childErr, provenanceErr error) {
	// Emergency backstop for the immediate subprocess only, not a CLI/job deadline or process-group kill.
	ctx, cancel := context.WithTimeout(context.Background(), watchdog)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	started := time.Now()
	err := cmd.Run()
	r := observeFixtureChild(ctx, cmd, started, err)
	out = stdout.Bytes()
	r.report(logf, out)
	provenanceErr = encode.Encode(map[string]any{
		"argv": cmd.Args, "pid": r.pid, "exit": r.exit, "signal": r.signal, "process": r.process,
		"elapsed": r.elapsed.String(), "error": fmt.Sprint(r.err), "context_error": fmt.Sprint(r.contextErr),
		"env_sha256": envDigest, "stdin_sha256": fmt.Sprintf("%x", sha256.Sum256(input)),
		"stdout_sha256": fmt.Sprintf("%x", sha256.Sum256(out)), "stderr": stderr.String(),
	})
	if err != nil {
		childErr = fmt.Errorf("%w: %s", err, stderr.String())
	}
	return out, childErr, provenanceErr
}

func TestStrictExportLauncher(t *testing.T) {
	for _, tc := range []struct {
		name, end, process, signal, contextErr string
		limit                                  time.Duration
		exit                                   int
	}{
		{"watchdog", "exec /bin/sleep 30", "signal=killed", "killed", "context deadline exceeded", 500 * time.Millisecond, -1},
		{"live-exit", "exit 23", "exit=23", "", "<nil>", 5 * time.Second, 23},
		{"start-failure", "", "not-started", "", "<nil>", 5 * time.Second, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exe := "/bin/sh"
			args := []string{"-c", `IFS= read -r line; printf '%s|%s|%s' "$1" "$FIXTURE_VALUE" "$line"; printf 'separate stderr' >&2; ` + tc.end, "helper", "argument with spaces"}
			env := []string{"FIXTURE_VALUE=only this environment"}
			input := []byte("stdin with spaces\n")
			envWire, err := json.Marshal(env)
			if err != nil {
				t.Fatal(err)
			}
			envDigest := fmt.Sprintf("%x", sha256.Sum256(envWire))
			wantOut, wantStderr := "argument with spaces|only this environment|stdin with spaces", "separate stderr"
			if tc.name == "start-failure" {
				exe = "/dev/null/not-a-program"
				wantOut, wantStderr = "", ""
			}
			var row bytes.Buffer
			var report string
			out, childErr, provenanceErr := launchStrictExportChild(exe, args, env, input, envDigest, tc.limit, json.NewEncoder(&row), func(f string, a ...any) { report = fmt.Sprintf(f, a...) })
			t.Logf("%s\nprovenance: %s", report, row.Bytes())
			var got struct {
				Argv                                    []string
				PID, Exit                               *int
				Process, Signal, Elapsed, Error, Stderr string
				Context                                 string `json:"context_error"`
				Env                                     string `json:"env_sha256"`
				Stdin                                   string `json:"stdin_sha256"`
				Stdout                                  string `json:"stdout_sha256"`
			}
			if err := json.Unmarshal(row.Bytes(), &got); provenanceErr != nil || err != nil || childErr == nil || bytes.Count(row.Bytes(), []byte{'\n'}) != 1 {
				t.Fatalf("one provenance row even on failure: decode=%v child=%v provenance=%v", err, childErr, provenanceErr)
			}
			if !slices.Equal(got.Argv, append([]string{exe}, args...)) || got.Env != envDigest || got.Stdin != fmt.Sprintf("%x", sha256.Sum256(input)) || string(out) != wantOut || got.Stdout != fmt.Sprintf("%x", sha256.Sum256([]byte(wantOut))) || got.Stderr != wantStderr {
				t.Errorf("exact inputs and split streams: stdout=%q row=%+v", out, got)
			}
			elapsed, err := time.ParseDuration(got.Elapsed)
			if err != nil || elapsed <= 0 || got.Process != tc.process || got.Signal != tc.signal || got.Context != tc.contextErr || got.Error == "" || got.Error == "<nil>" || !strings.Contains(childErr.Error(), got.Error) || !strings.Contains(report, "elapsed="+got.Elapsed+" error="+got.Error+" process="+tc.process+" context="+tc.contextErr) {
				t.Errorf("launcher failure attribution: child=%v report=%q row=%+v", childErr, report, got)
			}
			if tc.name == "start-failure" {
				if got.PID != nil || got.Exit != nil {
					t.Errorf("start failure has unavailable PID and exit: %+v", got)
				}
			} else if got.PID == nil || *got.PID <= 0 || got.Exit == nil || *got.Exit != tc.exit {
				t.Errorf("started failure has PID and exit: %+v", got)
			}
		})
	}
}

func TestFixtureChildFailureReport(t *testing.T) {
	for _, tc := range []struct {
		name, script, process, context string
		limit                          time.Duration
	}{
		{"silent-exit", "exit 23", "process=exit=23", "context=<nil>", 5 * time.Second},
		{"command-context-deadline", "exec /bin/sleep 30", "process=signal=killed", "context=context deadline exceeded", 200 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(context.Background(), tc.limit)
			defer stop()
			var report string
			out, err := runFixtureChild(ctx, exec.CommandContext(ctx, "/bin/sh", "-c", tc.script), func(f string, args ...any) { report = fmt.Sprintf(f, args...) })
			t.Log(report)
			for _, want := range []string{"elapsed=", "error=" + fmt.Sprint(err), tc.process, tc.context, `raw_output=""`} {
				if err == nil || len(out) != 0 || !strings.Contains(report, want) {
					t.Fatalf("child-report assertion failed: %q; report=%q out=%q err=%v", want, report, out, err)
				}
			}
			t.Log("child-report assertion passed")
		})
	}
}
