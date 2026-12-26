package sessionclient_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/sessionclient"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/session"
	"lsp-trace/sessionruntime"
)

type cancellationChild struct {
	input  *io.PipeReader
	stdin  *io.PipeWriter
	stdout *io.PipeReader
	output *io.PipeWriter
	once   sync.Once
	closed chan struct{}
}

func newCancellationChild() *cancellationChild {
	input, stdin := io.Pipe()
	stdout, output := io.Pipe()
	return &cancellationChild{input: input, stdin: stdin, stdout: stdout, output: output, closed: make(chan struct{})}
}
func (c *cancellationChild) Stdin() io.WriteCloser { return c.stdin }
func (c *cancellationChild) Stdout() io.ReadCloser { return c.stdout }
func (c *cancellationChild) Close() managedprocess.ResourceObservation {
	c.once.Do(func() { c.stdin.Close(); c.input.Close(); c.stdout.Close(); c.output.Close(); close(c.closed) })
	return managedprocess.ResourceObservation{Kind: managedprocess.ResourcesClosed}
}
func (c *cancellationChild) Teardown(context.Context) managedprocess.TeardownObservation {
	c.Close()
	return managedprocess.TeardownObservation{Death: managedprocess.DeathObservation{Kind: managedprocess.DeathExited, Reap: managedprocess.ReapObservation{Kind: managedprocess.ReapComplete}}}
}

// The invalid-policy counterexample never supplies a protocol request. Closing
// the owner's pipe ends must release the peer before its join can complete.
func TestManagedSupplyRejectedPolicyCleanup(t *testing.T) {
	child := newCancellationChild()
	ctx, cancel := context.WithCancel(context.Background())
	peer := make(chan error, 1)
	started := make(chan struct{})
	cleanup := func() {
		cancel()
		child.Close()
	}
	t.Cleanup(cleanup)
	go func() {
		defer close(peer)
		close(started)
		_, err := lspwire.NewReader(child.input, lspwire.DefaultLimits()).Read()
		peer <- err
	}()
	t.Cleanup(func() {
		cleanup()
		select {
		case err := <-peer:
			<-peer // Join the goroutine's final close, not only its buffered result.
			if err == nil {
				t.Error("rejected request produced a peer message")
			}
		case <-time.After(time.Second):
			t.Error("rejected-policy peer remained blocked after owner cleanup")
		}
	})
	<-started
	r := req()
	r.CompletionPolicy = ""
	f := &fakeRuntime{}
	got, err := acquisition.Acquire(ctx, sessionclient.New(f), r)
	if err == nil || err.Error() != "unsupported completion policy" {
		t.Fatalf("expected early policy rejection: %v", err)
	}
	if len(f.calls) != 0 || len(f.documents) != 0 || len(got.Supplies) != 0 || len(got.Requests) != 0 {
		t.Fatal("invalid policy reached acquisition")
	}
	select {
	case <-peer:
		t.Fatal("peer terminated before owner closed its blocked reader")
	default:
	}
}

type cancellationStarter struct{ child *cancellationChild }

func (s cancellationStarter) Start(context.Context, managedprocess.Spec) (sessionruntime.Child, managedprocess.StartObservation) {
	return s.child, managedprocess.StartObservation{Kind: managedprocess.StartStarted}
}

// A partial didOpen write establishes the cancellation point without a timer.
// Watchdogs fail the test; only explicit caller cancellation is a success oracle.
func TestManagedSupplyCancellation(t *testing.T) {
	for _, prior := range []bool{false, true} {
		t.Run(map[bool]string{false: "stalled-open", true: "retained-earlier-evidence"}[prior], func(t *testing.T) {
			dir := t.TempDir()
			uri := func(name string) string {
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte("package p\nfunc a() {}\n"), 0600); err != nil {
					t.Fatal(err)
				}
				return (&url.URL{Scheme: "file", Path: p}).String()
			}
			rootURI, nextURI := uri("a.go"), uri("b.go")
			child := newCancellationChild()
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(func() { cancel(); child.Close() })
			m, err := sessionruntime.New(sessionruntime.Config{Limits: sessionruntime.Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 4, MaxObservations: 64, MaxOperations: 2}, Starter: cancellationStarter{child}})
			if err != nil {
				t.Fatal(err)
			}
			v, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "test", Workspace: dir, Profile: "go", EnvironmentReference: "local"})
			if err != nil {
				t.Fatal(err)
			}
			s := m.Start(context.Background(), sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(v)})
			if x := m.ObserveInitialization(s.SessionID, s.Generation, true); x.State != session.Ready {
				t.Fatal(x)
			}
			serverDone := make(chan error, 1)
			blocked := make(chan struct{})
			t.Cleanup(func() {
				cancel()
				child.Close()
				select {
				case err := <-serverDone:
					<-serverDone // Join the goroutine's final close.
					if err != nil {
						t.Error(err)
					}
				case <-time.After(time.Second):
					t.Error("fixture peer did not terminate after owner cleanup")
				}
			})
			go func() {
				defer close(serverDone)
				serverDone <- func() error {
					if prior {
						reader := lspwire.NewReader(child.input, lspwire.DefaultLimits())
						writer := lspwire.NewWriter(child.output, lspwire.DefaultLimits())
						// Confirm root didOpen and its prepare response, then stop reading before b's didOpen.
						opened, err := reader.Read()
						if err != nil {
							return err
						}
						if opened.Method != "textDocument/didOpen" {
							return fmt.Errorf("expected didOpen, got %s", opened.Method)
						}
						msg, err := reader.Read()
						if err != nil {
							return err
						}
						if msg.Method != "textDocument/prepareCallHierarchy" {
							return fmt.Errorf("expected prepareCallHierarchy, got %s", msg.Method)
						}
						item := lsp.CallHierarchyItem{Name: "a", Kind: 12, URI: rootURI, Range: lsp.Range{End: lsp.Position{Character: 10}}, SelectionRange: lsp.Range{End: lsp.Position{Character: 1}}}
						raw, _ := json.Marshal([]lsp.CallHierarchyItem{item})
						if err := writer.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: raw}); err != nil {
							return err
						}
					}
					// Consume exactly one byte: the didOpen frame cannot complete.
					var first [1]byte
					if _, err := io.ReadFull(child.input, first[:]); err != nil {
						return err
					}
					close(blocked)
					<-child.closed
					return nil
				}()
			}()
			r := req()
			r.Context.SessionID = s.SessionID
			r.Context.Generation = s.Generation
			r.Root.Locator.URI = rootURI
			r.Limits.Timeout = 0
			r.Limits.RequestTimeout = 0
			if prior {
				target := r.Root
				target.ID = "next"
				target.Locator.URI = nextURI
				r.RequiredTargets = []acquisition.Target{target}
			}
			type outcome struct {
				result acquisition.Result
				err    error
			}
			done := make(chan outcome, 1)
			acquired := make(chan struct{})
			t.Cleanup(func() {
				cancel()
				child.Close()
				select {
				case <-acquired:
				case <-time.After(time.Second):
					t.Error("fixture Acquire worker did not join after owner cleanup")
				}
			})
			go func() {
				defer close(acquired)
				result, err := acquisition.Acquire(ctx, sessionclient.New(m), r)
				done <- outcome{result, err}
			}()
			var got outcome
			select {
			case <-blocked:
				cancel()
			case got = <-done:
				t.Fatalf("Acquire ended before blocked-write handshake: %v", got.err)
			case <-time.After(time.Second):
				cancel()
				child.Close()
				t.Fatal("blocked-write handshake watchdog")
			}
			select {
			case got = <-done:
			case <-time.After(500 * time.Millisecond):
				t.Error("ASSERT_SUPPLY_CANCEL: Acquire did not return after explicit cancellation")
				child.Close()
				select {
				case got = <-done:
				case <-time.After(time.Second):
					t.Fatal("fixture cleanup did not release Acquire")
				}
			}
			if ctx.Err() != context.Canceled {
				t.Fatalf("expected caller cancellation: %v", ctx.Err())
			}
			if got.err != nil {
				t.Fatal(got.err)
			}
			failedTarget := 0
			if prior {
				failedTarget = 1
			}
			failed := got.result.Targets[failedTarget].Resolution
			if failed.Status != acquisition.ResolutionFailed || failed.Reason != string(session.RequestCancelled) {
				t.Fatalf("canceled in-flight source must be unavailable: %+v", failed)
			}
			if err := acquisition.ValidateResult(got.result); err != nil {
				t.Fatalf("retained result invalid: %v", err)
			}
			if c := m.Census(); c.Workers != 0 || c.Requests != 0 {
				t.Fatalf("ASSERT_SUPPLY_RELEASE: %+v", c)
			}
			select {
			case <-child.closed:
			default:
				t.Error("ASSERT_SUPPLY_RETIRE: stalled generation transport remains open")
			}
			if prior {
				if len(got.result.Supplies) != 1 || got.result.Targets[0].Resolution.Status != acquisition.Resolved {
					t.Fatalf("ASSERT_SUPPLY_PRIOR: supplies=%d root=%+v", len(got.result.Supplies), got.result.Targets[0].Resolution)
				}
				var supply sessionruntime.DocumentSupply
				if err := json.Unmarshal(got.result.Supplies[0].Observation, &supply); err != nil {
					t.Fatal(err)
				}
				if supply.Classification != "LSP_SUPPLIED" || supply.URI != rootURI || supply.SessionID != s.SessionID || supply.Generation != s.Generation || supply.DocumentVersion != 1 || supply.Method != "textDocument/didOpen" || string(supply.Content) != "package p\nfunc a() {}\n" || !json.Valid(supply.Params) {
					t.Fatalf("earlier supply lost exact captured identity/content: %+v", supply)
				}
			} else if len(got.result.Supplies) != 0 {
				t.Fatal("ASSERT_SUPPLY_NO_FABRICATION: failed write supplied evidence")
			}
		})
	}
}
