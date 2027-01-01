package inventory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"lsp-trace/internal/sourceobject"
)

func submissionFixture(t *testing.T) (*Owner, RunID, ReferenceDependencies, Task, Answer, *operationObjects) {
	t.Helper()
	b, deps, _ := captureLifecycleBatch(t)
	objects := &operationObjects{ReferenceObjects: deps.Objects}
	deps.Objects = objects
	o, run, v := startGroupFixture(t, b, deps, nil)
	task := v.Index[0].Task
	token, err := fixtureAssignment(t, o, run, task.ID, "author")
	if err != nil {
		t.Fatal(err)
	}
	return o, run, deps, task, Answer{Actor: "author", Assignment: token, Description: bytes.Clone(controlledDescription)}, objects
}

func assertSubmissionConsumed(t *testing.T, op *SubmissionOperation, run RunID, task Task, answer Answer) {
	t.Helper()
	if _, err := op.Submit(context.Background(), run, task.ID, task.Revision, answer); !errors.Is(err, ErrInvalid) {
		t.Fatal("operation reused", err)
	}
	if op.owner != nil || op.ctx != nil || op.reader != nil || !reflect.DeepEqual(op.admitted, snapshot{}) {
		t.Fatal("retained admission")
	}
}

func TestSubmissionOperation(t *testing.T) {
	t.Run("differential-lifecycle", testSubmissionDifferential)
	t.Run("objects", testSubmissionObjects)
	t.Run("artifacts", testSubmissionArtifacts)
	t.Run("binding", testSubmissionBinding)
	t.Run("lifetime", testSubmissionLifetime)
	t.Run("save", testSubmissionSave)
	t.Run("selected-authority", testSubmissionSelectedAuthority)
	t.Run("postcommit", testSubmissionPostcommit)
	t.Run("copy", testSubmissionCopy)
	t.Run("duplicate-valid-extra", testSubmissionDuplicateExtra)
}

func testSubmissionCopy(t *testing.T) {
	ctx := context.Background()
	for _, op := range []*SubmissionOperation{nil, new(SubmissionOperation)} {
		if _, err := op.Submit(ctx, "run", "task", 1, Answer{}); !errors.Is(err, ErrInvalid) {
			t.Fatal("nil/zero receiver", err)
		}
	}
	for _, failedRefresh := range []bool{false, true} {
		t.Run(fmt.Sprint(failedRefresh), func(t *testing.T) {
			original, run, deps, task, answer, objects := submissionFixture(t)
			owner, op, err := ReopenReferenceSubmissionContext(ctx, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			// Actual value copy before either mutex is used. Reflection deliberately
			// exercises public misuse without suppressing normal copylocks vet.
			copied := new(SubmissionOperation)
			reflect.ValueOf(copied).Elem().Set(reflect.ValueOf(op).Elem())
			before := clone(owner.state)
			disk, err := os.ReadFile(owner.path)
			if err != nil {
				t.Fatal(err)
			}
			if failedRefresh {
				objects.target, objects.fault = op.reader.resolved[0], "missing"
				if _, err := op.Submit(ctx, run, task.ID, task.Revision, answer); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
					t.Fatal("original refresh", err)
				}
				if _, err := owner.Submit(ctx, run, task.ID, task.Revision, answer); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
					t.Fatal("ordinary freshness control", err)
				}
			}
			reads := len(objects.reads)
			if _, err := copied.Submit(ctx, run, task.ID, task.Revision, answer); !errors.Is(err, ErrInvalid) {
				t.Fatal("copied receiver accepted", err)
			}
			if len(objects.reads) != reads {
				t.Fatal("copy reached dependency refresh")
			}
			after, err := os.ReadFile(owner.path)
			if err != nil || !bytes.Equal(disk, after) || !reflect.DeepEqual(before, owner.state) {
				t.Fatal("copy/refusal changed state", err)
			}
			if failedRefresh {
				objects.fault = ""
				assertSubmissionConsumed(t, op, run, task, answer)
				// Repairing the dependency does not revive the failed original.
				if _, err := owner.Submit(ctx, run, task.ID, task.Revision, answer); err != nil {
					t.Fatal("ordinary recovery", err)
				}
			} else {
				// Refusing a copy must neither consume nor poison the original.
				if _, err := op.Submit(ctx, run, task.ID, task.Revision, answer); err != nil {
					t.Fatal("original rejected after copy", err)
				}
				assertSubmissionConsumed(t, op, run, task, answer)
			}
		})
	}
}

func testSubmissionDuplicateExtra(t *testing.T) {
	original, run, deps, task, answer, _ := submissionFixture(t)
	ctx := context.Background()
	owner, op, err := ReopenReferenceSubmissionContext(ctx, original.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := op.reader.groupSelector(task.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	community := map[string]bool{}
	for _, id := range selected.Members {
		community[id] = true
	}
	var extra string
	for _, member := range op.reader.ref.Members {
		if member.Source != nil && !community[member.ID] {
			extra = member.ID
			break
		}
	}
	if extra == "" {
		t.Fatal("fixture has no valid extra member")
	}
	if err := op.reader.validateGroupSources(task.Evidence, []string{extra}); err != nil {
		t.Fatal("singleton extra invalid", err)
	}
	if err := op.reader.validateGroupSources(task.Evidence, []string{extra, extra}); !errors.Is(err, ErrInvalid) {
		t.Fatal("duplicate valid extra not rejected", err)
	}
	answer.ReferenceMembers = []string{extra, extra}
	before := clone(owner.state)
	disk, err := os.ReadFile(owner.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := op.Submit(ctx, run, task.ID, task.Revision, answer); !errors.Is(err, ErrInvalid) {
		t.Fatal("duplicate submission accepted", err)
	}
	if _, err := owner.Submit(ctx, run, task.ID, task.Revision, answer); !errors.Is(err, ErrInvalid) {
		t.Fatal("ordinary duplicate accepted", err)
	}
	after, err := os.ReadFile(owner.path)
	if err != nil || !bytes.Equal(disk, after) || !reflect.DeepEqual(before, owner.state) {
		t.Fatal("duplicate refusal changed state", err)
	}
	assertSubmissionConsumed(t, op, run, task, answer)
	answer.ReferenceMembers = []string{extra}
	_, fresh, err := ReopenReferenceSubmissionContext(ctx, original.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.Submit(ctx, run, task.ID, task.Revision, answer); err != nil {
		t.Fatal("valid singleton submission refused", err)
	}
}

func testSubmissionDifferential(t *testing.T) {
	ctx := context.Background()
	b, deps, _ := captureLifecycleBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	submit := func(task Task, answer Answer) Receipt {
		t.Helper()
		token, err := fixtureAssignment(t, o, run, task.ID, answer.Actor)
		if err != nil {
			t.Fatal(err)
		}
		answer.Assignment = token
		count := 0
		testHookReferenceReaderFor = func() { count++ }
		defer func() { testHookReferenceReaderFor = nil }()
		fresh, err := ReopenReferenceContext(ctx, o.path, deps)
		if err != nil {
			t.Fatal(err)
		}
		fast, op, err := ReopenReferenceSubmissionContext(ctx, o.path, deps)
		if err != nil {
			t.Fatal(err)
		}
		want, err := fresh.Submit(ctx, run, task.ID, task.Revision, answer)
		if err != nil {
			t.Fatal(err)
		}
		disk, err := os.ReadFile(o.path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := op.Submit(ctx, run, task.ID, task.Revision, answer)
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(o.path)
		if err != nil || !bytes.Equal(disk, after) || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(fast.state, fresh.state) {
			t.Fatal("differential receipt/state", got, want, err)
		}
		if count != 3 {
			t.Fatalf("full admissions = %d, want 3 (two reopen, ordinary submit only)", count)
		}
		assertSubmissionConsumed(t, op, run, task, answer)
		// A retained Owner must still recognize exact duplicates without dependencies.
		dup, err := fast.Submit(ctx, run, task.ID, task.Revision, answer)
		if err != nil || !dup.Duplicate || count != 3 {
			t.Fatal("duplicate changed", dup, err, count)
		}
		o = fast
		return got
	}
	var correction Task
	for i, item := range v.Index {
		r := submit(item.Task, Answer{Actor: "author", Description: controlledDescription})
		if i == 0 {
			r = submit(r.Current.Task, Answer{Actor: "reviewer", Review: &Decision{Candidate: r.Current.CandidateID, Reason: "revise", Approve: false}})
			r = submit(r.Current.Task, Answer{Actor: "author", Description: controlledDescription})
		}
		r = submit(r.Current.Task, Answer{Actor: "reviewer", Review: &Decision{Candidate: r.Current.CandidateID, Reason: "approve", Approve: true}})
		if i == 0 {
			correction = r.Current.Task
		}
	}
	// Targeted correction of an already approved description.
	r := submit(correction, Answer{Actor: "corrector", Description: controlledDescription})
	submit(r.Current.Task, Answer{Actor: "reviewer", Review: &Decision{Candidate: r.Current.CandidateID, Reason: "corrected", Approve: true}})
	grouping, err := o.ReadContext(ctx, run, Selection{Grouping: true})
	if err != nil {
		t.Fatal(err)
	}
	submit(grouping.Grouping.Task, Answer{Actor: "grouper", Grouping: assignmentGroupProposal(t, o, run)})
	grouping, err = o.ReadContext(ctx, run, Selection{Grouping: true})
	if err != nil {
		t.Fatal(err)
	}
	submit(grouping.Grouping.Task, Answer{Actor: "group-reviewer", Review: &Decision{Candidate: grouping.Grouping.Candidate.ID, Reason: "group approve", Approve: true}})
}

func testSubmissionObjects(t *testing.T) {
	original, run, deps, task, answer, objects := submissionFixture(t)
	ctx := context.Background()
	_, seed, err := ReopenReferenceSubmissionContext(ctx, original.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	ids := append([]sourceobject.Identity(nil), seed.reader.resolved...)
	sources := map[sourceobject.Identity]ReferenceMember{}
	// Include every partition source as declared context as well as mandatory
	// community sources, so each target is a selected dependency of this answer.
	for _, m := range original.state.Partition.Members {
		if m.Source != nil {
			if _, ok := sources[*m.Source]; !ok {
				ids = append(ids, *m.Source)
				sources[*m.Source] = m
			}
			answer.ReferenceMembers = append(answer.ReferenceMembers, m.ID)
		}
	}
	for i, id := range ids {
		source, gitSource := sources[id]
		faults := []string{"missing", "digest", "length"}
		// Git "identity" only changes bytes at the pinned object; non-Git
		// dependencies also need the distinct returned-identity fault.
		if !gitSource {
			faults = append(faults, "identity")
		}
		for _, fault := range faults {
			t.Run(fmt.Sprintf("%d/%s", i, fault), func(t *testing.T) {
				objects.fault = ""
				owner, op, err := ReopenReferenceSubmissionContext(ctx, original.path, deps)
				if err != nil {
					t.Fatal(err)
				}
				before := clone(owner.state)
				disk, _ := os.ReadFile(owner.path)
				objects.target, objects.fault = id, fault
				if gitSource {
					objects.fault = ""
					restore := captureSourceFault(t, source, fault)
					defer restore()
				}
				_, fastErr := op.Submit(ctx, run, task.ID, task.Revision, answer)
				_, freshErr := owner.Submit(ctx, run, task.ID, task.Revision, answer)
				if fastErr == nil || freshErr == nil {
					t.Fatalf("freshness differs fast=%v fresh=%v", fastErr, freshErr)
				}
				code := sourceobject.CodeCorrupt
				if fault == "missing" {
					code = sourceobject.CodeMissing
				}
				if !gitSource && (!sourceobject.IsCode(fastErr, code) || !sourceobject.IsCode(freshErr, code)) {
					t.Fatal("classification", fastErr)
				}
				after, _ := os.ReadFile(owner.path)
				if !reflect.DeepEqual(before, owner.state) || !bytes.Equal(disk, after) {
					t.Fatal("refusal changed state")
				}
				assertSubmissionConsumed(t, op, run, task, answer)
				objects.fault = ""
			})
		}
	}
	_, op, err := ReopenReferenceSubmissionContext(ctx, original.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	expected := append([]sourceobject.Identity(nil), op.reader.resolved...)
	reader := op.reader
	reader.used = ^uint64(0) // Refresh must reset byte accounting, not inherit it.
	objects.reads = nil
	if _, err := op.Submit(ctx, run, task.ID, task.Revision, answer); err != nil {
		t.Fatal(err)
	}
	if len(objects.reads) < len(expected) || !reflect.DeepEqual(objects.reads[:len(expected)], expected) {
		t.Fatal("resolution order")
	}
}

func testSubmissionArtifacts(t *testing.T) {
	original, run, deps, task, answer, _ := submissionFixture(t)
	for _, kind := range []string{"acquisition", "partition"} {
		for _, fault := range []string{"missing", "corrupt"} {
			t.Run(kind+"/"+fault, func(t *testing.T) {
				owner, op, err := ReopenReferenceSubmissionContext(context.Background(), original.path, deps)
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
				state := clone(owner.state)
				disk, _ := os.ReadFile(owner.path)
				_, a := op.Submit(context.Background(), run, task.ID, task.Revision, answer)
				_, b := owner.Submit(context.Background(), run, task.ID, task.Revision, answer)
				if a == nil || b == nil || a.Error() != b.Error() {
					t.Fatal("artifact refusal", a, b)
				}
				after, _ := os.ReadFile(owner.path)
				if !bytes.Equal(disk, after) || !reflect.DeepEqual(state, owner.state) {
					t.Fatal("refusal mutation")
				}
			})
		}
	}
}

func testSubmissionBinding(t *testing.T) {
	for _, field := range []string{"scope", "batch", "partition", "range", "claim", "worker", "answer"} {
		t.Run(field, func(t *testing.T) {
			original, run, deps, task, answer, _ := submissionFixture(t)
			owner, op, err := ReopenReferenceSubmissionContext(context.Background(), original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			testHookReferenceReaderFor = func() { count++ }
			defer func() { testHookReferenceReaderFor = nil }()
			switch field {
			case "scope":
				owner.state.Scope.Roots[0] = "changed"
			case "batch":
				owner.state.Batch.Reference.Failure = "changed"
			case "partition":
				owner.state.Partition.Roots[0].Endpoint = "changed"
			case "range":
				owner.state.Partition.Members[0].Range.End.Line += 100000
			case "claim":
				// A valid newly appended claim is NOT the read-handle exception.
				owner.state.Assignments = nil
				op.admitted = clone(owner.state)
				work, e := owner.AcquireTask(context.Background(), run, "new-author", "new-claim", task)
				if e != nil {
					t.Fatal(e)
				}
				answer.Actor = "new-author"
				answer.Assignment = work.Assignment.ID
			case "worker":
				answer.Actor = "wrong"
			case "answer":
				answer.Description = []byte("invalid description")
			}
			before := clone(owner.state)
			disk, _ := os.ReadFile(owner.path)
			got, a := op.Submit(context.Background(), run, task.ID, task.Revision, answer)
			after, _ := os.ReadFile(owner.path)
			if field == "claim" {
				if a != nil || count != 1 {
					t.Fatal("appended claim did not freshly admit", a, count)
				}
				return
			}
			want, b := owner.Submit(context.Background(), run, task.ID, task.Revision, answer)
			if a == nil || b == nil || a.Error() != b.Error() || !reflect.DeepEqual(got, want) {
				t.Fatal("binding differs", a, b)
			}
			if !bytes.Equal(disk, after) || !reflect.DeepEqual(before, owner.state) {
				t.Fatal("refusal mutated state")
			}
			if (field == "scope" || field == "batch" || field == "partition" || field == "range") && count != 2 {
				t.Fatal("shallow state fence", count)
			}
			if field == "worker" || field == "answer" {
				assertSubmissionConsumed(t, op, run, task, answer)
			}
		})
	}
}

func testSubmissionLifetime(t *testing.T) {
	for _, stage := range []string{"nil", "origin", "operation", "refresh", "concurrent", "duplicate"} {
		t.Run(stage, func(t *testing.T) {
			original, run, deps, task, answer, objects := submissionFixture(t)
			origin, cancel := context.WithCancel(context.Background())
			defer cancel()
			owner, op, err := ReopenReferenceSubmissionContext(origin, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			switch stage {
			case "nil":
				ctx = nil
			case "origin":
				cancel()
			case "operation":
				var stop context.CancelFunc
				ctx, stop = context.WithCancel(ctx)
				stop()
			case "refresh":
				objects.target = op.reader.resolved[0]
				objects.cancel = cancel
			case "concurrent":
				results := make(chan error, 2)
				for i := 0; i < 2; i++ {
					go func() { _, e := op.Submit(ctx, run, task.ID, task.Revision, answer); results <- e }()
				}
				a, b := <-results, <-results
				if !(a == nil && errors.Is(b, ErrInvalid) || b == nil && errors.Is(a, ErrInvalid)) {
					t.Fatal(a, b)
				}
				assertSubmissionConsumed(t, op, run, task, answer)
				return
			case "duplicate":
				if _, err := owner.Submit(ctx, run, task.ID, task.Revision, answer); err != nil {
					t.Fatal(err)
				}
				if err := owner.Cancel(run); err != nil {
					t.Fatal(err)
				}
				objects.target = op.reader.resolved[0]
				objects.fault = "missing"
				disk, _ := os.ReadFile(owner.path)
				r, e := op.Submit(ctx, run, task.ID, task.Revision, answer)
				after, _ := os.ReadFile(owner.path)
				if e != nil || !r.Duplicate || !bytes.Equal(disk, after) {
					t.Fatal("duplicate early return", r, e)
				}
				answer.Description = []byte("conflict")
				if _, err := owner.Submit(ctx, run, task.ID, task.Revision, answer); !errors.Is(err, ErrStale) {
					t.Fatal(err)
				}
				assertSubmissionConsumed(t, op, run, task, answer)
				return
			}
			_, err = op.Submit(ctx, run, task.ID, task.Revision, answer)
			expected := error(context.Canceled)
			if stage == "nil" {
				expected = ErrInvalid
			}
			if !errors.Is(err, expected) {
				t.Fatal("cancellation", err)
			}
			assertSubmissionConsumed(t, op, run, task, answer)
			objects.cancel = nil
			if _, err := owner.Submit(context.Background(), run, task.ID, task.Revision, answer); err != nil {
				t.Fatal("poisoned owner", err)
			}
		})
	}
}

func testSubmissionSave(t *testing.T) {
	for _, stage := range []string{"close", "cancel-origin", "cancel-operation", "rename"} {
		t.Run(stage, func(t *testing.T) {
			original, run, deps, task, answer, _ := submissionFixture(t)
			origin, cancelOrigin := context.WithCancel(context.Background())
			defer cancelOrigin()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			owner, op, err := ReopenReferenceSubmissionContext(origin, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			before := clone(owner.state)
			disk, _ := os.ReadFile(owner.path)
			injected := errors.New("controlled close failure")
			testHookSnapshotClosed = func() error {
				switch stage {
				case "close":
					return injected
				case "cancel-origin":
					cancelOrigin()
				case "cancel-operation":
					cancel()
				case "rename":
					return os.Mkdir(owner.path, 0700)
				}
				return nil
			}
			if stage == "rename" {
				owner.path += ".occupied"
			}
			defer func() { testHookSnapshotClosed = nil }()
			_, err = op.Submit(ctx, run, task.ID, task.Revision, answer)
			testHookSnapshotClosed = nil
			// The rename case needs an existing directory at the target itself.
			if stage == "rename" {
				if err == nil {
					t.Fatal("rename failure not injected")
				}
				if e := os.Remove(owner.path); e != nil {
					t.Fatal(e)
				}
				owner.path = original.path
			}
			if err == nil || !reflect.DeepEqual(before, owner.state) {
				t.Fatal("save refusal", err)
			}
			after, _ := os.ReadFile(owner.path)
			if !bytes.Equal(disk, after) {
				t.Fatal("save changed disk")
			}
			leftovers, e := filepath.Glob(filepath.Join(filepath.Dir(owner.path), ".inventory-*"))
			if e != nil || len(leftovers) != 0 {
				t.Fatal("staging leaked", leftovers, e)
			}
			assertSubmissionConsumed(t, op, run, task, answer)
			if _, err := owner.Submit(context.Background(), run, task.ID, task.Revision, answer); err != nil {
				t.Fatal("save failure poisoned owner", err)
			}
		})
	}
}
