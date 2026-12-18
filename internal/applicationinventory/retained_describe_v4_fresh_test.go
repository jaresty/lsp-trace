//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/describerequest"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

// Fresh fixture owners only. No answer, migration, or publication is performed.
func TestRetainedDescribeV4Fresh(t *testing.T) {
	seal, group, config := referenceV3SmallInputs(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := ownedTestStore(t)
	start, err := s.StartRetainedWorkspaceReferenceCandidateV4(ctx, seal, group, config)
	if err != nil {
		t.Fatal(err)
	}
	task := start.Task
	h, original, err := s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Contract.RetainedDescribeContract != describerequest.RetainedDescribeContractV4 || !strings.Contains(task.Contract.Rules, "Read the complete selected root and claim-critical context") || task.Sequence != 1 || task.PreviousTaskID != "" || !reflect.DeepEqual(h.RetainedDescribeRevision, initialRetainedDescribeV4()) || s.accepted(h) != nil {
		t.Fatal("P1 fresh first-task contract/acceptance/lineage")
	}
	for _, field := range []string{"version", "stage", "contract", "predecessor", "successor", "deadline"} {
		bad := h
		marker := *h.RetainedDescribeRevision
		bad.RetainedDescribeRevision = &marker
		switch field {
		case "version":
			marker.Version = retainedDescribeRevisionVersionV4
		case "stage":
			marker.Stage = "FINAL"
		case "contract":
			marker.Contract = "UNKNOWN"
		case "predecessor":
			marker.Predecessor = h.State
		case "successor":
			marker.SuccessorTask = h.TaskID
		case "deadline":
			marker.OperationReceiptDeadline = h.AcceptanceDeadline
		}
		if bad.completionValid() || s.accepted(bad) == nil {
			t.Fatalf("P1 malformed initial marker accepted: %s", field)
		}
	}
	if _, err = s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID); err == nil {
		t.Fatal("P1 fresh task admitted historical reconciliation")
	}
	_, afterRefusal, err := s.head(task.RunID)
	if err != nil || !bytes.Equal(original, afterRefusal) {
		t.Fatal("reconciliation refusal changed fresh owner", err)
	}
	before := freshV4Files(t, s.Directory)
	work, err := s.Work(ctx, task.RunID)
	if err != nil || len(work.Records) != 2 {
		t.Fatal("P2 fixture census", err)
	}
	for _, r := range work.Records {
		packet, err := s.RecordPacket(ctx, r.Binding)
		if err != nil || packet.Binding != r.Binding || r.Status != "PENDING" || r.Description != nil {
			t.Fatal("P3 exact pending record", err)
		}
		m, err := sc.ParseRetainedWorkspaceReferenceEvidenceV4(packet.Evidence, task.RunID, r.LeadID)
		if err != nil || m.RootIndex != r.Index {
			t.Fatal("P1 V4 evidence ordinal", err)
		}
		if retainedDescribeEvidenceMatchesV4(h, sc.RetainedWorkspaceEvidenceVersionV3) || retainedDescribeEvidenceMatchesV4(h, "lsp-trace.mixed-folder-describe.v1") {
			t.Fatal("P1 fresh dispatch admits downgraded evidence")
		}
	}
	_, snapshot, err := s.head(task.RunID)
	if err != nil || !bytes.Equal(original, snapshot) || !reflect.DeepEqual(before, freshV4Files(t, s.Directory)) {
		t.Fatal("P4 Work/RecordPacket persisted effects", err)
	}
	t.Logf("P4 preparation: Used=%d Work=%d Packets=%d PreparationUsed=%d artifacts=%d bytes=%d; Work/RecordPacket unchanged", h.Used, h.Work, h.Packets, h.Completion.PreparationUsed, len(before), freshV4Bytes(before))
	if _, err = s.Read(ctx, task.RunID, task.TaskID, "input", 0, 32768); err != nil {
		t.Fatal(err)
	}
	afterRead, _, err := s.head(task.RunID)
	if err != nil || afterRead.Used <= h.Used || afterRead.Packets <= h.Packets || afterRead.Work != 32*afterRead.Used {
		t.Fatal("P4 persisted Read reservation", err)
	}
	t.Logf("P4 Read: Used=%d Work=%d Packets=%d artifacts=%d bytes=%d", afterRead.Used, afterRead.Work, afterRead.Packets, len(freshV4Files(t, s.Directory)), freshV4Bytes(freshV4Files(t, s.Directory)))
	binding := work.Records[1].Binding // Independently addressable, not the current cursor.
	packet, err := s.RecordPacket(ctx, binding)
	if err != nil {
		t.Fatal(err)
	}
	m, err := sc.ParseRetainedWorkspaceReferenceEvidenceV4(packet.Evidence, task.RunID, binding.LeadID)
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.RecordRead(ctx, task.TaskID, binding, "shared-context", 0, 32768)
	if err != nil || page.Binding != binding || page.Index != m.SharedIndex || page.Original != m.SharedContext || len(page.Data) == 0 {
		t.Fatal("P3 exact reference page", err)
	}
	afterPage, _, err := s.head(task.RunID)
	if err != nil || afterPage.Used <= afterRead.Used || afterPage.Packets <= afterRead.Packets || afterPage.Work != 32*afterPage.Used {
		t.Fatal("P4 persisted RecordRead reservation", err)
	}
	t.Logf("P4 RecordRead: Used=%d Work=%d Packets=%d artifacts=%d bytes=%d", afterPage.Used, afterPage.Work, afterPage.Packets, len(freshV4Files(t, s.Directory)), freshV4Bytes(freshV4Files(t, s.Directory)))
	for _, field := range []string{"index", "lead", "digest", "bytes"} {
		bad := binding
		switch field {
		case "index":
			bad.Index = 0
		case "lead":
			bad.LeadID = work.Records[0].LeadID
		case "digest":
			bad.SHA256 = "sha256:" + strings.Repeat("f", 64)
		case "bytes":
			bad.Bytes++
		}
		if _, err := s.RecordRead(ctx, task.TaskID, bad, "shared-context", 0, 32768); err == nil {
			t.Fatalf("P3 wrong binding accepted: %s", field)
		}
		if _, err := s.RecordPacket(ctx, bad); err == nil {
			t.Fatalf("P3 wrong packet binding accepted: %s", field)
		}
	}
	if _, err := s.RecordRead(ctx, strings.Repeat("f", 64), binding, "shared-context", 0, 32768); err == nil {
		t.Fatal("P3 stale task accepted")
	}
	indexRaw, err := publication.ReadObject(s.Root, sc.RetainedWorkspaceIndexPrefixV3, m.SharedIndex)
	if err != nil {
		t.Fatal(err)
	}
	index, err := sc.ValidateRetainedWorkspaceIndexV3(indexRaw, m)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Directory, sc.RetainedWorkspaceChunkPrefixV3+index.Chunks[0].ID+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := append([]byte(nil), raw...)
	changed[len(changed)/2] ^= 1
	if err = os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	_, readErr := s.RecordRead(ctx, task.TaskID, binding, "shared-context", 0, 32768)
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if readErr == nil {
		t.Fatal("P3 wrong backing digest accepted")
	}
	final, err := s.Work(ctx, task.RunID)
	if err != nil || final.Task.TaskID != task.TaskID || final.Task.Sequence != 1 || final.Task.Phase != "Describe" || final.Task.Status != "PENDING" || final.Task.DeadlineUnixNano != task.DeadlineUnixNano || final.Task.RunDeadlineUnixNano != task.RunDeadlineUnixNano {
		t.Fatal("P3 changed task/lease", err)
	}
	for _, r := range final.Records {
		if r.Status != "PENDING" || r.Description != nil {
			t.Fatal("P3 semantic completion during access")
		}
	}
	for name := range freshV4Files(t, s.Directory) {
		if strings.HasPrefix(name, retainedDescribePredecessorPrefixV4) {
			t.Fatal("P1 fake predecessor")
		}
		if strings.HasPrefix(name, "inventory-evidence-") && strings.HasSuffix(name, ".json") {
			raw, err := os.ReadFile(filepath.Join(s.Directory, name))
			if err != nil {
				t.Fatal(err)
			}
			var v struct{ Schema string }
			if json.Unmarshal(raw, &v) != nil || v.Schema != sc.RetainedWorkspaceEvidenceVersionV4 {
				t.Fatal("P1 V3 intermediate evidence")
			}
		}
	}
	t.Log("P1/P2/P3: initial V4 only, original two records, exact independent pages, stale/bad binding/backing refusals; zero completed descriptions; migration refused before effects")
}

type freshV4File struct {
	Bytes int
	SHA   [32]byte
}

func freshV4Files(t *testing.T, dir string) map[string]freshV4File {
	t.Helper()
	out := map[string]freshV4File{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[entry.Name()] = freshV4File{len(raw), sha256.Sum256(raw)}
	}
	return out
}
func freshV4Bytes(files map[string]freshV4File) int {
	n := 0
	for _, f := range files {
		n += f.Bytes
	}
	return n
}
