package inventory

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"lsp-trace/internal/sourceobject"
)

type operationObjects struct {
	ReferenceObjects
	target sourceobject.Identity
	fault  string
	cancel context.CancelFunc
	reads  []sourceobject.Identity
}

func (s *operationObjects) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	s.reads = append(s.reads, id)
	if id == s.target {
		if s.cancel != nil {
			s.cancel()
		}
		if s.fault == "missing" {
			return sourceobject.Object{}, &sourceobject.Error{Code: sourceobject.CodeMissing}
		}
	}
	got, err := s.ReferenceObjects.Get(id)
	if err == nil && id == s.target {
		got.Bytes = bytes.Clone(got.Bytes)
		switch s.fault {
		case "digest":
			// An empty object has no same-length alternative byte string.
			if len(got.Bytes) == 0 {
				got.Bytes = []byte{1}
			} else {
				got.Bytes[0] ^= 1
			}
		case "length":
			got.Bytes = append(got.Bytes, ' ')
		case "identity":
			got.Identity.Digest = "sha256:changed"
		}
	}
	return got, err
}

func TestReadOperationDependencyFreshness(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	objects := &operationObjects{ReferenceObjects: deps.Objects}
	deps.Objects = objects
	original, run, index := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	selection := Selection{Packet: &PacketRequest{Task: index.Index[0].Task, Page: PageRequest{Size: 12}}}
	for _, target := range []string{"global-first", "global-last", "source"} {
		for _, fault := range []string{"missing", "digest", "length", "identity"} {
			t.Run(target+"/"+fault, func(t *testing.T) {
				objects.fault = ""
				owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
				if err != nil {
					t.Fatal(err)
				}
				var selectedSource ReferenceMember
				switch target {
				case "global-first":
					objects.target = operation.reader.resolved[0]
				case "global-last":
					objects.target = operation.reader.resolved[len(operation.reader.resolved)-1]
				case "source":
					for _, m := range owner.state.Partition.Members {
						if m.Source != nil {
							selectedSource = m
							objects.target = *m.Source
							break
						}
					}
				}
				objects.fault = fault
				restoreSource := func() {}
				if target == "source" {
					objects.fault = ""
					restoreSource = captureSourceFault(t, selectedSource, fault)
				}
				defer restoreSource()
				before, err := os.ReadFile(original.path)
				if err != nil {
					t.Fatal(err)
				}
				got, fastErr := operation.ReadContext(ctx, run, selection)
				_, freshErr := owner.ReadContext(ctx, run, selection)
				if target == "source" {
					// Git bytes already verified by this operation survive a later
					// source mutation. A distinct operation still refuses it.
					if fastErr != nil || freshErr == nil || reflect.DeepEqual(got, View{}) {
						t.Fatalf("source lifetime: operation=%v fresh=%v", fastErr, freshErr)
					}
				} else if fastErr == nil || freshErr == nil || fastErr.Error() != freshErr.Error() || !reflect.DeepEqual(got, View{}) {
					t.Fatalf("dependency refusal differs: fast=%v ordinary=%v", fastErr, freshErr)
				}
				code := sourceobject.CodeCorrupt
				if fault == "missing" {
					code = sourceobject.CodeMissing
				}
				if target != "source" && !sourceobject.IsCode(fastErr, code) {
					t.Fatalf("lost dependency error classification: %v", fastErr)
				}
				after, err := os.ReadFile(original.path)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("refused read mutated snapshot", err)
				}
				objects.fault = ""
				restoreSource()
				restored, err := owner.ReadContext(ctx, run, selection)
				if err != nil {
					t.Fatal("public read stayed poisoned", err)
				}
				if target == "source" && !reflect.DeepEqual(got, restored) {
					t.Fatal("first-byte lifetime changed delivered evidence")
				}
				objects.fault = fault
				if target == "source" {
					objects.fault = ""
					restoreSource = captureSourceFault(t, selectedSource, fault)
				}
				if _, err := owner.ReadContext(ctx, run, selection); err == nil {
					t.Fatal("public read borrowed old validation")
				}
				objects.fault = ""
				restoreSource()
			})
		}
	}
	// Every dependency, not just the selected examples above, is re-resolved in
	// its original admission order before selected sources are added.
	_, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	expected := append([]sourceobject.Identity(nil), operation.reader.resolved...)
	objects.reads = nil
	if _, err := operation.ReadContext(ctx, run, selection); err != nil {
		t.Fatal(err)
	}
	if len(objects.reads) < len(expected) || !reflect.DeepEqual(objects.reads[:len(expected)], expected) {
		t.Fatal("not all admitted objects freshly resolved in order")
	}
}

func TestReadOperationArtifactFreshness(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	original, run, index := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	selection := Selection{Packet: &PacketRequest{Task: index.Index[0].Task}}
	for _, kind := range []string{"acquisition", "partition"} {
		for _, fault := range []string{"missing", "corrupt"} {
			t.Run(kind+"/"+fault, func(t *testing.T) {
				owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
				if err != nil {
					t.Fatal(err)
				}
				name := acquisitionPrefix + owner.state.Batch.Reference.Acquisition.ID + ".json"
				if kind == "partition" {
					name = partitionDetailPrefix + owner.state.Partition.Detail.ID + ".json"
				}
				path := filepath.Join(deps.Artifacts.Path(), name)
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := os.WriteFile(path, raw, 0600); err != nil {
						t.Fatal(err)
					}
				}()
				if fault == "missing" {
					err = os.Remove(path)
				} else {
					changed := bytes.Clone(raw)
					changed[0] ^= 1
					err = os.WriteFile(path, changed, 0600)
				}
				if err != nil {
					t.Fatal(err)
				}
				_, fastErr := operation.ReadContext(ctx, run, selection)
				_, freshErr := owner.ReadContext(ctx, run, selection)
				if fastErr == nil || freshErr == nil || fastErr.Error() != freshErr.Error() {
					t.Fatalf("artifact refusal differs: fast=%v ordinary=%v", fastErr, freshErr)
				}
			})
		}
	}
}

func TestReadOperationCancellation(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	objects := &operationObjects{ReferenceObjects: deps.Objects}
	deps.Objects = objects
	original, run, index := startGroupFixture(t, b, deps, nil)
	selection := Selection{Packet: &PacketRequest{Task: index.Index[0].Task}}
	for _, stage := range []string{"before-reopen", "before-read", "during-refresh", "origin-context", "nil-read"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if stage == "before-reopen" {
				cancel()
				owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
				if !errors.Is(err, context.Canceled) || owner != nil || operation != nil {
					t.Fatal("reopen cancellation", err)
				}
				return
			}
			_, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			readCtx := ctx
			want := error(context.Canceled)
			switch stage {
			case "before-read":
				cancel()
			case "during-refresh":
				objects.target = operation.reader.resolved[0]
				objects.cancel = cancel
			case "origin-context":
				cancel()
				readCtx = context.Background()
			case "nil-read":
				readCtx = nil
				want = ErrInvalid
			}
			got, err := operation.ReadContext(readCtx, run, selection)
			objects.cancel = nil
			if !errors.Is(err, want) || !reflect.DeepEqual(got, View{}) {
				t.Fatal("read cancellation", got, err)
			}
			if _, err := operation.ReadContext(context.Background(), run, selection); !errors.Is(err, ErrInvalid) {
				t.Fatal("failed operation reusable", err)
			}
		})
	}
}
