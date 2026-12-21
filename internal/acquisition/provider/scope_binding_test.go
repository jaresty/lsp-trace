package provider

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/censusacquisition"
)

func TestEvidenceInvocationBinding(t *testing.T) {
	for _, kind := range []string{"disjoint-root", "prefix-root", "broaden-root", "traversal", "limits", "coordinated-limits", "coordinated-files"} {
		t.Run(kind, func(t *testing.T) {
			client, scope := fixture(t, &peer{})
			if kind == "broaden-root" {
				scope.Roots = []string{"main.go"}
			}
			e, err := Acquire(context.Background(), client, scope)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "disjoint-root":
				e.Scope.Roots = []string{"not-enumerated"}
			case "prefix-root":
				e.Scope.Roots = []string{"main.g"}
			case "broaden-root":
				e.Scope.Roots = []string{"."}
			case "traversal":
				e.Scope.Traversal.MaxWork++
			case "limits":
				e.Scope.Limits.MaxPathWork++
			case "coordinated-limits":
				e.Scope.Limits.MaxPathWork++
				e.Execution.Request.Limits = e.Scope.Limits
				for i := range e.Execution.Operations {
					e.Execution.Operations[i].Scheduled.Limits = e.Scope.Limits
				}
			case "coordinated-files":
				e.Scope.Roots = []string{"main.go"}
				var files []censusacquisition.SourceFile
				for _, f := range e.Files {
					if f.Path == "main.go" {
						files = append(files, f)
					}
				}
				e.Files = files
				replay := &discoveryReplay{sources: map[string]Source{}}
				for _, s := range e.Sources {
					replay.sources[s.URI] = s
				}
				for _, o := range e.Observations {
					if o.Phase == "discovery" {
						replay.observations = append(replay.observations, o)
					}
				}
				e.Discovery, err = (censusacquisition.DiscoveryAdapter{Workspace: e.Scope.Workspace, Filters: e.Scope.Filters, Files: censusacquisition.StaticFiles(files), Supplier: replay, Client: replay}).Discover(context.Background(), e.Discovery.Session)
				if err != nil || replay.err != nil {
					t.Fatalf("coordinated replay setup: %v %v", err, replay.err)
				}
			}
			if e.Validate() == nil {
				t.Fatalf("accepted relabeled invocation: %s", kind)
			}
		})
	}
}

func TestAcquireCanonicalRootBoundary(t *testing.T) {
	client, scope := fixture(t, &peer{})
	for _, dir := range []string{"src", "src-other"} {
		path := filepath.Join(scope.Workspace, dir)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "main.go"), []byte("package p\nfunc A() { B() }\nfunc B() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Exercise existing Clean/Rel semantics and reject a sibling sharing a prefix.
	scope.Roots = []string{scope.Workspace + "/unused/../src"}
	e, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Files) != 1 || e.Files[0].Path != "src/main.go" || len(e.Sources) != 1 {
		t.Fatalf("root boundary leaked: %+v", e.Files)
	}
	if err = e.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestTraversalFailureCannotClaimCoverage(t *testing.T) {
	p := &peer{}
	client, scope := fixture(t, p)
	scope.Workspace = filepath.Join(scope.Workspace, "missing-workspace")
	e, err := Acquire(context.Background(), client, scope)
	if err == nil || e.Complete() || e.Validate() == nil {
		t.Fatalf("traversal failure claimed coverage: %v", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.opened) != 0 {
		t.Fatal("traversal failure supplied a partial denominator")
	}
}

func TestAcquireDetachesCallerSettings(t *testing.T) {
	client, scope := fixture(t, &peer{})
	requests := 1000
	scope.Limits.MaxRequests = &requests
	e, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	scope.Roots[0] = "other"
	scope.Filters.Excludes[0] = "other"
	requests++
	if *e.Scope.Limits.MaxRequests != 1000 || *e.Execution.Request.Limits.MaxRequests != 1000 {
		t.Fatal("caller settings alias actual run")
	}
	if err = e.Validate(); err != nil {
		t.Fatalf("caller mutation altered evidence: %v", err)
	}
}
