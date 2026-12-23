package retainedoperation

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"encoding/json"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedmanifest"
	mixedfixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/sourceobject"
)

func TestMixedReferenceRetention(t *testing.T) {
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
	raw, err := ExportNativeReference(context.Background(), root, ref, MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := retainedmanifest.AdmitNativeReference(t.Context(), root, raw, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := publication.ReadObjectExactContext(context.Background(), root, retainedmanifest.MixedParentPrefix, ref)
	if err != nil || !bytes.Equal(parent, stored) {
		t.Fatal("parent differs", err)
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[sourceobject.Identity]bool{}
	for _, o := range m.Observations {
		if o.Source == nil {
			continue
		}
		seen[*o.Source] = true
		got, err := store.Get(*o.Source)
		if err != nil || got.Identity != *o.Source {
			t.Fatal("source unavailable", err)
		}
	}
	if len(seen) != 1 {
		t.Fatal("equal source bytes not deduplicated")
	}
	before, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ExportNativeReference(context.Background(), root, ref, MixedRetentionLimits{})
	if err != nil || !bytes.Equal(raw, again) {
		t.Fatal("retention not idempotent", err)
	}
	after, err := os.ReadDir(path)
	if err != nil || len(before) != len(after) {
		t.Fatal("duplicate parent/source objects", err)
	}
	parentCount := 0
	for _, f := range after {
		if strings.HasPrefix(f.Name(), retainedmanifest.MixedParentPrefix) {
			parentCount++
		}
	}
	var record graphprovenance.NativeRecord
	_ = json.Unmarshal(parent, &record)
	unique := map[sourceobject.Identity]bool{}
	for id := range seen {
		unique[id] = true
	}
	for _, row := range record.Operations {
		if row.Protocol != nil {
			unique[row.Protocol.Identity] = true
		}
	}
	if record.Seed != nil {
		unique[record.Seed.Identity] = true
	}
	if parentCount != 1 || len(after) != 1+len(unique) {
		t.Fatalf("unexpected retained objects parents=%d all=%d", parentCount, len(after))
	}
	// Removing the parent blocks semantic admission; metadata remains inspectable.
	if err := os.Remove(filepath.Join(path, retainedmanifest.MixedParentPrefix+ref.ID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err := retainedmanifest.CheckMetadataV2(raw); err != nil {
		t.Fatal(err)
	}
	if _, err := publication.ReadObjectExactContext(context.Background(), root, retainedmanifest.MixedParentPrefix, ref); err == nil {
		t.Fatal("missing parent resolved")
	}
}

func TestMixedReferenceRetentionPreflight(t *testing.T) {
	for _, tc := range []struct {
		name    string
		limits  MixedRetentionLimits
		cancel  bool
		invalid bool
	}{
		{name: "zero", limits: MixedRetentionLimits{MaxObjectBytes: new(uint64(0))}},
		{name: "carrier", limits: MixedRetentionLimits{MaxCarrierBytes: new(uint64(1))}},
		{name: "object", limits: MixedRetentionLimits{MaxObjectBytes: new(uint64(1))}},
		{name: "cancel", cancel: true}, {name: "invalid", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := t.TempDir()
			if err := os.Chmod(path, 0700); err != nil {
				t.Fatal(err)
			}
			root, err := publication.OpenRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			_, ref := mixedfixture.MixedReferenceParent(t, true, root)
			before, err := os.ReadDir(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			input := ref
			if tc.invalid {
				input = publication.StoredObject{}
			}
			raw, err := ExportNativeReference(ctx, root, input, tc.limits)
			if err == nil || raw != nil {
				t.Fatal("invalid export succeeded")
			}
			files, err := os.ReadDir(path)
			if err != nil || len(files) != len(before) {
				t.Fatal("preflight wrote dependencies", err)
			}
		})
	}
	if raw, err := ExportNativeReference(context.Background(), nil, publication.StoredObject{}, MixedRetentionLimits{}); err == nil || raw != nil {
		t.Fatal("missing host root accepted")
	}
}
