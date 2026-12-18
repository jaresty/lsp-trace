//go:build darwin || linux

package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
)

func TestRecordAssignmentMetadata(t *testing.T) {
	binding := ai.RecordBinding{Version: ai.RecordsVersionV1, RunID: strings.Repeat("a", 64), Index: 1, LeadID: "selected", SHA256: "sha256:" + strings.Repeat("b", 64), Bytes: 123}
	task := ai.DurableTask{RunID: binding.RunID, TaskID: strings.Repeat("c", 64), Status: "PENDING", Phase: "Describe", DeadlineUnixNano: 123, RunDeadlineUnixNano: 456}
	// Deliberately different from selected record limits: task delivery addresses
	// the first pending record and must not override the selected record's ceiling.
	task.Contract.MaxSemanticBytes = 32768
	task.Contract.MaxSubmissionBytes = 65536
	record := ai.RecordWork{Index: binding.Index, LeadID: binding.LeadID, Status: "PENDING", Binding: binding, Operations: map[string][]string{"record_read": {"lsp-trace", "census", "durable", "record-read", binding.RunID, task.TaskID, "shared-context", "OFFSET", "LIMIT"}}}
	selected := dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}
	packet := func(schema string, limits dw.SuppliedResponseLimits) ai.RecordEvidencePacket {
		raw, _ := json.Marshal(struct {
			Schema string
			Limits dw.SuppliedResponseLimits
		}{schema, limits})
		return ai.RecordEvidencePacket{Binding: binding, Evidence: raw}
	}
	t.Run("selected-limits-and-shape", func(t *testing.T) {
		p := packet(sc.RetainedWorkspaceEvidenceVersionV4, selected)
		got, err := censusAssignRecord(task, record, p)
		if err != nil || got.Assignment.Limits != selected || got.Assignment.DeadlineUnixNano != 123 || got.Assignment.RunDeadlineUnixNano != 456 || !reflect.DeepEqual(got.RecordEvidencePacket, p) {
			t.Fatal("ASSERT_SELECTED_LIMITS: selected evidence limits/identity not preserved", err)
		}
		if !strings.Contains(got.Assignment.ResponseSchema, "Answer: lsp-trace.describe-semantic.v2 object") || got.Assignment.ResponseTemplate == nil || got.Assignment.ResponseTemplate.Binding != binding || got.Assignment.ResponseTemplate.Answer != nil {
			t.Fatal("ASSERT_RETURN_SHAPE: native Binding+Answer contract missing")
		}
		if strings.Contains(got.Assignment.ResponseSchema, "text:string") || !strings.Contains(got.Assignment.Encoding, "CLI constructs") {
			t.Fatal("ASSERT_RETURN_SHAPE: leaked adapter contract")
		}
		t.Log("ASSERT_RETURN_SHAPE: selected limits and direct Binding+Answer template preserved")
	})
	t.Run("reading-versions", func(t *testing.T) {
		for _, version := range []string{sc.RetainedWorkspaceEvidenceVersionV3, sc.RetainedWorkspaceEvidenceVersionV4} {
			got, err := censusAssignRecord(task, record, packet(version, selected))
			if err != nil {
				t.Fatal(err)
			}
			reading := got.Assignment.Reading
			if version == sc.RetainedWorkspaceEvidenceVersionV4 && (!strings.Contains(reading, "Unrelated shared members need not all be read") || !strings.Contains(reading, "claim-critical")) {
				t.Fatal("ASSERT_READING: missing V4 selected-root coverage instructions")
			}
			if version == sc.RetainedWorkspaceEvidenceVersionV3 && (!strings.Contains(reading, "Historical V3 requires") || strings.Contains(reading, "Unrelated shared members need not all be read")) {
				t.Fatal("ASSERT_READING: historical V3 weakened")
			}
			for _, s := range []string{"reservations", "base64", "Next=Offset+decoded length", "SHA-256=Original.ID", "partial retrieval"} {
				if !strings.Contains(reading, s) {
					t.Fatalf("ASSERT_READING: missing %s", s)
				}
			}
			for _, s := range []string{"do not submit", "inability", "NO_PROCESS_OR_HOST_EXECUTION_VERIFIED", "no automatic retry"} {
				if !strings.Contains(got.Assignment.Rules, s) {
					t.Fatalf("ASSERT_READING: missing %s", s)
				}
			}
		}
		t.Log("ASSERT_READING: V4 coverage and historical V3 requirements remain distinct; inability and accounting explicit")
	})
	t.Run("read-only-and-input-guards", func(t *testing.T) {
		for _, status := range []string{"COMPLETED", "PENDING"} {
			r := record
			r.Status = status
			current := task
			if status == "PENDING" {
				current.Status = "UNCERTAIN_SPENT"
			}
			got, err := censusAssignRecord(current, r, packet(sc.RetainedWorkspaceEvidenceVersionV4, selected))
			if err != nil || got.Assignment.CanSubmit || got.Assignment.ResponseTemplate != nil || got.Assignment.Operations["record_answer"] != nil {
				t.Fatal("read-only advertised submission", err)
			}
		}
		if _, err := censusAssignRecord(task, record, packet(sc.RetainedWorkspaceEvidenceVersionV4, dw.SuppliedResponseLimits{})); err == nil {
			t.Fatal("invalid limits accepted")
		}
		p := packet(sc.RetainedWorkspaceEvidenceVersionV4, selected)
		p.Binding.LeadID = "other"
		if _, err := censusAssignRecord(task, record, p); err == nil {
			t.Fatal("mismatched binding accepted")
		}
	})
}
