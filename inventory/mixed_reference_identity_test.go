package inventory

import (
	"bytes"
	"context"
	"lsp-trace/internal/publication"
	rm "lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/retainedoperation"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/sourceobject"
	"os"
	"testing"
)

func TestMixedSnapshotAndProviderInventorySharedSourceObject(t *testing.T) {
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, ref := fixture.MixedReferenceParent(t, true, root)
	raw, err := retainedoperation.ExportNativeReference(t.Context(), root, ref, retainedoperation.MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := rm.CheckMetadataV2(raw)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	observation := manifest.Observations[0]
	if observation.Source == nil {
		t.Fatal("source absent")
	}
	object, err := store.Get(*observation.Source)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	var objects ReferenceObjects = store
	id, err := objects.Publish(object.Bytes)
	if err != nil || id != *observation.Source {
		t.Fatal("consumer identities differ", err)
	}
	reader := &referenceReader{ctx: context.Background(), deps: ReferenceDependencies{Artifacts: root, Objects: objects}, objects: map[sourceobject.Identity][]byte{}, encoding: manifest.PositionEncoding}
	for _, b := range manifest.Bindings {
		if b.Range == nil || b.URI != observation.URI {
			continue
		}
		body, err := reader.body(ReferenceMember{ID: b.ID, URI: b.URI, Range: *b.Range, Source: &id, Status: "AVAILABLE"})
		if err != nil || !bytes.Contains(object.Bytes, []byte(body)) {
			t.Fatal("inventory cannot read mixed retained object", err)
		}
		break
	}
	after, err := os.ReadDir(path)
	if err != nil || len(after) != len(before) {
		t.Fatal("provider consumer duplicated shared source object", err)
	}
}
