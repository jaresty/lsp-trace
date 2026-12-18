//go:build darwin || linux

package applicationinventory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// Opt-in retained replay, never live acquisition. All semantic answers are
// controlled plumbing answers, not judgments about this capture's source.
func TestRetainedDescribeV4EightRootPublication(t *testing.T) {
	base := os.Getenv("LSP_TRACE_RETAINED_EIGHT_ROOT_CASE")
	if base == "" {
		t.Skip("explicit eight-root retained fixture opt-in absent; not qualification")
	}
	evidence := eightRootEvidenceDir(t)
	total := time.Now()
	last := "none"
	stage := func(name string, ctx context.Context, fn func() error) {
		t.Helper()
		started := time.Now()
		t.Logf("START %s elapsed=%s last_completed=%s", name, time.Since(total), last)
		if err := fn(); err != nil {
			t.Fatalf("FAIL %s stage_elapsed=%s total_elapsed=%s last_completed=%s error_type=%T error=%v context_error=%v; preparation context=30s; reconciliation watchdog=30s; harness=120s", name, time.Since(started), time.Since(total), last, err, err, ctx.Err())
		}
		last = name
		t.Logf("PASS %s stage_elapsed=%s total_elapsed=%s", name, time.Since(started), time.Since(total))
	}
	hashFile := func(path string) (string, error) {
		f, e := os.Open(path)
		if e != nil {
			return "", e
		}
		defer f.Close()
		h := sha256.New()
		if _, e = io.Copy(h, f); e != nil {
			return "", e
		}
		return fmt.Sprintf("%x", h.Sum(nil)), nil
	}
	inputs := map[string]string{
		"record-cli-three-observed.6ny_as15/mixed-collection.json": "c2fe8b0131bc38a3c916410ed68b3361c01d553d00dd70bc3d131c76f835eb25",
		"offline-complete-pins.aFYK97/fixture-config.json":         "fcc597b3be4a81c8646dd6c43f7bafae43d6c6c3debe75e6e0bfc1f07a95f751",
	}
	t.Cleanup(func() {
		for name, want := range inputs {
			got, e := hashFile(filepath.Join(base, name))
			t.Logf("INPUT_AFTER %s sha256=%s error=%v last_completed=%s", name, got, e, last)
			if e != nil || got != want {
				t.Errorf("P5 immutable input mismatch: %s", name)
			}
		}
	})
	prepCtx, cancelPrep := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelPrep()
	var seal census.MixedSeal
	var group census.RetainedWorkspaceGrouping
	var cfg RetainedWorkspacePreparationConfig
	selected := map[string]bool{}
	stage("input-admission", prepCtx, func() error {
		for name, want := range inputs {
			got, e := hashFile(filepath.Join(base, name))
			if e != nil {
				return e
			}
			t.Logf("INPUT_BEFORE %s sha256=%s", name, got)
			if got != want {
				return fmt.Errorf("P1 pinned input mismatch %s: %s", name, got)
			}
		}
		raw, e := os.ReadFile(filepath.Join(base, "record-cli-three-observed.6ny_as15/mixed-collection.json"))
		if e != nil {
			return e
		}
		seal, e = census.OpenMixedSeal(prepCtx, raw, "sha256:"+inputs["record-cli-three-observed.6ny_as15/mixed-collection.json"])
		if e != nil {
			return e
		}
		raw, e = os.ReadFile(filepath.Join(base, "offline-complete-pins.aFYK97/fixture-config.json"))
		if e != nil {
			return e
		}
		if e = json.Unmarshal(raw, &cfg); e != nil {
			return e
		}
		if cfg.Limits.MaxSemanticBytes != 2048 || cfg.Limits.MaxAdapterBytes != 4096 || cfg.DeadlineMS != 1000 {
			return fmt.Errorf("P5 configuration limits mismatch: %+v", cfg)
		}
		t.Log("CONFIG controlled placeholder host pins from pinned fixture; no authentic model/reviewer claim")
		return nil
	})
	stage("grouping-admission", prepCtx, func() error {
		var e error
		group, e = census.GroupRetainedWorkspaceMixedForVersion(prepCtx, seal, census.RetainedWorkspaceGroupingVersionV2)
		if e != nil {
			return e
		}
		roots := group.Document().Input.Roots
		if len(roots) != 8 {
			return fmt.Errorf("P1 selected root count=%d want=8", len(roots))
		}
		bindings := map[census.MixedRootRef]bool{}
		for _, r := range roots {
			if r.NodeID == "" || selected[r.NodeID] || bindings[r.Projection.Root] {
				return fmt.Errorf("P1 duplicate/empty selected identity: %+v", r)
			}
			selected[r.NodeID] = true
			bindings[r.Projection.Root] = true
			t.Logf("ROOT node=%s binding=%+v", r.NodeID, r.Projection.Root)
		}
		return nil
	})
	s, handoff := eightRootCreate(t, evidence)
	closed := false
	t.Cleanup(func() {
		if !closed {
			if e := s.Root.Close(); e != nil {
				t.Error(e)
			}
		}
	})
	var task DurableTask
	stage("preparation", prepCtx, func() error {
		start, e := s.StartRetainedWorkspaceReferenceCandidateV3(prepCtx, seal, group, cfg)
		task = start.Task
		return e
	})
	cancelPrep()
	// Each subsequent caller operation is bounded by 30s; the whole test remains
	// bounded by the invocation's unchanged 120s harness timeout.
	run := func(name string, fn func(context.Context) error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		stage(name, ctx, func() error { return fn(ctx) })
	}
	var old durableInventoryHead
	var oldState durableInventoryState
	leads := map[string]bool{}
	run("prepared-eight", func(ctx context.Context) error {
		var e error
		old, _, e = s.headContext(ctx, task.RunID)
		if e != nil {
			return e
		}
		raw, e := publication.ReadObject(s.Root, "inventory-state-", old.State)
		if e != nil {
			return e
		}
		if e = json.Unmarshal(raw, &oldState); e != nil {
			return e
		}
		if len(oldState.Prepared) != 8 || len(oldState.Report.Census) != 8 || oldState.Cursor != 0 || len(oldState.Completed) != 0 || len(oldState.Descriptions) != 0 {
			return fmt.Errorf("P1 initial eight-record state mismatch")
		}
		work, e := s.Work(ctx, task.RunID)
		if e != nil {
			return e
		}
		if len(work.Records) != 8 {
			return fmt.Errorf("P1 prepared work count=%d", len(work.Records))
		}
		nodes := map[string]bool{}
		for _, r := range work.Records {
			if leads[r.LeadID] {
				return fmt.Errorf("P1 duplicate lead")
			}
			leads[r.LeadID] = true
			p, e := s.RecordPacket(ctx, r.Binding)
			if e != nil {
				return e
			}
			m, e := sc.ParseRetainedWorkspaceReferenceEvidenceV3(p.Evidence, task.RunID, r.LeadID)
			if e != nil {
				return e
			}
			if !selected[m.Root.NodeID] || nodes[m.Root.NodeID] {
				return fmt.Errorf("P1 root/record join mismatch")
			}
			nodes[m.Root.NodeID] = true
		}
		// Capture accounting after observational work; semantic state has not advanced.
		old, _, e = s.headContext(ctx, task.RunID)
		return e
	})
	oldTask := task
	run("reconciliation", func(ctx context.Context) error {
		var e error
		task, e = s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID)
		if e != nil {
			return e
		}
		h, _, e := s.headContext(ctx, task.RunID)
		if e != nil {
			return e
		}
		raw, e := publication.ReadObject(s.Root, "inventory-state-", h.State)
		if e != nil {
			return e
		}
		var v durableInventoryState
		if e = json.Unmarshal(raw, &v); e != nil {
			return e
		}
		if task.TaskID == oldTask.TaskID || task.PreviousTaskID != oldTask.TaskID || task.Contract.RetainedDescribeContract != dr.RetainedDescribeContractV4 || h.Sequence != old.Sequence || h.CompletionCursor != old.CompletionCursor || v.Cursor != oldState.Cursor || !reflect.DeepEqual(v.Completed, oldState.Completed) || !reflect.DeepEqual(v.Descriptions, oldState.Descriptions) {
			return fmt.Errorf("P2 identity/progress changed")
		}
		if h.SemanticNS != old.SemanticNS || h.Issued != old.Issued || h.TaskIssuedNS != old.TaskIssuedNS || h.Deadline != old.Deadline || h.RunDeadline != old.RunDeadline || h.Window != old.Window || h.AcceptanceDeadline != old.AcceptanceDeadline {
			return fmt.Errorf("P2 persisted timing changed")
		}
		if h.Used <= old.Used || h.Work != 32*h.Used || h.Packets <= old.Packets || h.DeliverySpent != old.DeliverySpent || h.SuccessorReserve != old.SuccessorReserve || h.SuccessorPackets != old.SuccessorPackets || h.Completion.PreparationUsed != old.Completion.PreparationUsed || !reflect.DeepEqual(h.Completion.Adapters, old.Completion.Adapters) || h.Completion.Limits != old.Completion.Limits {
			return fmt.Errorf("P2 history/accounting mismatch")
		}
		return nil
	})
	completed := map[string]bool{}
	for i := 0; i < 8; i++ {
		run(fmt.Sprintf("completion-%d", i+1), func(ctx context.Context) error {
			work, e := s.Work(ctx, task.RunID)
			if e != nil {
				return e
			}
			if len(work.Records) != 8 {
				return fmt.Errorf("P3 work denominator changed")
			}
			r := work.Records[i]
			if !leads[r.LeadID] || completed[r.LeadID] {
				return fmt.Errorf("P3 repeated/foreign completion")
			}
			task, e = s.SubmitRecord(ctx, task.TaskID, r.Binding, recordAnswer())
			if e != nil {
				return e
			}
			completed[r.LeadID] = true
			if task.Sequence != i+2 {
				return fmt.Errorf("P3 sequence=%d want=%d", task.Sequence, i+2)
			}
			return nil
		})
	}
	for i, phase := range []string{"GroupDecision", "Reviewer"} {
		run(phase, func(ctx context.Context) error {
			if len(completed) != 8 || task.Phase != phase || task.Sequence != 9+i {
				return fmt.Errorf("P3 phase/sequence mismatch: %s/%d", task.Phase, task.Sequence)
			}
			var input []byte
			for offset := 0; offset < task.Artifacts[0].Bytes; {
				p, e := s.Read(ctx, task.RunID, task.TaskID, "input", offset, 32768)
				if e != nil {
					return e
				}
				if p.Offset != offset || len(p.Data) == 0 {
					return fmt.Errorf("empty/misaligned decision page")
				}
				input = append(input, p.Data...)
				offset += len(p.Data)
			}
			var view struct {
				Revision string `json:"revision"`
			}
			if e := json.Unmarshal(input, &view); e != nil {
				return e
			}
			if view.Revision == "" {
				return fmt.Errorf("missing revision")
			}
			answer, e := json.Marshal(cat.NativeDecisionV3{Predecessor: view.Revision, Actor: task.Actor, Reason: "controlled eight-root bridge plumbing only; not source-semantic review", Affected: []string{}, Groups: []cat.NativeGroupV3{}})
			if e != nil {
				return e
			}
			task, e = s.Submit(ctx, task.RunID, task.TaskID, task.Role, answer)
			return e
		})
	}
	run("publication", func(ctx context.Context) error {
		if task.Sequence != 11 || task.Status != "PUBLISHED" || task.Phase != "Published" {
			return fmt.Errorf("P3 final state %s/%s/%d", task.Phase, task.Status, task.Sequence)
		}
		return nil
	})
	run("readback", func(ctx context.Context) error {
		report, e := s.Result(ctx, task.RunID, task.TaskID)
		if e != nil {
			return e
		}
		if report.Authority != 0 || report.Accepted || report.Completeness != "UNKNOWN" {
			return fmt.Errorf("P4 result authority upgraded")
		}
		root, e := publication.OpenRoot(filepath.Join(s.Directory, "inventory-output-"+task.RunID))
		if e != nil {
			return e
		}
		defer root.Close()
		raw, e := publication.ReadVerifiedBoundFileChecked(root, "manifest.json", 65536)
		if e != nil {
			return e
		}
		var manifest PublicationManifestV3
		if e = json.Unmarshal(raw, &manifest); e != nil {
			return e
		}
		if manifest.Authority != 0 || manifest.Accepted || manifest.Completeness != "UNKNOWN" || manifest.Absence != "PROHIBITED" {
			return fmt.Errorf("P4 manifest qualification upgraded")
		}
		found := false
		for _, a := range manifest.Artifacts {
			if a.Name != "inventory.json" {
				continue
			}
			found = true
			raw, e = publication.ReadVerifiedBoundFileChecked(root, a.Name, int64(a.Bytes))
			if e != nil {
				return e
			}
			if fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != a.SHA256 {
				return fmt.Errorf("P4 inventory digest mismatch")
			}
			var inv discoveryInventory
			if e = json.Unmarshal(raw, &inv); e != nil {
				return e
			}
			seen := map[string]bool{}
			for _, d := range inv.Dispositions {
				if !leads[d.LeadID] || seen[d.LeadID] {
					return fmt.Errorf("P4 duplicate/foreign inventory root")
				}
				seen[d.LeadID] = true
			}
			if len(seen) != 8 || inv.Authority != 0 || inv.Accepted || inv.Completeness != "UNKNOWN" || inv.Absence != "PROHIBITED" {
				return fmt.Errorf("P4 inventory coverage/qualification mismatch")
			}
		}
		if !found {
			return fmt.Errorf("P4 inventory absent")
		}
		return nil
	})
	run("closed-handoff", func(ctx context.Context) error {
		// Verify inputs before export, rather than relying on later t.Cleanup.
		for name, want := range inputs {
			got, e := hashFile(filepath.Join(base, name))
			if e != nil {
				return e
			}
			if got != want {
				return fmt.Errorf("P5 immutable input changed before export: %s", name)
			}
			t.Logf("INPUT_AFTER_BEFORE_EXPORT %s sha256=%s", name, got)
		}
		h, raw, e := s.headContext(ctx, task.RunID)
		if e != nil {
			return e
		}
		handoff.RunID, handoff.TaskID = task.RunID, task.TaskID
		handoff.HeadSHA256, handoff.State, handoff.Manifest = eightRootHash(raw), h.State, h.Manifest
		handoff.Inputs = inputs
		root, e := publication.OpenRoot(filepath.Join(s.Directory, "inventory-output-"+task.RunID))
		if e != nil {
			return e
		}
		raw, e = publication.ReadVerifiedBoundFileChecked(root, "manifest.json", 65536)
		closeErr := root.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		handoff.PublicationSHA256 = eightRootHash(raw)
		work, e := s.Work(ctx, task.RunID)
		if e != nil {
			return e
		}
		for _, r := range work.Records {
			if r.Description == nil || !completed[r.LeadID] {
				return fmt.Errorf("P4 missing completed description")
			}
			packet, e := s.RecordPacket(ctx, r.Binding)
			if e != nil {
				return e
			}
			m, e := sc.ParseRetainedWorkspaceReferenceEvidenceV4(packet.Evidence, task.RunID, r.LeadID)
			if e != nil {
				return e
			}
			found := false
			for _, selectedRoot := range group.Document().Input.Roots {
				if reflect.DeepEqual(selectedRoot, m.Root) {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("handoff root not in original selection")
			}
			rootBytes, e := json.Marshal(m.Root)
			if e != nil {
				return e
			}
			handoff.Records = append(handoff.Records, eightRootJoin{NodeID: m.Root.NodeID, RootSHA256: eightRootHash(rootBytes), Root: m.Root.Projection.Root, CensusOrdinal: m.Root.Projection.CensusOrdinal, Lead: r.LeadID, Description: *r.Description})
		}
		if e = eightRootCheck(ctx, s, handoff); e != nil {
			return e
		}
		if e = s.Root.Close(); e != nil {
			return e
		}
		closed = true
		handoff.Closed = true
		t.Log("CLOSE producer store: PASS; all publication handles closed before handoff export")
		raw, e = json.Marshal(handoff)
		if e != nil {
			return e
		}
		if len(raw) > 65536 {
			return fmt.Errorf("handoff exceeds bound")
		}
		if e = eightRootWriteExclusive(filepath.Join(evidence, "handoff.json"), raw); e != nil {
			return e
		}
		t.Logf("HANDOFF_PRODUCER sha256=%s path=%s store=%s", eightRootHash(raw), filepath.Join(evidence, "handoff.json"), s.Directory)
		return nil
	})
	t.Logf("PASS eight-root producer; publication/readback complete; authored answers only; total_elapsed=%s", time.Since(total))
}
