package sourcecontinuation

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func TestSharedTraceBindsStoredBytesAndObject(t *testing.T) {
	privateRoot := func() (*publication.Root, error) {
		path := t.TempDir()
		if err := os.Chmod(path, 0700); err != nil {
			return nil, err
		}
		return publication.OpenRoot(path)
	}
	root, err := privateRoot()
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), end)
	defer cancel()
	budget, err := NewCallerBudgetV3(end, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	arcs := []byte(`[{"From":"` + string(bytes.Repeat([]byte("a"), 64)) + `","To":"b","Weight":1}]`)
	original := append([]byte(`{"Target":"root","SharedPartitionArcs":`), arcs...)
	original = append(original, `,"ReferenceGaps":null}`...)
	s := storedBatchView{root: root}
	trace, err := s.shareArcs(ctx, root, bytes.Clone(original), budget)
	if err != nil || bytes.Equal(trace, original) {
		t.Fatal("expected compact trace", err)
	}
	id := cat.NativeDigestV3(trace)
	if err := verifyMixedTrace(ctx, root, trace, id, budget); err != nil {
		t.Fatal(err)
	}
	if err := verifyMixedTrace(ctx, root, trace, cat.NativeDigestV3(original), budget); err == nil {
		t.Fatal("accepted expanded identity for compact bytes")
	}
	var v struct{ SharedPartitionArcs publication.StoredObject }
	if err := json.Unmarshal(trace, &v); err != nil {
		t.Fatal(err)
	}
	got, err := publication.ReadObject(root, "folder-partition-arcs-", v.SharedPartitionArcs)
	if err != nil || !bytes.Equal(got, arcs) {
		t.Fatal("arc bytes differ", err)
	}
	other, err := privateRoot()
	if err != nil {
		t.Fatal(err)
	}
	if verifyMixedTrace(ctx, other, trace, id, budget) == nil {
		t.Fatal("accepted missing shared object")
	}
	wrong, err := publication.StoreObject(root, "folder-partition-arcs-", []byte("[]"))
	if err != nil {
		t.Fatal(err)
	}
	replacement, _ := json.Marshal(wrong)
	if verifyMixedTrace(ctx, root, bytes.Replace(trace, s.arcRef, replacement, 1), id, budget) == nil {
		t.Fatal("accepted substituted genuine object")
	}
}
