//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"strings"
	"testing"
)

func TestInventoryConsumerAttachment(t *testing.T) {
	for _, tc := range []string{"valid", "v3", "unknown-schema", "manifest-mismatch", "ambiguous", "pending", "changed-task", "large", "binding"} {
		t.Run(tc, func(t *testing.T) {
			f, s := contextFixture()
			for k, r := range f.records {
				r.Schema = sc.RetainedWorkspaceEvidenceVersionV4
				f.records[k] = r
			}
			r := f.records[2]
			switch tc {
			case "v3":
				r.Schema = sc.RetainedWorkspaceEvidenceVersionV3
			case "unknown-schema":
				r.Schema = ""
			case "manifest-mismatch":
				s.Manifest = json.RawMessage(`{"Root":{"NodeID":"node"}}`)
			case "ambiguous":
				other := f.records[8]
				other.Manifest = r.Manifest
				f.records[8] = other
			case "pending":
				f.work.Task.Status = "PENDING"
				f.current = f.work.Task
			case "changed-task":
				f.current.TaskID = "other"
			case "binding":
				r.Binding.SHA256 = "wrong"
			}
			f.records[2] = r
			store := "/explicit store"
			if tc == "large" {
				store = strings.Repeat("x", 48<<10)
			}
			var out bytes.Buffer
			e := writeCensusInventoryConsumer(context.Background(), f, s, store, &out)
			if tc != "valid" {
				if e == nil || out.Len() != 0 {
					t.Fatal("P2 attachment refusal must produce zero output", e)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			var h censusInventoryContextHandoff
			if json.Unmarshal(out.Bytes(), &h) != nil || h.Version != censusConsumerVersion || h.Binding != r.Binding || h.CanSubmit {
				t.Fatal("P1/P2 handoff")
			}
			for _, section := range []string{"context", "root", "dependencies"} {
				argv := h.Operations[section]
				if len(argv) != 12 || argv[3] != "consumer-view" || argv[6] != section || argv[7] != "-" || argv[11] != store {
					t.Fatal("P5 pinned argv", argv)
				}
			}
			for _, bad := range []string{"Assignment", "RetainedInstructions", "COMPLETE", "ResponseTemplate"} {
				if strings.Contains(out.String(), bad) {
					t.Fatal("P5 authoring payload", bad)
				}
			}
			if !strings.Contains(h.Instructions, "not a prerequisite") || !strings.Contains(h.Instructions, "unread helpers") {
				t.Fatal("P4 consumer reading contract")
			}
			t.Log("P1/P2/P4/P5 consumer attachment positive contract")
		})
	}
}

func TestInventoryConsumerDispatch(t *testing.T) {
	var out, diag bytes.Buffer
	code := runCensusDurable([]string{"inventory-consumer"}, strings.NewReader(""), &out, &diag)
	if code == 0 || out.Len() != 0 || !strings.Contains(diag.String(), "inventory-consumer:") {
		t.Fatalf("P1 consumer dispatch: code=%d stdout=%q diagnostic=%q", code, out.String(), diag.String())
	}
	t.Log("P1 consumer dispatch uses separate contract")
}
