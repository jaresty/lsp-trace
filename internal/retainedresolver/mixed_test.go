package retainedresolver_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/retainedoperation"
	mixedfixture "lsp-trace/internal/retainedprojectiontestfixture"
	resolver "lsp-trace/internal/retainedresolver"
	"lsp-trace/internal/sourceobject"
)

type mixedLookup struct {
	store *sourceobject.Store
	gets  int
	wrong bool
}

func (l *mixedLookup) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	l.gets++
	o, e := l.store.Get(id)
	if l.wrong {
		o.Bytes = append(o.Bytes, 'x')
	}
	return o, e
}

func TestMixedReferenceResolution(t *testing.T) {
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	parent, ref := mixedfixture.MixedReferenceParent(t, true, root)
	raw, err := retainedoperation.ExportNativeReference(context.Background(), root, ref, retainedoperation.MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	lookup := &mixedLookup{store: store}
	deps := resolver.Dependencies{Objects: lookup}
	resolve := func(binding, observation string) (resolver.Result, error) {
		run, e := resolver.NewNativeResolution(t.Context(), root, raw, nil, deps, nil)
		if e != nil {
			return resolver.Result{}, e
		}
		return run(binding, observation)
	}
	m, err := retainedmanifest.CheckMetadataV2(raw)
	admit := func() error { _, e := resolver.NewNativeResolution(t.Context(), root, raw, nil, deps, nil); return e }
	if err == nil {
		err = admit()
	}
	if err != nil || m.Parent.Object.Bytes != len(parent) {
		t.Fatal("parent", err)
	}
	if lookup.gets != 0 {
		t.Fatal("metadata/parent validation read source objects")
	}
	b := m.Bindings[0]
	if _, err := resolve(b.ID, ""); !resolver.IsCode(err, resolver.CodeAmbiguous) {
		t.Fatal("ambiguous source selected", err)
	}
	if lookup.gets != 0 {
		t.Fatal("ambiguous source fetched")
	}
	id := b.Candidates[0]
	result, err := resolve(b.ID, id)
	if err != nil || len(result.Object.Bytes) == 0 || lookup.gets != 1 {
		t.Fatal("selected resolution", err)
	}
	lookup.wrong = true
	if _, err := resolve(b.ID, id); !resolver.IsCode(err, resolver.CodeIdentityMismatch) {
		t.Fatal("wrong returned bytes", err)
	}
	lookup.wrong = false
	sourcePath := filepath.Join(path, strings.TrimPrefix(result.Object.Identity.Digest, "sha256:"))
	if err := os.WriteFile(sourcePath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(b.ID, id); !resolver.IsCode(err, resolver.CodeCorrupt) {
		t.Fatal("corrupt source", err)
	}
	if err := os.Remove(sourcePath); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(b.ID, id); !resolver.IsCode(err, resolver.CodeMissing) {
		t.Fatal("missing source", err)
	}
	if err := admit(); err != nil {
		t.Fatal("missing external source blocked parent admission", err)
	}
	parentPath := filepath.Join(path, retainedmanifest.MixedParentPrefix+ref.ID+".json")
	if err := os.WriteFile(parentPath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := admit(); !resolver.IsCode(err, resolver.CodeParentCorrupt) {
		t.Fatal("corrupt parent", err)
	}
	if err := os.Remove(parentPath); err != nil {
		t.Fatal(err)
	}
	if err := admit(); !resolver.IsCode(err, resolver.CodeParentMissing) {
		t.Fatal("missing parent", err)
	}
	if _, err := retainedmanifest.CheckMetadataV2(raw); err != nil {
		t.Fatal("metadata rejected after dependency loss", err)
	}
}
