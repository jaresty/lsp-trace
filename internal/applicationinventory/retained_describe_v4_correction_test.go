//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// These are controlled store-invariant fixtures, not an owner repair path.
func TestRetainedDescribeV4CompletionSelectorBothDirections(t *testing.T) {
	base := os.Getenv("LSP_TRACE_RETAINED_REFERENCE_CASE")
	if base == "" {
		t.Skip("offline synthetic retained fixture not supplied")
	}
	inputs := map[string][]byte{}
	for _, name := range []string{"mixed-group-prep-evidence/controlled-delivery/mixed-collection.json", "offline-complete-pins.aFYK97/fixture-config.json"} {
		raw, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			t.Fatal(err)
		}
		inputs[name] = raw
	}
	t.Cleanup(func() {
		for name, before := range inputs {
			after, err := os.ReadFile(filepath.Join(base, name))
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("P3 read-only fixture input changed: %s: %v", name, err)
			}
			t.Logf("P3 input %s before=%x after=%x", name, sha256.Sum256(before), sha256.Sum256(after))
		}
	})
	for _, tc := range []struct {
		name, schema  string
		marker, allow bool
	}{
		{"unmarked-v4", sc.RetainedWorkspaceEvidenceVersionV4, false, false},
		{"unmarked-v3", sc.RetainedWorkspaceEvidenceVersionV3, false, true},
		{"unmarked-generic", "lsp-trace.mixed-folder-describe.v1", false, true},
		{"marked-generic", "lsp-trace.mixed-folder-describe.v1", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, task := referenceV3SmallFixture(t)
			ctx := v4Context(t)
			if tc.marker {
				var err error
				task, err = s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID)
				if err != nil {
					t.Fatal(err)
				}
			}
			h, raw, err := s.headContext(ctx, task.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if h.Completion.Limits.MaxSemanticBytes != 2048 || h.Completion.Limits.MaxAdapterBytes != 4096 {
				t.Fatal("fixture limits changed")
			}
			b, err := cat.NewObservationalCallerBudgetV3(time.Now().Add(30*time.Second), 0)
			if err != nil {
				t.Fatal(err)
			}
			v, err := s.state(ctx, h, b)
			if err != nil {
				t.Fatal(err)
			}
			ref := v.Prepared[0]
			if tc.schema == sc.RetainedWorkspaceEvidenceVersionV4 && !tc.marker {
				var payload uint64
				ref, payload, err = sc.ReconcileRetainedWorkspaceEvidenceV4(ctx, s.Root, ref, task.RunID, v.Report.Census[0].ID, v.Interpreter, h.Completion.Limits, b)
				if err != nil {
					t.Fatal(err)
				}
				h.Completion.Payloads[0] = payload
			} else if tc.schema == "lsp-trace.mixed-folder-describe.v1" {
				encoded, e := publication.ReadObject(s.Root, "inventory-evidence-", ref)
				if e != nil {
					t.Fatal(e)
				}
				var evidence referenceEvidenceV4Test
				if json.Unmarshal(encoded, &evidence) != nil {
					t.Fatal("decode fixture")
				}
				evidence.Schema = tc.schema
				encoded, e = json.Marshal(evidence)
				if e != nil {
					t.Fatal(e)
				}
				ref, e = publication.StoreObject(s.Root, "inventory-evidence-", encoded)
				if e != nil {
					t.Fatal(e)
				}
			}
			v.Prepared[0] = ref
			h.Input = ref
			h.Completion.Inputs[0] = ref.Bytes
			h.State, err = s.saveState(ctx, v, b)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.buildDelivery(ctx, &h, b); err != nil {
				t.Fatal(err)
			}
			h.Acceptance += "-bidirectional-control"
			if _, err = s.change(ctx, raw, h); err != nil {
				t.Fatal(err)
			}
			receiptEnd := h.AcceptanceDeadline
			if h.RetainedDescribeRevision != nil {
				receiptEnd = h.RetainedDescribeRevision.OperationReceiptDeadline
			}
			if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, receiptEnd)); err != nil {
				t.Fatal(err)
			}
			next, err := s.SubmitRecord(ctx, task.TaskID, recordBinding(v, 0), recordAnswer())
			if tc.allow {
				if err != nil || next.Sequence != 2 {
					t.Fatalf("P1 legitimate legacy completion rejected: %v", err)
				}
				t.Log("P1 legacy completion preserved: PASS")
			} else {
				if err == nil {
					t.Fatal("P1 completion admitted inconsistent retained contract selector")
				}
				current, e := s.Task(context.Background(), task.RunID, "")
				if e != nil || current.Status != "UNCERTAIN_SPENT" {
					t.Fatal("P3 mismatched completion must remain spent", e)
				}
				t.Log("P1 inconsistent completion refused: PASS")
			}
		})
	}
}
