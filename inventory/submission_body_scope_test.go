package inventory

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/sourceobject"
)

// Hide the cancel context's private key so WithCancel uses AfterFunc. Count
// registrations and their disposal without adding a production scope hook.
type bodyScopeContext struct {
	context.Context
	mu                   sync.Mutex
	registered, detached int
	pending              sync.WaitGroup
}

func (c *bodyScopeContext) Value(any) any { return nil }
func (c *bodyScopeContext) AfterFunc(f func()) func() bool {
	c.mu.Lock()
	c.registered++
	c.mu.Unlock()
	c.pending.Add(1)
	var once sync.Once
	release := func() { once.Do(func() { c.mu.Lock(); c.detached++; c.mu.Unlock(); c.pending.Done() }) }
	stop := context.AfterFunc(c.Context, func() { defer release(); f() })
	return func() bool {
		stopped := stop()
		if stopped {
			release()
		}
		return stopped
	}
}
func (c *bodyScopeContext) counts() (int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.registered, c.detached
}

type bodyScopeObjects struct {
	ReferenceObjects
	first   sourceobject.Identity
	calls   int
	before  func(int)
	corrupt bool
}

func (o *bodyScopeObjects) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if o.first == (sourceobject.Identity{}) {
		o.first = id
	}
	if id == o.first {
		o.calls++
		if o.before != nil {
			o.before(o.calls)
		}
	}
	got, err := o.ReferenceObjects.Get(id)
	if o.corrupt && err == nil {
		got.Bytes = append([]byte(nil), got.Bytes...)
		got.Bytes = append(got.Bytes, ' ')
	}
	return got, err
}

func TestSubmissionBodyScope(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	owner, _, err := StartRetained(context.Background(), filepath.Join(t.TempDir(), "inventory.json"), ref, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	items, err := replay(owner.state)
	if err != nil {
		t.Fatal(err)
	}
	// Choose distinct occurrences sharing the full source binding so either map
	// order verifies the faulted binding before the second global replay.
	var item Item
	lookup := &referenceReader{ref: effectiveReference(owner.state)}
	for _, candidate := range items {
		for _, task := range owner.state.Partition.Tasks {
			if task.Ref == candidate.Evidence.Ref && len(task.Members) == 2 {
				a, ea := lookup.member(task.Members[0])
				b, eb := lookup.member(task.Members[1])
				if ea != nil || eb != nil || a.ID == b.ID ||
					a.Occurrence == "" || b.Occurrence == "" || a.Occurrence == b.Occurrence ||
					a.Provenance == nil || b.Provenance == nil ||
					a.Provenance.Repository == nil || b.Provenance.Repository == nil ||
					a.Provenance.Source == nil || b.Provenance.Source == nil {
					continue
				}
				if *a.Provenance.Repository == *b.Provenance.Repository && *a.Provenance.Source == *b.Provenance.Source {
					item = candidate
					break
				}
			}
		}
		if item.Task.ID != "" {
			break
		}
	}
	if item.Task.ID == "" {
		t.Fatal("fixture lacks two distinct occurrences sharing the full source binding")
	}
	for _, mode := range []string{"reuse", "before-first", "bad-observation", "global-corruption", "cancel", "invalid-extra"} {
		t.Run(mode, func(t *testing.T) {
			r, err := owner.referenceReader(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := &bodyScopeContext{Context: base}
			callerScope := capturegit.NewReadScope(context.Background())
			defer callerScope.Close()
			r.ctx = inventoryReadContext{Context: ctx, scope: callerScope}
			r.ref = clone(r.ref)
			objects := &bodyScopeObjects{ReferenceObjects: deps.Objects}
			r.deps.Objects = objects
			var restore func()
			defer func() {
				if restore != nil {
					restore()
				}
			}()
			selector, err := r.groupSelector(item.Evidence.Ref)
			if err != nil {
				t.Fatal(err)
			}
			source, err := r.member(selector.Members[0])
			if err != nil {
				t.Fatal(err)
			}
			if mode == "before-first" {
				restore = captureSourceFault(t, source, "missing")
			}
			objects.before = func(call int) {
				if call != 2 {
					return
				}
				switch mode {
				case "reuse":
					restore = captureSourceFault(t, source, "missing")
				case "global-corruption":
					objects.corrupt = true
				case "cancel":
					cancel()
				}
			}
			if mode == "bad-observation" {
				original := r.ref
				objects.before = func(call int) {
					if call == 2 {
						for i := range original.Members {
							if p := original.Members[i].Provenance; p != nil && p.Range != nil {
								p.Range.End.Line += 10000
							}
						}
					}
				}
			}
			answer := Answer{}
			if mode == "invalid-extra" {
				answer.ReferenceMembers = []string{"unknown"}
			}
			err = r.validateSubmission([]Item{item}, GroupingView{}, item.Task.ID, answer)
			if mode == "reuse" {
				if err != nil || objects.calls != 2 {
					t.Fatalf("same-validation reuse: bodies=%d err=%v", objects.calls, err)
				}
				// A second independent invocation on this very reader cannot retain the
				// previous invocation's verified bytes, even though admission is unchanged.
				objects.before = nil
				if err := r.validateSubmission([]Item{item}, GroupingView{}, item.Task.ID, Answer{}); err == nil {
					t.Fatal("independent validation reused stale bytes")
				}
			} else if err == nil {
				t.Fatal("invalid validation accepted")
			}
			if r.bodyScope != nil || callerScope.Err() != nil || callerScope.Stats().Requests != 0 {
				t.Fatal("body scope escaped local copy or borrowed caller scope")
			}
			if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost", err)
			}
			disposed := make(chan struct{})
			go func() { ctx.pending.Wait(); close(disposed) }()
			select {
			case <-disposed:
			case <-time.After(5 * time.Second):
				t.Fatal("body scope registrations remain live")
			}
			registered, detached := ctx.counts()
			if registered < 2 || registered != detached {
				t.Fatalf("body scope disposal: registered=%d detached=%d", registered, detached)
			}
		})
	}
	for _, role := range []string{"describe", "review", "group"} {
		for _, dependency := range []string{"non-root", "extra"} {
			t.Run(role+"/"+dependency, func(t *testing.T) {
				r, err := owner.referenceReader(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				r.ref = clone(r.ref)
				selector, err := r.groupSelector(item.Evidence.Ref)
				if err != nil {
					t.Fatal(err)
				}
				members, roots := map[string]bool{}, map[string]bool{}
				for _, id := range selector.Members {
					members[id] = true
				}
				for _, id := range selector.Roots {
					roots[id] = true
				}
				var target *ReferenceMember
				for i := range r.ref.Members {
					m := &r.ref.Members[i]
					if m.Source != nil && !roots[m.ID] && (dependency == "extra" && !members[m.ID] || dependency == "non-root" && members[m.ID]) {
						target = m
						break
					}
				}
				if target == nil {
					t.Fatal("fixture lacks dependency", dependency)
				}
				var extras []string
				if dependency == "extra" {
					extras = []string{target.ID}
				}
				current := clone(item)
				group := GroupingView{}
				answer := Answer{ReferenceMembers: extras}
				id := current.Task.ID
				switch role {
				case "review":
					current.Task.Kind = "review"
					current.Candidate = &Candidate{ReferenceMembers: extras}
					answer.ReferenceMembers = nil
				case "group":
					current.Reviewed = &Candidate{ReferenceMembers: extras}
					group.Task.ID = "controlled-group"
					id = group.Task.ID
					answer.ReferenceMembers = nil
				}
				if err := r.validateSubmission([]Item{current}, group, id, answer); err != nil {
					t.Fatal("healthy closure", err)
				}
				target.Range.End.Line += 10000
				if err := r.validateSubmission([]Item{current}, group, id, answer); err == nil {
					t.Fatal("omitted dependency", role, dependency)
				}
			})
		}
	}
}
