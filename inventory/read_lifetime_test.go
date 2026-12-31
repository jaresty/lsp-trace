package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/sourceobject"
)

func TestReadLifetimeOwnership(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	original, run, index := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	q := Selection{Packet: &PacketRequest{Task: index.Index[0].Task}}
	for _, mode := range []string{"close", "copied", "error", "abandon-cancel", "concurrent-close"} {
		t.Run(mode, func(t *testing.T) {
			origin, cancel := context.WithCancel(ctx)
			defer cancel()
			_, op, err := ReopenReferenceReadContext(origin, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			if op.scope.Stats().Misses == 0 || op.scope.Stats().Retained == 0 {
				t.Fatal("P4 scope was not created before reopen")
			}
			switch mode {
			case "close":
				op.Close()
				op.Close()
				if _, err = op.ReadContext(ctx, run, q); !errors.Is(err, ErrInvalid) {
					t.Fatal("closed handle", err)
				}
			case "copied":
				// Deliberate misuse: copy only before use. Implementation must refuse it
				// before touching the copied mutex or shared resolver.
				copied := new(ReadOperation)
				reflect.ValueOf(copied).Elem().Set(reflect.ValueOf(op).Elem())
				if _, err = copied.ReadContext(ctx, run, q); !errors.Is(err, ErrInvalid) {
					t.Fatal("copied handle", err)
				}
				copied.Close()
				if _, err = op.ReadContext(ctx, run, q); err != nil {
					t.Fatal("copy poisoned original", err)
				}
			case "error":
				if got, e := op.ReadContext(ctx, run, Selection{Grouping: true, Structure: true}); !errors.Is(e, ErrInvalid) || !reflect.DeepEqual(got, View{}) {
					t.Fatal("failed delivery", e)
				}
			case "abandon-cancel":
				cancel()
				deadline := time.After(time.Second)
				for op.scope.Stats().Retained != 0 {
					select {
					case <-deadline:
						t.Fatal("abandoned scope retained bytes")
					default:
						runtime.Gosched()
					}
				}
				op.Close()
			case "concurrent-close":
				done := make(chan error, 1)
				go func() { _, e := op.ReadContext(ctx, run, q); done <- e }()
				op.Close()
				err = <-done
				if err != nil && !errors.Is(err, ErrInvalid) && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
			if op.scope.Stats().Retained != 0 {
				t.Fatal("P4 cleanup retained source")
			}
		})
	}
}

type lifetimeContextObjects struct {
	ReferenceObjects
	leaked bool
}

func (o *lifetimeContextObjects) GetContext(ctx context.Context, id sourceobject.Identity) (sourceobject.Object, error) {
	if inventoryReadScope(ctx) != nil {
		o.leaked = true
	}
	return o.ReferenceObjects.Get(id)
}
func TestReadLifetimeContextBoundary(t *testing.T) {
	ctx := context.Background()
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	carrier := inventoryReadContext{Context: ctx, scope: scope}
	child, cancel := context.WithCancel(carrier)
	defer cancel()
	if inventoryReadScope(child) != nil || inventoryReadScope(context.WithValue(carrier, struct{}{}, true)) != nil {
		t.Fatal("P2 inherited carrier reused")
	}
	b, deps, _ := captureLifecycleBatch(t)
	original, run, index := startGroupFixture(t, b, deps, nil)
	objects := &lifetimeContextObjects{ReferenceObjects: deps.Objects}
	deps.Objects = objects
	owner, op, err := ReopenReferenceReadContext(carrier, original.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	defer op.Close()
	if op.scope == scope {
		t.Fatal("P2 nested public reopen reused scope")
	}
	before := op.scope.Stats().Requests
	ordinary, err := owner.referenceReader(op.ctx)
	if err != nil || inventoryReadScope(ordinary.ctx) != nil || op.scope.Stats().Requests != before {
		t.Fatal("ordinary/submission reader inherited the read scope", err)
	}
	if _, err = op.ReadContext(ctx, run, Selection{Packet: &PacketRequest{Task: index.Index[0].Task}}); err != nil {
		t.Fatal(err)
	}
	if objects.leaked {
		t.Fatal("P2 scope escaped into dependency context")
	}
	if scope.Stats().Requests != 0 {
		t.Fatal("P2 inherited scope used")
	}
}

func TestReadLifetimePairedMetrics(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("temporary POSIX Git counting wrapper")
	}
	b, deps, _ := captureLifecycleBatch(t)
	original, run, index := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	wrapper := t.TempDir()
	countPath := filepath.Join(wrapper, "calls")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	script := "#!/bin/sh\nprintf 'git\\n' >> " + quote(countPath) + "\nexec " + quote(realGit) + " \"$@\"\n"
	if err = os.WriteFile(filepath.Join(wrapper, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", wrapper+string(os.PathListSeparator)+os.Getenv("PATH"))
	reset := func() {
		if e := os.WriteFile(countPath, nil, 0600); e != nil {
			t.Fatal(e)
		}
	}
	count := func() int {
		raw, e := os.ReadFile(countPath)
		if e != nil {
			t.Fatal(e)
		}
		return bytes.Count(raw, []byte("git\n"))
	}
	selection := Selection{Packet: &PacketRequest{Task: index.Index[0].Task, Page: PageRequest{Size: 1}}}
	for _, mode := range []string{"first-claim", "retry", "continuation", "explicit"} {
		t.Run(mode, func(t *testing.T) {
			snapshot, e := os.ReadFile(original.path)
			if e != nil {
				t.Fatal(e)
			}
			q := clone(selection)
			if mode == "continuation" {
				v, e := original.ReadContext(ctx, run, q)
				if e != nil || v.Page == nil || v.Page.Next == "" {
					t.Fatal("continuation fixture", e)
				}
				q.Packet.Page.After = v.Page.Next
			}
			if mode == "explicit" {
				q.Packet.Members = append([]string(nil), original.state.Partition.Tasks[0].Members...)
				q.Packet.Sections = []PacketSelection{}
			}
			reset()
			start := time.Now()
			baseline, e := ReopenReferenceContext(ctx, original.path, deps)
			if e != nil {
				t.Fatal(e)
			}
			if mode == "first-claim" || mode == "retry" {
				work, e := baseline.AcquireWork(ctx, run, "metrics", "request")
				if e != nil || work.Selection == nil {
					t.Fatal(e)
				}
				q = *work.Selection
			}
			// Direct private invocation is the pre-scope ordinary read algorithm, not
			// a replacement public API. It still performs every ordinary admission.
			want, e := baseline.readContext(ctx, run, q, nil)
			if e != nil {
				t.Fatal(e)
			}
			baselineTime, baselineGit := time.Since(start), count()
			if mode == "first-claim" {
				if e = os.WriteFile(original.path, snapshot, 0600); e != nil {
					t.Fatal(e)
				}
			}
			reset()
			start = time.Now()
			owner, op, e := ReopenReferenceReadContext(ctx, original.path, deps)
			if e != nil {
				t.Fatal(e)
			}
			defer op.Close()
			if mode == "first-claim" || mode == "retry" {
				work, e := owner.AcquireWork(ctx, run, "metrics", "request")
				if e != nil || work.Selection == nil {
					t.Fatal(e)
				}
				q = *work.Selection
			}
			got, e := op.ReadContext(ctx, run, q)
			if e != nil {
				t.Fatal(e)
			}
			scopedTime, scopedGit, stats := time.Since(start), count(), op.scope.Stats()
			a, _ := json.Marshal(want)
			z, _ := json.Marshal(got)
			if !bytes.Equal(a, z) {
				t.Fatal("P3 paired exact View/cursor output differs")
			}
			if scopedGit >= baselineGit || stats.Retained != 0 || stats.Misses == 0 {
				t.Fatalf("P1/P4 paired counts baseline=%d scoped=%d stats=%+v", baselineGit, scopedGit, stats)
			}
			t.Logf("METRIC mode=%s baseline_git=%d scoped_git=%d baseline_wall=%s scoped_wall=%s requests=%d misses=%d hits=%d retained=%d peak_logical=%d bindings=%d unique_payloads=%d payload_bytes=%d payload_capacity=%d unique_payload_bytes=%d key_bytes=%d inline_entry_bytes=%d output_bytes=%d exact=%t", mode, baselineGit, scopedGit, baselineTime, scopedTime, stats.Requests, stats.Misses, stats.Hits, stats.Retained, stats.PeakRetained, stats.Bindings, stats.UniquePayloads, stats.PayloadBytes, stats.PayloadCapacityBytes, stats.UniquePayloadBytes, stats.KeyBytes, stats.EntryBytes, len(a), reflect.DeepEqual(want, got))
		})
	}
}
