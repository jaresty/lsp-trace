//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/scopejob"
)

const enumFixture = "CENSUS_TEST_ENUMERATION_BOUNDARY"

func TestBareSparse600Membership(t *testing.T) {
	t.Setenv(enumFixture, "sparse600")
	runMixedRelationshipFixture(t, "process-sparse600")
}
func TestBareNineFileIntegrityBeyond64MiBContent(t *testing.T) {
	t.Setenv(enumFixture, "history-index")
	t.Setenv("CENSUS_TEST_LARGE_INTEGRITY", "content")
	runMixedRelationshipFixture(t, "process-nine")
}
func TestBareNineFileIntegrityWindows(t *testing.T) {
	t.Setenv(enumFixture, "history-index")
	t.Setenv("CENSUS_TEST_LARGE_INTEGRITY", "1")
	runMixedRelationshipFixture(t, "process-nine")
}
func TestBareNineFileIndexBoundary(t *testing.T) {
	t.Setenv(enumFixture, "history-index")
	runMixedRelationshipFixture(t, "process-nine")
}
func TestBareNineFilePaidReplay(t *testing.T) {
	t.Setenv(enumFixture, "history-pass")
	runMixedRelationshipFixture(t, "process-nine")
}
func TestBarePartitionPassWindow(t *testing.T) {
	t.Setenv(enumFixture, "history-pass")
	runMixedRelationshipFixture(t, "process")
}
func TestBarePartitionHistoryReplay(t *testing.T) {
	t.Setenv(enumFixture, "history-partition")
	runMixedRelationshipFixture(t, "process")
}
func TestBareWholeHistoryReplay(t *testing.T) {
	t.Setenv(enumFixture, "history")
	runMixedRelationshipFixture(t, "process")
}
func TestBareSingleEnumerationClaim32(t *testing.T) {
	t.Setenv(enumFixture, "single")
	runMixedRelationshipFixture(t, "process")
}
func TestBareEnumerationClaim32(t *testing.T) {
	t.Setenv(enumFixture, "partition")
	runMixedRelationshipFixture(t, "process")
}
func TestBareEnumerationExact31(t *testing.T) {
	t.Setenv(enumFixture, "exact31")
	runMixedRelationshipFixture(t, "process")
}

// A root entry, a root EOF, a step per regular file, and two per empty
// directory. 31*128 = 3968. The Git directory sits outside the scope.
func enumerationBoundaryWorkspace(t *testing.T, parent string) string {
	t.Helper()
	arm := os.Getenv(enumFixture)
	if arm == "" {
		return parent
	}
	ws := filepath.Join(parent, "scope")
	if e := os.Mkdir(ws, 0700); e != nil {
		t.Fatal(e)
	}
	dirs := 1975
	if arm == "sparse600" {
		dirs = 0
	}
	if arm == "single" {
		dirs = 1982
	} else if arm == "exact31" {
		dirs = 1981
	}
	root := ws
	if strings.HasPrefix(arm, "history") {
		dirs = 5100
		root = filepath.Join(ws, strings.Repeat("a", 220), strings.Repeat("b", 220), strings.Repeat("c", 220))
		if arm == "history-pass" || arm == "history-index" {
			dirs = 5700
			if arm == "history-index" {
				dirs = 11000
				switch os.Getenv("CENSUS_TEST_LARGE_INTEGRITY") {
				case "1":
					dirs = 27000
				case "content":
					dirs = 28000
				}
			}
			for range 110 {
				root = filepath.Join(root, "q")
			}
		}
		if e := os.MkdirAll(root, 0700); e != nil {
			t.Fatal(e)
		}
	}
	for i := 0; i < dirs; i++ {
		if e := os.Mkdir(filepath.Join(root, fmt.Sprintf("d%04d", i)), 0700); e != nil {
			t.Fatal(e)
		}
	}
	if out, e := exec.Command("/usr/bin/git", "-C", parent, "init", "-q").CombinedOutput(); e != nil {
		t.Fatal(string(out), e)
	}
	return ws
}
func setEnumerationBoundaryFiles(files map[string]string) {
	switch os.Getenv(enumFixture) {
	case "single", "exact31", "history":
		for k := range files {
			if strings.HasPrefix(k, "member") {
				delete(files, k)
			}
		}
		if os.Getenv(enumFixture) == "exact31" {
			files["notes.txt"] = "not source\n"
		}
	}
}
func trackEnumerationBoundaryFiles(t *testing.T, ws string, files map[string]string) {
	t.Helper()
	if os.Getenv(enumFixture) == "" {
		return
	}
	git := func(args ...string) []string {
		t.Helper()
		b, e := exec.Command("/usr/bin/git", append([]string{"-C", ws}, args...)...).CombinedOutput()
		if e != nil {
			t.Fatal(e, string(b))
		}
		return strings.Fields(string(b))
	}
	trackedFile, otherFile := "checkout.go", "price.go"
	if _, ok := files["s000.go"]; ok {
		trackedFile, otherFile = "s000.go", "s001.go"
	}
	git("add", "--", trackedFile, "go.mod")
	tracked := git("ls-files", "--cached", "--", ".")
	other := git("ls-files", "--others", "--exclude-standard", "--", ".")
	wantTracked := []string{trackedFile, "go.mod"}
	slices.Sort(wantTracked)
	if !slices.Equal(tracked, wantTracked) || !slices.Contains(other, otherFile) || len(tracked)+len(other) != len(files) {
		t.Fatal("invalid tracked/untracked fixture", tracked, other)
	}
	for _, name := range append(tracked, other...) {
		if _, ok := files[name]; !ok {
			t.Fatal("unexpected Git path", name)
		}
	}
}

// Use only the bare command's emitted owner and its immutable records; file
// counts alone cannot distinguish the incomplete final-EOF case.
func verifyEnumerationBoundary(t *testing.T, ws string, files map[string]string, raw []byte, cmdErr error, diag, peerLog string) bool {
	t.Helper()
	arm := os.Getenv(enumFixture)
	if arm == "" {
		return false
	}
	var owner struct{ RunID, Store string }
	if e := json.NewDecoder(strings.NewReader(diag)).Decode(&owner); e != nil {
		t.Fatal(e, diag)
	}
	paths, e := filepath.Glob(filepath.Join(owner.Store, "inventory-scope-"+owner.RunID, "segment-*.json"))
	if e != nil {
		t.Fatal(e)
	}
	seen := map[string]int{}
	done := false
	prev := ""
	var metadata int
	var windows, peak, windowBytes, windowFiles int
	for i, path := range paths {
		b, e := os.ReadFile(path)
		var seg struct {
			RunID, Previous string
			Index, Steps    int
			Batch           struct {
				Done    bool
				Records []struct{ Kind, Path, Role string }
			}
		}
		if e != nil || json.Unmarshal(b, &seg) != nil || seg.RunID != owner.RunID || seg.Index != i || seg.Previous != prev || seg.Steps != 128 || done {
			t.Fatal("broken segment chain", i)
		}
		if windowFiles == 0 || windowFiles == 64 || windowBytes+len(b) > 4<<20 {
			windows++
			windowFiles = 0
			windowBytes = 0
		}
		windowFiles++
		windowBytes += len(b)
		peak = max(peak, windowBytes)
		metadata += len(b)
		prev = fmt.Sprintf("%x", sha256.Sum256(b))
		done = seg.Batch.Done
		for _, r := range seg.Batch.Records {
			if r.Kind == "REGULAR_FILE" {
				want := "NOT_SOURCE"
				if strings.HasSuffix(r.Path, ".go") {
					want = "SUPPORTED_UNACQUIRED"
				}
				if r.Role != want {
					t.Fatal("wrong selection", r.Path, r.Role)
				}
				seen[r.Path]++
			}
		}
	}
	t.Logf("owner segments=%d closed=%v observed regular files=%d", len(paths), done, len(seen))
	t.Logf("metadata=%d bytes", metadata)
	claims := 32
	if arm == "sparse600" {
		claims = 5
		entries, _ := os.ReadDir(peerLog)
		t.Logf("sparse600 peers=%d command=%v diag=%s", len(entries), cmdErr, diag)
	}
	if strings.HasPrefix(arm, "history") {
		claims = (5100*2 + 6 + 2 + len(files) + 127) / 128
		if arm == "history-pass" || arm == "history-index" {
			dirs := 5700
			if arm == "history-index" {
				dirs = 11000
				switch os.Getenv("CENSUS_TEST_LARGE_INTEGRITY") {
				case "1":
					dirs = 27000
				case "content":
					dirs = 28000
				}
			}
			claims = (dirs*2 + 226 + 2 + len(files) + 127) / 128
		}
		if done && metadata <= 4<<20 {
			t.Fatal("fixture too small")
		}
	}
	if arm == "exact31" {
		claims = 31
	}
	if len(paths) != claims || !done || len(seen) != len(files) {
		var v censusOwnerView
		entries, err := os.ReadDir(peerLog)
		if json.Unmarshal(raw, &v) == nil && v.Enumeration != nil {
			t.Logf("public owner phase=%s reason=%s packets=%d unknown=%v denominator_complete=%v provider_peers=%d", v.Phase, v.Enumeration.Reason, v.Packets, v.Enumeration.UnknownRemainder, v.Enumeration.DenominatorComplete, len(entries))
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Fatal("incomplete frozen coverage", diag)
	}
	for k := range files {
		if seen[k] != 1 {
			t.Fatal("missing or duplicate", k)
		}
	}
	var head struct {
		Content struct {
			RunID, Status string
			Packets       int
			Used, Work    uint64
			Enumeration   struct {
				ReadbackReserved                      uint64
				Last, Policy                          string
				Config                                struct{ Bytes int }
				Closed                                bool
				Claims, Batches, Steps, MetadataBytes int
			}
			IndexWindows    *is.IntegrityWindowPlan
			FirstFolderLink *ai.FirstFolderLink
		}
	}
	buf, e := os.ReadFile(filepath.Join(owner.Store, "inventory-run-"+owner.RunID+".json"))
	if e != nil || json.Unmarshal(buf, &head) != nil {
		t.Fatal("owner head read", e)
	}
	h := head.Content
	en := h.Enumeration
	if arm == "sparse600" {
		var c struct {
			PageControl, VerifiedIndexReadBytes, Next, Spent, Limit uint64
			Plan, Denominator                                       string
		}
		b, err := os.ReadFile(filepath.Join(owner.Store, "inventory-folder-cursor-v2-"+owner.RunID+".json"))
		if err != nil || json.Unmarshal(b, &c) != nil {
			t.Fatal("no paid range cursor", err)
		}
		var ff []censusacquisition.SourceFile
		var roots int
		var expanded uint64
		for name, body := range files {
			lang, role := "", "NOT_SOURCE"
			if strings.HasSuffix(name, ".go") {
				lang, role = "go", "SUPPORTED_UNACQUIRED"
			}
			if strings.Contains(body, "func ") {
				roots++
			}
			full := filepath.Join(ws, name)
			uri := (&url.URL{Scheme: "file", Path: full}).String()
			expanded += uint64(64 + len(full) + len(uri) + len(lang) + len(role))
			ff = append(ff, censusacquisition.SourceFile{Path: name, URI: uri, LanguageID: lang})
		}
		plan, err := censussourceplan.Build(ff, ws, 16)
		if err != nil || c.Plan != plan.Identity || c.Limit != 38 || roots != 4 || c.Denominator != "sha256:"+prev || c.VerifiedIndexReadBytes != uint64(metadata) || h.IndexWindows == nil || c.PageControl != h.IndexWindows.PageControl || h.IndexWindows.PageControl != 4*uint64(metadata)+16*expanded {
			t.Fatal("page identity/funding", err, c, h.IndexWindows, expanded, roots)
		}
		base, ok := is.IndexedOwnerDebit(en.Policy, en.Claims, en.ReadbackReserved, uint64(metadata))
		debit, ok := h.IndexWindows.AddPageDebit(base, ok)
		freeze := uint64(4<<20) + 36*(1<<20)
		for _, body := range files {
			freeze += 4 * uint64(len(body)+1)
		}
		if !ok || scopejob.InventoryAcquisitionUsed(en.Policy, en.Config.Bytes, en.Claims, h.Used) != debit+freeze+((37+3)/4)*(224<<10)+37*(352<<10) {
			t.Fatal("uncharged pages")
		}
		t.Logf("freeze debit=%d, total acquisition debit=%d", freeze, debit+freeze+((37+3)/4)*(224<<10)+37*(352<<10))
		t.Logf("complete plan: 600 files, four fixture symbols, %d ranges; page debit=%d cursor next=%d spent=%d", c.Limit, h.IndexWindows.PageControl, c.Next, c.Spent)
		var captured uint64
		var deadlines [38]int64
		var durableDeadline int64
		for i := uint64(0); i < c.Limit; i++ {
			name := filepath.Join(owner.Store, "durable", fmt.Sprintf("folder-range-%s-%06d", owner.RunID, i))
			b, err := os.ReadFile(name)
			if os.IsNotExist(err) {
				continue
			}
			var row struct {
				Ordinal                 uint64
				Status                  string
				OwnerDeadline, Deadline int64
			}
			if err != nil || json.Unmarshal(b, &row) != nil || row.Ordinal != i {
				t.Fatal("bad range record", i, err)
			}
			if i == 0 {
				durableDeadline = row.Deadline
			}
			deadlines[i] = row.OwnerDeadline
			if row.OwnerDeadline > durableDeadline || row.Deadline != durableDeadline {
				t.Fatal("deadline changed", i)
			}
			if row.Status == "CAPTURED" {
				if captured != i {
					t.Fatal("non-contiguous capture")
				}
				captured++
			}
		}
		t.Logf("committed progress: Next=%d Spent=%d CAPTURED=%d", c.Next, c.Spent, captured)
		if cmdErr != nil {
			if len(raw) != 0 || h.Status != "CLAIMED" || h.FirstFolderLink != nil || c.Next == 0 || c.Next > 38 || !(strings.Contains(diag, `"Operation":"range_acquisition"`) || strings.Contains(diag, `"Operation":"range_capture"`) || strings.Contains(diag, `"Operation":"range_controller"`)) || !strings.Contains(diag, `"retry":false`) {
				t.Fatal("unexpected downstream refusal", diag, c)
			}
			var emitted struct{ ConfirmedProgress *is.ConfirmedRangeProgress }
			d := json.NewDecoder(strings.NewReader(diag))
			var header json.RawMessage
			if d.Decode(&header) != nil || d.Decode(&emitted) != nil || emitted.ConfirmedProgress == nil || *emitted.ConfirmedProgress != (is.ConfirmedRangeProgress{Next: c.Next, Spent: c.Spent, Captured: captured}) {
				t.Fatal("wrong confirmed progress", diag)
			}
			if os.Getenv("CENSUS_REQUIRE_SPARSE600_PUBLICATION") == "1" {
				t.Fatalf("publication required, Next=%d Spent=%d CAPTURED=%d; no handoff", c.Next, c.Spent, captured)
			}

			for _, pattern := range []string{"folder-range-seal-*", "inventory-output-*", "inventory-run-*"} {
				matches, err := filepath.Glob(filepath.Join(owner.Store, "durable", pattern))
				if err != nil || len(matches) != 0 {
					t.Fatal("published prefix", matches, err)
				}
			}
			return true
		}
		for i := range 38 {
			base := filepath.Join(owner.Store, fmt.Sprintf("partition-%s-%06d", owner.RunID, i))
			read := func(pattern string) []byte {
				t.Helper()
				paths, e := filepath.Glob(filepath.Join(base, pattern))
				if e != nil || len(paths) != 1 {
					t.Fatal("missing unique partition record", i, pattern)
				}
				b, e := os.ReadFile(paths[0])
				if e != nil {
					t.Fatal(e)
				}
				return b
			}
			g := read("inventory-successor/heads/private/v2/initial/*.json")
			sel := read("inventory-successor/heads/private/v2/current/*.json")
			obs := read("observation.json")
			var grant struct {
				At                 int64
				Schema, Attempt    string
				Authorization, Job []byte
				Binding            struct {
					Deadline          time.Time
					DenominatorDigest string
				}
				Tranche json.RawMessage
			}
			var auth struct {
				Ceiling json.RawMessage `json:"currency_ceiling"`
			}
			var head struct{ Schema, Disposition, Grant, Previous string }
			var observation struct {
				Ordinal    int
				Completion string
			}
			if json.Unmarshal(g, &grant) != nil || json.Unmarshal(grant.Authorization, &auth) != nil || json.Unmarshal(sel, &head) != nil || json.Unmarshal(obs, &observation) != nil || !bytes.Equal(auth.Ceiling, grant.Tranche) || len(auth.Ceiling) == 0 || !json.Valid(grant.Job) || grant.Schema != "lsp-trace.partition-original-grant.v1" || grant.Binding.Deadline.UnixNano() != deadlines[i] || deadlines[i] <= grant.At || deadlines[i]-grant.At > int64(15*time.Second) || grant.Binding.DenominatorDigest != c.Denominator || head.Schema != "lsp-trace.partition-selected.v1" || head.Disposition != "OBSERVED" || head.Grant != fmt.Sprintf("sha256:%x", sha256.Sum256(g)) || observation.Ordinal != i || observation.Completion != fmt.Sprintf("sha256:%x", sha256.Sum256(sel)) {
				t.Fatal("unbound first-PENDING observation", i)
			}
		}
		if captured != 38 || c.Next != 38 || c.Spent != 38 {
			t.Fatal("partial range handoff")
		}
	}
	var task ai.DurableTask
	if cmdErr != nil || json.Unmarshal(raw, &task) != nil || task.Phase != "Describe" || h.Status != "LINKED" || h.RunID != owner.RunID || !en.Closed || en.Last != prev || en.Claims != claims || en.Batches != claims || en.Steps != 128*claims || en.MetadataBytes != metadata || h.Packets != 2+2*claims+2 || h.FirstFolderLink == nil || h.FirstFolderLink.RunID != task.RunID || h.FirstFolderLink.TaskID != task.TaskID {
		t.Log(diag)
		t.Fatalf("no exact frozen owner-to-Describe handoff: %v phase=%s status=%s packets=%d", cmdErr, task.Phase, h.Status, h.Packets)
	}
	if arm == "history-pass" || arm == "history-index" {
		const lane = 6 * (4 << 20)
		var cursor struct {
			VerifiedIndexReadBytes, IntegrityWindows, PeakIntegrityWindow uint64
			Next, Spent, Limit                                            uint64
		}
		b, err := os.ReadFile(filepath.Join(owner.Store, "inventory-folder-cursor-v2-"+owner.RunID+".json"))
		if err != nil || json.Unmarshal(b, &cursor) != nil || cursor.VerifiedIndexReadBytes != uint64(metadata) || cursor.Next != cursor.Limit || cursor.Next != cursor.Spent {
			t.Fatal("missing integrity read witness", err, cursor)
		}
		if _, legacyFits := is.FolderPartitionDebit(en.Policy, uint64(metadata)); arm == "history-index" && (metadata <= lane || legacyFits) {
			t.Fatal("not beyond legacy replay")
		}
		want, ok := is.IndexedOwnerDebit(en.Policy, en.Claims, en.ReadbackReserved, uint64(metadata))
		if want != is.InventoryNativeControlBytesV1-6*(4<<20)+256*uint64(en.Claims) || cursor.IntegrityWindows != uint64(windows) || cursor.PeakIntegrityWindow != uint64(peak) || en.ReadbackReserved != uint64(en.Claims)*scopejob.SegmentBytes || cursor.IntegrityWindows < 2 || cursor.PeakIntegrityWindow > scopejob.SegmentBytes || cursor.PeakIntegrityWindow == 0 {
			t.Fatal("bad windows", cursor, en.ReadbackReserved)
		}
		if large := os.Getenv("CENSUS_TEST_LARGE_INTEGRITY"); large != "" {
			if large == "content" && metadata <= 64<<20 {
				t.Fatal("not beyond content ceiling")
			}
			if _, oldFits := is.IndexedPartitionDebit(uint64(metadata)); oldFits {
				t.Fatal("old single-operation quote unexpectedly fits")
			}
		}
		spent := scopejob.InventoryAcquisitionUsed(en.Policy, en.Config.Bytes, en.Claims, h.Used)
		if cursor.Limit >= 2 {
			want += 4<<20 + (cursor.Limit-2)*(1<<20)
			for _, body := range files {
				want += 4 * uint64(len(body)+1)
			}
		}
		if uint64(metadata) <= lane/2 || en.Policy != scopejob.InventoryReadbackFunding || !ok || spent != want || h.Work != 32*h.Used {
			t.Fatal("wrong charged replay", metadata, spent, h.Work)
		}
		t.Logf("acquisition debit=%d verified segment bytes read=%d windows=%d peak=%d additional enumeration readback reserve=%d owner used=%d", spent, cursor.VerifiedIndexReadBytes, cursor.IntegrityWindows, cursor.PeakIntegrityWindow, en.ReadbackReserved, h.Used)
	}
	return arm != "sparse600" && arm != "history-index" && arm != "partition" && arm != "history-partition" && arm != "history-pass"
}
