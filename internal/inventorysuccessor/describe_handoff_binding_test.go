//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
)

func TestDescribeHandoffBindingRetainedPolicy(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	h := preparedDescribeHandoff{
		Owner: hashLabelV2("owner"), Run: "run", Denominator: "den", Audit: "audit",
		Receipt: publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: 1},
		Grant: reservedFolderController{Job: jobV2{
			Application:      hashLabelV2(partitionHandoffDomain + "census"),
			Scope:            hashLabelV2(partitionHandoffDomain + "one-existing-controller"),
			SemanticPolicies: []string{hashLabelV2(partitionHandoffDomain + preparedDescribeUntimedPolicy)},
		}},
	}
	for name, mutate := range map[string]func(*preparedDescribeHandoff){
		"valid-historical": func(*preparedDescribeHandoff) {},
		"run":              func(h *preparedDescribeHandoff) { h.Run = "other" },
		"denominator":      func(h *preparedDescribeHandoff) { h.Denominator = "other" },
		"owner":            func(h *preparedDescribeHandoff) { h.Owner = "" },
		"operation":        func(h *preparedDescribeHandoff) { h.OperationEnd = 1 },
		"task":             func(h *preparedDescribeHandoff) { h.TaskExpiry = 1 },
		"capture":          func(h *preparedDescribeHandoff) { h.CaptureExpiry = 1 },
		"grant":            func(h *preparedDescribeHandoff) { h.Grant.Expires = 1 },
		"active":           func(h *preparedDescribeHandoff) { h.Grant.Charge.ActiveNS = 1 },
		"child-active":     func(h *preparedDescribeHandoff) { h.Grant.Child[8] = 1 },
		"audit":            func(h *preparedDescribeHandoff) { h.Audit = "" },
		"receipt":          func(h *preparedDescribeHandoff) { h.Receipt = publication.StoredObject{} },
		"policy":           func(h *preparedDescribeHandoff) { h.Grant.Job.SemanticPolicies = nil },
		"missing-evidence": func(h *preparedDescribeHandoff) { h.Evidence = &h.Receipt },
	} {
		t.Run(name, func(t *testing.T) {
			v := h
			mutate(&v)
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := publication.StoreObject(root, preparedDescribeHandoffNamespace, raw)
			if err != nil {
				t.Fatal(err)
			}
			want := name == "valid-historical"
			if got := VerifyDescribeHandoffBinding(context.Background(), root, ref, "run", "den", "completion"); got != want {
				t.Fatalf("retained binding accepted = %v, want %v", got, want)
			}
			canceled, cancel := context.WithCancel(context.Background())
			cancel()
			for _, ctx := range []context.Context{nil, canceled} {
				if VerifyDescribeHandoffBinding(ctx, root, ref, "run", "den", "completion") {
					t.Fatal("unavailable context accepted")
				}
			}
		})
	}
}
