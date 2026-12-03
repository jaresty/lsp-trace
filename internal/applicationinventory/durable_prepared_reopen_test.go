//go:build (darwin || linux) && lsp_trace_controlled_describe_fixture

package applicationinventory

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/publication"
)

// Existing connected-owner positive control: two genuine selected admissions
// under this run's own grant, no historical fixture or manufactured task. Both
// pipe batches execute in this test process; no child process is launched.
func TestConnectedPreparedBytesSurviveOrdinaryStoreReopen(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "store")
	for _, p := range []string{dir, filepath.Join(base, "source")} {
		if err = os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	var first, last InventoryJobStatus
	var expected []byte
	runInventoryPipeBatch(t, dir, "", "connected-first", func(j InventoryJobStatus, b []byte) { first = j; expected = bytes.Clone(b) })
	runInventoryPipeBatch(t, dir, first.RunID, "connected-success", func(j InventoryJobStatus, b []byte) {
		last = j
		if j.RunID != first.RunID || bytes.Equal(expected, b) {
			t.Fatal("not distinct same-run admissions")
		}
	})
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := DurableStore{Root: root, Directory: dir}
	ctx := context.Background()
	task, sealErr := s.Seal(ctx, last.RunID, last.Head)
	closeErr := root.Close()
	if sealErr != nil || closeErr != nil || task.Phase != "Describe" {
		t.Fatalf("seal did not issue Describe: %s %v %v", task.Phase, sealErr, closeErr)
	}
	root, err = publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	s = DurableStore{Root: root, Directory: dir}
	st, err := s.JobStatus(ctx, first.RunID)
	if err != nil || st.TaskID != task.TaskID || st.TaskID == "" {
		t.Fatal("reopened task lookup", err)
	}
	next, err := s.Task(ctx, st.RunID, st.TaskID)
	if err != nil || next.Phase != "Describe" || len(next.Artifacts) != 1 || next.Artifacts[0].Bytes != len(expected) || len(expected) == 0 {
		t.Fatal("reopened task metadata", err)
	}
	var got []byte
	for len(got) < len(expected) {
		page, e := s.Read(ctx, st.RunID, next.TaskID, next.Artifacts[0].ID, len(got), 32<<10)
		if e != nil || len(page.Data) == 0 || page.Offset != len(got) || page.Total != len(expected) {
			t.Fatal("cursor page", e)
		}
		got = append(got, page.Data...)
	}
	if !bytes.Equal(got, expected) {
		t.Fatal("cursor bytes differ from same-run first prepared admission")
	}
	t.Logf("same-run connected producer and reopened Describe cursor agree: %d bytes", len(got))
}
