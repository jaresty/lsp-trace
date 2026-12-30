package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// This guard starts on the ordinary reopen/read path. The optimized path must
// preserve its output while performing full semantic/numerical admission once.
func TestReadOperationSingleAdmission(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	original, run, index := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	for _, mode := range []string{"read", "export", "claim"} {
		t.Run(mode, func(t *testing.T) {
			count := 0
			testHookReferenceReaderFor = func() { count++ }
			defer func() { testHookReferenceReaderFor = nil }()
			owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			selection := Selection{Packet: &PacketRequest{Task: index.Index[0].Task, Page: PageRequest{Size: 12}}}
			if mode == "export" {
				selection = Selection{Export: &ReferenceExportRequest{}}
			}
			if mode == "claim" {
				work, err := owner.AcquireWork(ctx, run, "operation-worker", "operation-request")
				if err != nil || work.Selection == nil {
					t.Fatal(work, err)
				}
				selection = *work.Selection
			}
			got, err := operation.ReadContext(ctx, run, selection)
			if err != nil {
				t.Fatal(err)
			}
			if count != 1 {
				t.Errorf("full admissions = %d, want 1", count)
			}
			if _, err := operation.ReadContext(ctx, run, selection); !errors.Is(err, ErrInvalid) {
				t.Fatal("handoff reused", err)
			}
			if operation.owner != nil || operation.reader != nil || operation.admitted.Run != "" {
				t.Fatal("consumed operation retained admission")
			}
			want, err := owner.ReadContext(ctx, run, selection)
			if err != nil {
				t.Fatal(err)
			}
			a, _ := json.Marshal(got)
			z, _ := json.Marshal(want)
			if string(a) != string(z) {
				t.Error("baseline view/cursor bytes differ")
			}
			if count != 2 {
				t.Errorf("ordinary read did not freshly admit: %d", count)
			}
		})
	}
	t.Run("concurrent-consume", func(t *testing.T) {
		_, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
		if err != nil {
			t.Fatal(err)
		}
		results := make(chan error, 2)
		selection := Selection{Packet: &PacketRequest{Task: index.Index[0].Task}}
		for i := 0; i < 2; i++ {
			go func() { _, err := operation.ReadContext(ctx, run, selection); results <- err }()
		}
		a, b := <-results, <-results
		if !(a == nil && errors.Is(b, ErrInvalid) || b == nil && errors.Is(a, ErrInvalid)) {
			t.Fatalf("one-shot concurrency: %v / %v", a, b)
		}
	})
}
