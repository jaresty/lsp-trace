//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

// Simulated successors; the initial wire fields and argv layout are reconstructed
// from the clustered fixture's retained PrepareInputs response. No real store.
func TestStrictPendingHandoff(t *testing.T) {
	const store = "/simulated/publication root"
	prep := func(id string) []string {
		return []string{"lsp-trace", "census", "durable", "prepare", "run", id, "--publication-root", store}
	}
	wire := func(phase, id, prev string, seq int) []byte {
		ops := map[string][]string{"current_task": {"lsp-trace", "census", "durable", "task", "run", "--publication-root", store}}
		if phase == "PrepareInputs" {
			ops["prepare"] = prep(id)
		}
		debit := seq
		if phase == "Describe" {
			debit = 3
		}
		b, err := json.Marshal(map[string]any{"Schema": "lsp-trace.durable-inventory-task.v1", "RunID": "run", "TaskID": id, "PreviousTaskID": prev, "Phase": phase, "Status": "PENDING", "Sequence": seq, "Used": 125082503 + debit, "Work": 32 * (125082503 + debit), "Packets": 3 + debit, "RunDeadlineUnixNano": 123, "DeadlineUnixNano": 123, "Role": "controller", "Actor": "", "Prompt": "", "PromptSHA256": "", "SemanticReservedNS": 0, "RequiredInputNextOffset": 0, "InputIndexBytes": 0, "Artifacts": nil, "Authority": 0, "Accepted": false, "Completeness": "UNKNOWN", "Contract": map[string]any{"Version": "lsp-trace.census-task-contract.v1", "Operations": ops, "ResponseSchema": "", "Encoding": "", "Rules": "Prepare the next frozen source input once; no response body or judgment. After lost output observe current_task. Never retry an uncertain spent claim. Preparation is not publication.", "Example": "", "MaxSubmissionBytes": 0, "MaxSemanticBytes": 0, "StepByteLimit": 67108864, "RunByteLimit": 0, "StepPacketLimit": 64, "RunPacketLimit": 0}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	first := wire("PrepareInputs", "one", "", 1)
	second := wire("PrepareInputs", "two", "one", 2)
	describe := wire("Describe", "three", "two", 1)
	for _, tc := range []struct {
		name       string
		initial    []byte
		replies    [][]byte
		refuse, ok bool
	}{
		{"immediate", describe, nil, false, true}, {"two prepares", first, [][]byte{second, describe}, false, true}, {"no progress", first, [][]byte{first}, false, false}, {"refusal with plausible output", first, [][]byte{describe}, true, false}, {"unexpected phase", wire("Reviewer", "one", "", 1), nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got, err := strictPendingDescribe(tc.initial, "run", store, func(argv []string, body []byte) ([]byte, error) {
				if calls >= len(tc.replies) || !slices.Equal(argv, prep([]string{"one", "two"}[calls])) || body != nil {
					t.Fatalf("unexpected prepare %q", argv)
				}
				b := tc.replies[calls]
				calls++
				if tc.refuse {
					return b, errors.New("refused")
				}
				return b, nil
			})
			if calls != len(tc.replies) || (err == nil) != tc.ok || tc.ok && string(got) != string(describe) {
				t.Fatalf("calls=%d error=%v describe=%t", calls, err, string(got) == string(describe))
			}
		})
	}
}
