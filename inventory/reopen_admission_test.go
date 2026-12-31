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

// Count real dependency reads, not just referenceReaderFor's hook: the old
// reopen invoked that hook once but performed two full admissions.
func TestReopenAdmissionOnce(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{})
	objects := &operationObjects{ReferenceObjects: cd.Objects}
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: objects}
	ctx := context.Background()
	original, _, err := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	objects.reads = nil
	reader, err := original.referenceReader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := append([]sourceobject.Identity(nil), objects.reads...)
	if len(want) == 0 {
		t.Fatal("single admission read no dependencies")
	}
	for _, mode := range []string{"ordinary", "read", "submission"} {
		t.Run(mode, func(t *testing.T) {
			objects.reads = nil
			hooks := 0
			testHookReferenceReaderFor = func() { hooks++ }
			defer func() { testHookReferenceReaderFor = nil }()
			var got *referenceReader
			switch mode {
			case "ordinary":
				_, err = ReopenReferenceContext(ctx, original.path, deps)
			case "read":
				var op *ReadOperation
				_, op, err = ReopenReferenceReadContext(ctx, original.path, deps)
				if op != nil {
					defer op.Close()
					got = op.reader
				}
			case "submission":
				var op *SubmissionOperation
				_, op, err = ReopenReferenceSubmissionContext(ctx, original.path, deps)
				if op != nil {
					got = op.reader
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(objects.reads, want) {
				t.Fatalf("reopen dependency reads = %d, single admission = %d", len(objects.reads), len(want))
			}
			if hooks != 1 {
				t.Fatalf("reader hook calls = %d, want 1", hooks)
			}
			if got != nil && (!reflect.DeepEqual(got.global, reader.global) || !reflect.DeepEqual(got.resolved, reader.resolved)) {
				t.Fatal("reader resolution/global order changed")
			}
		})
	}
}

// Each invocation is an independent public operation, including after a prior
// successful reopen. No owner or read capability may lend it cached authority.
func TestReopenAdmissionFreshDependencies(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{})
	objects := &operationObjects{ReferenceObjects: cd.Objects}
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: objects}
	ctx := context.Background()
	original, _, err := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := original.referenceReader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	objects.target = reader.resolved[0]
	for _, mode := range []string{"ordinary", "read", "submission"} {
		t.Run(mode, func(t *testing.T) {
			reopen := func(ctx context.Context) error {
				var owner *Owner
				var err error
				switch mode {
				case "ordinary":
					owner, err = ReopenReferenceContext(ctx, original.path, deps)
				case "read":
					var op *ReadOperation
					owner, op, err = ReopenReferenceReadContext(ctx, original.path, deps)
					if op != nil {
						defer op.Close()
					}
					if err != nil && op != nil {
						t.Fatal("failed reopen returned read handle")
					}
				case "submission":
					var op *SubmissionOperation
					owner, op, err = ReopenReferenceSubmissionContext(ctx, original.path, deps)
					if err != nil && op != nil {
						t.Fatal("failed reopen returned submission handle")
					}
				}
				if err != nil && owner != nil {
					t.Fatal("failed reopen returned owner")
				}
				return err
			}
			if err := reopen(ctx); err != nil {
				t.Fatal(err)
			}
			for _, fault := range []string{"missing", "digest", "length", "identity"} {
				objects.fault = fault
				if err := reopen(ctx); err == nil {
					t.Fatalf("fresh reopen admitted object %s", fault)
				}
				objects.fault = ""
			}
			for _, fault := range []string{"missing", "digest", "length"} {
				func() {
					restore := captureSourceFault(t, original.state.Partition.Members[0], fault)
					defer restore()
					if err := reopen(ctx); err == nil {
						t.Fatalf("fresh reopen admitted Git %s", fault)
					}
				}()
			}
			for _, name := range []string{acquisitionPrefix + original.state.Batch.Reference.Acquisition.ID + ".json", partitionDetailPrefix + original.state.Partition.Detail.ID + ".json"} {
				path := filepath.Join(deps.Artifacts.Path(), name)
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				for _, missing := range []bool{false, true} {
					func() {
						defer func() {
							if err := os.WriteFile(path, raw, 0600); err != nil {
								t.Fatal(err)
							}
						}()
						if missing {
							err = os.Remove(path)
						} else {
							changed := bytes.Clone(raw)
							changed[0] ^= 1
							err = os.WriteFile(path, changed, 0600)
						}
						if err != nil {
							t.Fatal(err)
						}
						if err := reopen(ctx); err == nil {
							t.Fatal("fresh reopen admitted unavailable artifact")
						}
					}()
				}
			}
			active, cancel := context.WithCancel(ctx)
			objects.cancel = cancel
			if err := reopen(active); !errors.Is(err, context.Canceled) {
				t.Fatal("active reopen cancellation", err)
			}
			objects.cancel = nil
			cancel()
			objects.reads = nil
			if err := reopen(active); !errors.Is(err, context.Canceled) || len(objects.reads) != 0 {
				t.Fatal("pre-canceled reopen performed dependency I/O", err)
			}
			if err := reopen(ctx); err != nil {
				t.Fatal("fresh reopen after restoration", err)
			}
		})
	}
}

func TestReopenAdmissionSnapshotBranches(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	ctx := context.Background()
	original, _, err := StartRetained(ctx, filepath.Join(t.TempDir(), "original.json"), ref, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"ready", "failed", "canceled"} {
		for _, fault := range []string{"none", "batch", "scope", "partition", "reference", "detail-length", "assignment", "submission"} {
			t.Run(status+"/"+fault, func(t *testing.T) {
				s := clone(original.state)
				s.Status = status
				switch fault {
				case "batch":
					s.Batch.Reference.Format += "-tampered"
				case "scope":
					s.Scope.Roots[0] += "-tampered"
				case "partition":
					s.Partition.Tasks[0].SelectorKind = "tampered"
				case "reference":
					s.Batch.Reference.Acquisition.Bytes++
				case "detail-length":
					s.Partition.Detail.Bytes++
				case "assignment":
					s.Assignments = append(s.Assignments, Assignment{})
				case "submission":
					s.Submissions = append(s.Submissions, submission{})
				}
				path := filepath.Join(t.TempDir(), "inventory.json")
				writer := &Owner{path: path}
				if err := writer.save(ctx, s); err != nil {
					t.Fatal(err)
				}
				got, err := ReopenReferenceContext(ctx, path, deps)
				if fault == "none" {
					if err != nil || got == nil {
						t.Fatal(err)
					}
				} else if err == nil || got != nil {
					t.Fatal("tampered snapshot admitted")
				}
			})
		}
	}
	for _, status := range []string{"ready", "failed", "canceled", "unknown"} {
		for _, form := range []string{"empty", "empty-with-partition", "nonempty-no-partition", "invalid-nonempty-no-partition", "failure"} {
			t.Run(status+"/"+form, func(t *testing.T) {
				s := clone(original.state)
				s.Status = status
				valid := status == "failed" || status == "canceled"
				switch form {
				case "empty":
					s.Batch, s.Partition = Batch{}, nil
				case "empty-with-partition":
					s.Batch = Batch{}
					valid = false
				case "nonempty-no-partition":
					s.Partition = nil
				case "invalid-nonempty-no-partition":
					s.Partition = nil
					s.Batch.Reference.Format += "-tampered"
					valid = false
				case "failure":
					s.Failure = "retained failure"
				}
				path := filepath.Join(t.TempDir(), "inventory.json")
				writer := &Owner{path: path}
				if err := writer.save(ctx, s); err != nil {
					t.Fatal(err)
				}
				got, err := ReopenReferenceContext(ctx, path, deps)
				if valid {
					if err != nil || got == nil {
						t.Fatal(err)
					}
				} else if err == nil || got != nil {
					t.Fatal("invalid status/batch admitted")
				}
			})
		}
	}
	// Strict snapshot decoding remains independent of the admission consolidation.
	raw, err := os.ReadFile(original.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{append(append([]byte(nil), raw...), '\n'), []byte(`{"unknown":true,` + string(raw[1:]))} {
		path := filepath.Join(t.TempDir(), "noncanonical.json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := ReopenReferenceContext(ctx, path, deps); err == nil || got != nil {
			t.Fatal("noncanonical snapshot admitted")
		}
	}
}
