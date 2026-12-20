//go:build lsp_trace_controlled_describe_fixture && lsp_trace_fast_terminal

package applicationinventory

import (
	"context"
	"reflect"
	"testing"
	"time"

	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/scopejob"
)

// The existing fast-terminal fixture forces the streaming representation; all
// creation, enumeration, stored readback and one-shot handoff use their owners.
// No provider or native execution is involved.
func TestEnumerationIndexedHandoffCancellationOnly(t *testing.T) {
	t.Setenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL", "1")
	for _, timed := range []bool{false, true} {
		t.Run(map[bool]string{false: "absent", true: "external"}[timed], func(t *testing.T) {
			ec := *enumerationTestConfig(t, 9).Enumeration
			var err error
			ec.Selection, err = scopejob.FreezeSelection([]string{"go"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, vector, _ := is.InventoryRetainedBatchQuoteV1(1)
			c, err := RetainedAcquisitionConfig(ec, 64<<20, InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: vector})
			if err != nil {
				t.Fatal(err)
			}
			c, err = OrdinaryEnumerationFunding(c, false, false)
			if err != nil {
				t.Fatal(err)
			}
			c.AcquisitionLimits.FirstFolder = true
			c.AcquisitionLimits.PartitionCursorV2 = true
			c.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
			c, err = BindFolderEnumerationFunding(c, ec.Budget)
			if err != nil {
				t.Fatal(err)
			}
			s := ownedTestStore(t)
			ctx := context.Background()
			if timed {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(2*time.Hour))
				defer cancel()
			}
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			j, err := s.Create(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			st, err := s.Enumerate(ctx, j.RunID, j.Head)
			if err != nil || !st.HasLiveFolderIndex() {
				t.Fatal(st, err)
			}
			_, before, err := s.head(st.RunID)
			if err != nil {
				t.Fatal(err)
			}
			cancelled, stop := context.WithCancel(ctx)
			stop()
			if _, _, err = s.IndexedFolderOwner(cancelled, st); err == nil {
				t.Fatal("cancelled handoff admitted")
			}
			_, unchanged, err := s.head(st.RunID)
			if err != nil || string(unchanged) != string(before) {
				t.Fatal("cancelled handoff changed head", err)
			}
			expected := is.PendingIndexedFolder(s.Root, st.RunID, before, st.folderIndex, time.Time{})
			got, proof, err := s.IndexedFolderOwner(ctx, st)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, expected) {
				t.Fatal("indexed handoff manufactured timer metadata")
			}
			cancel()
			if _, _, _, _, err = proof.Take(ctx); err == nil {
				t.Fatal("cancelled claim consumption admitted")
			}
			if _, _, err = s.IndexedFolderOwner(context.Background(), st); err == nil {
				t.Fatal("spent indexed head replayed")
			}
		})
	}
}
