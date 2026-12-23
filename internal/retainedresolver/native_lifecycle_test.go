package retainedresolver_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedlifecycle"
	"lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/retainedoperation"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	resolver "lsp-trace/internal/retainedresolver"
	"lsp-trace/internal/sourceobject"
)

type nativeLifecycle struct{ state retainedlifecycle.State }

func (l *nativeLifecycle) State(retainedlifecycle.Key) retainedlifecycle.State { return l.state }

func nativeResolutionFixture(t *testing.T) (*publication.Root, []byte, retainedmanifest.ManifestV2, *mixedLookup) {
	t.Helper()
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	_, ref := fixture.MixedReferenceParent(t, true, root)
	raw, err := retainedoperation.ExportNativeReference(t.Context(), root, ref, retainedoperation.MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := retainedmanifest.CheckMetadataV2(raw)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	return root, raw, m, &mixedLookup{store: store}
}

func TestNativeResolutionLifecycleRefusesBeforeSourceLookup(t *testing.T) {
	root, raw, m, lookup := nativeResolutionFixture(t)
	lifecycle := &nativeLifecycle{}
	resolve, err := resolver.NewNativeResolution(t.Context(), root, raw, nil, resolver.Dependencies{Objects: lookup, Lifecycle: lifecycle}, nil)
	if err != nil {
		t.Fatal(err)
	}
	binding := m.Bindings[0]
	for _, tc := range []struct {
		state retainedlifecycle.State
		code  resolver.Code
	}{
		{retainedlifecycle.StateMissing, resolver.CodeMissing},
		{retainedlifecycle.StateCorrupt, resolver.CodeCorrupt},
		{retainedlifecycle.StateWithheld, resolver.CodeWithheld},
		{retainedlifecycle.StateCollected, resolver.CodeCollected},
		{retainedlifecycle.StateDeleted, resolver.CodeDeleted},
	} {
		lifecycle.state = tc.state
		if _, err := resolve(binding.ID, binding.Candidates[0]); !resolver.IsCode(err, tc.code) {
			t.Fatalf("%s: %v", tc.state, err)
		}
		if lookup.gets != 0 {
			t.Fatal("lifecycle refusal fetched source")
		}
	}
	lifecycle.state = retainedlifecycle.StateUnknown
	first, err := resolve(binding.ID, binding.Candidates[0])
	if err != nil || len(first.Object.Bytes) == 0 {
		t.Fatal(err)
	}
}

// Unlike sourceobject.Store, this controlled dependency never copies its bytes.
// Every successful Get returns the same backing array.
type sharedBufferLookup struct {
	object sourceobject.Object
	calls  int
}

func (l *sharedBufferLookup) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	l.calls++
	if id != l.object.Identity {
		return sourceobject.Object{}, &sourceobject.Error{Code: sourceobject.CodeMissing}
	}
	return l.object, nil
}

func TestNativeResolutionOwnsLookupBytes(t *testing.T) {
	for _, direction := range []string{"result-to-lookup", "lookup-to-result"} {
		t.Run(direction, func(t *testing.T) {
			root, raw, m, storeLookup := nativeResolutionFixture(t)
			binding := m.Bindings[0]
			initial, err := resolver.NewNativeResolution(t.Context(), root, raw, nil, resolver.Dependencies{Objects: storeLookup}, nil)
			if err != nil {
				t.Fatal(err)
			}
			seed, err := initial(binding.ID, binding.Candidates[0])
			if err != nil || len(seed.Object.Bytes) == 0 {
				t.Fatal("source fixture", err)
			}
			lookup := &sharedBufferLookup{object: seed.Object}
			resolve, err := resolver.NewNativeResolution(t.Context(), root, raw, nil, resolver.Dependencies{Objects: lookup}, nil)
			if err != nil {
				t.Fatal(err)
			}
			first, err := resolve(binding.ID, binding.Candidates[0])
			if err != nil {
				t.Fatal(err)
			}
			second, err := resolve(binding.ID, binding.Candidates[0])
			if err != nil {
				t.Fatal(err)
			}
			if lookup.calls != 2 {
				t.Fatal("controlled lookup was not used twice", lookup.calls)
			}
			original := string(lookup.object.Bytes)
			if direction == "result-to-lookup" {
				first.Object.Bytes[0] ^= 1
				if string(lookup.object.Bytes) != original || string(second.Object.Bytes) != original {
					t.Fatal("resolver result mutated shared lookup buffer or sibling result")
				}
			} else {
				lookup.object.Bytes[0] ^= 1
				if string(first.Object.Bytes) != original || string(second.Object.Bytes) != original {
					t.Fatal("shared lookup buffer mutated previously returned resolver results")
				}
			}
		})
	}
}

func TestNativeResolutionCancellationPrecedesLookup(t *testing.T) {
	root, raw, m, lookup := nativeResolutionFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	resolve, err := resolver.NewNativeResolution(ctx, root, raw, nil, resolver.Dependencies{Objects: lookup}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	binding := m.Bindings[0]
	if _, err := resolve(binding.ID, binding.Candidates[0]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if lookup.gets != 0 {
		t.Fatal("cancelled resolution fetched source")
	}
}

func TestNativeResolutionRejectsRetiredManifestBeforeLookup(t *testing.T) {
	root, _, _, lookup := nativeResolutionFixture(t)
	raw := []byte(`{"schema_version":"lsp-trace.retained-availability-manifest.v1"}`)
	if _, err := retainedmanifest.CheckMetadataV2(raw); err == nil || !strings.Contains(err.Error(), "unsupported retained manifest schema") {
		t.Fatal("retired schema not explicitly refused", err)
	}
	if _, err := resolver.NewNativeResolution(t.Context(), root, raw, nil, resolver.Dependencies{Objects: lookup}, nil); !resolver.IsCode(err, resolver.CodeManifestMismatch) {
		t.Fatal(err)
	}
	if lookup.gets != 0 {
		t.Fatal("retired manifest caused source lookup")
	}
}
