package sessionruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"lsp-trace/internal/lspwire"
	mp "lsp-trace/internal/managedprocess"
	"os"
	"testing"
	"time"
)

func TestIndexedEOFPeer(t *testing.T) {
	mode := os.Getenv("INDEXED_EOF_PEER")
	if mode == "" {
		return
	}
	r := lspwire.NewReader(os.Stdin, lspwire.DefaultLimits())
	w := lspwire.NewWriter(os.Stdout, lspwire.DefaultLimits())
	req, err := r.Read()
	if err != nil || req.Method != "shutdown" {
		os.Exit(21)
	}
	if mode == "delayed" {
		time.Sleep(2 * time.Second)
	}
	if mode == "partial" {
		if _, err := io.WriteString(os.Stdout, "Content-Length: 32\r\n\r\n{"); err != nil {
			os.Exit(26)
		}
	}
	if mode == "silent" || mode == "partial" {
		time.Sleep(time.Minute)
		os.Exit(25)
	}
	if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: req.ID, Result: []byte("null")}) != nil {
		os.Exit(22)
	}
	msg, err := r.Read()
	if err != nil || msg.Method != "exit" {
		os.Exit(23)
	}
	io.WriteString(os.Stderr, "exit;")
	var b [1]byte
	if n, e := os.Stdin.Read(b[:]); n != 0 || e != io.EOF {
		os.Exit(24)
	}
	io.WriteString(os.Stderr, "stdin-eof;known-suffix")
	if mode == "stubborn" || mode == "close-failed" {
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}

// Force the *local* close to fail after forwarding the complete exit frame.
// The fixture bypasses the managed close-once cache, not the exit write.
type preclosedExitWire struct{ wireChild }

func (c preclosedExitWire) Stdin() io.WriteCloser { return preclosedExitWriter{c.wireChild.Stdin()} }

type preclosedExitWriter struct{ io.WriteCloser }

func (w preclosedExitWriter) Write(p []byte) (int, error) {
	n, err := w.WriteCloser.Write(p)
	if err == nil && bytes.Contains(p[:n], []byte(`"method":"exit"`)) {
		err = w.WriteCloser.Close()
	}
	return n, err
}

func TestIndexedStdinEOF(t *testing.T) {
	for _, mode := range []string{"cooperative", "delayed", "stubborn", "exit-write-refused", "close-failed", "silent", "partial"} {
		t.Run(mode, func(t *testing.T) {
			w := refusal53Window()
			if mode == "exit-write-refused" {
				// Fund the shutdown request and response but not the exit frame.
				w.remaining.Messages = 2
			}
			deadline := time.Now().Add(5 * time.Second)
			if mode == "delayed" {
				deadline = time.Now().Add(8 * time.Second)
			}
			timeoutPeer := mode == "silent" || mode == "partial"
			if timeoutPeer {
				deadline = time.Now().Add(2 * time.Second)
			}
			ctx, cancel := context.WithDeadline(context.Background(), deadline)
			defer cancel()
			backend, e := mp.NewLocalDarwinSupervisor(mp.Options{StderrLimit: 1024})
			if e != nil {
				t.Fatal(e)
			}
			ctx, e = backend.PrivateProviderWindowContext(ctx, backend.PrivateProviderWindowProfile(), deadline)
			if e != nil {
				t.Fatal(e)
			}
			// A race-instrumented fixture must not add its default one-second
			// exit sleep to the cooperative peer's shutdown behavior.
			p, s := backend.Start(ctx, mp.Spec{Path: "__managedprocess_helper__", Args: []string{"-test.run=^TestIndexedEOFPeer$"}, Env: []string{"INDEXED_EOF_PEER=" + mode, "GORACE=atexit_sleep_ms=0"}})
			if s.Kind != mp.StartStarted {
				t.Fatal(s)
			}
			w.ctx = ctx
			w.indexedOrdinaryAckWait = true
			c := &privateDiscoveryChild{wireChild: p, window: w, preparedDirect: p}
			if mode == "close-failed" {
				c.wireChild = preclosedExitWire{p}
			}
			w.child = c
			m := &Manager{limits: Limits{MaxObservations: 4}, wire: lspwire.DefaultLimits()}
			before := time.Now()
			ack := m.gracefulShutdownWithResponsePrivateV2(c, lspwire.NewPendingObserved(2, nil), 1, nil)
			wait := ack.facts.EffectiveResponseReadBudget
			if ack.facts.ResponseBudgetSource != "INDEXED_RESIDUAL_HALF" || ack.facts.DeclaredResponseBudget != wait {
				t.Errorf("indexed budget reporting: source=%s declared=%v effective=%v", ack.facts.ResponseBudgetSource, ack.facts.DeclaredResponseBudget, wait)
			}
			if wait < time.Until(deadline)/2 || wait > deadline.Sub(before)/2 {
				t.Errorf("indexed budget outside half-residual bounds: %v", wait)
			}
			if mode == "exit-write-refused" {
				// A zero-byte write probes the owned fd without sending a frame.
				_, err := p.Stdin().Write(nil)
				if !ack.acknowledged || ack.exitNotified || ack.facts.ExitWrite != CleanupFailedPrivateV2 || err != nil {
					t.Errorf("failed exit write: ack=%t exit=%t write=%v stdin=%v", ack.acknowledged, ack.exitNotified, ack.facts.ExitWrite, err)
				}
			}
			out := c.Teardown(ctx)
			resources := c.Close()
			d := p.Wait()
			if timeoutPeer || mode == "close-failed" {
				var diag PrivateCleanupDiagnostic
				diag.ChildCondition = c.cleanupDiagnosticObserved(&diag)
				diag.FirstFailed = "child"
				ref := PrivateDiscoveryRefusal{Stage: PrivateDiscoveryCleanup, CleanupUncertain: true, CleanupDiagnostic: diag}
				if !ref.Valid() {
					t.Fatal("invalid cleanup refusal")
				}
				raw, err := json.Marshal(ref)
				var view struct {
					Cleanup map[string]json.RawMessage `json:"cleanup_diagnostic"`
				}
				if err != nil || json.Unmarshal(raw, &view) != nil {
					t.Fatal("invalid serialized refusal")
				}
				v, ok := view.Cleanup["shutdown_read_bytes_at_deadline"]
				want := map[string]string{"silent": "0", "partial": "23"}[mode]
				if ok != timeoutPeer || string(v) != want {
					t.Errorf("deadline bytes mode=%s got=%q present=%t want=%q", mode, string(v), ok, want)
				}
			}
			if timeoutPeer {
				wait := ack.facts.EffectiveResponseReadBudget
				if wait <= 250*time.Millisecond || wait > deadline.Sub(before)/2 || ack.acknowledged || ack.exitNotified || ack.facts.ShutdownRead != ShutdownTimeoutPrivateV2 || d.Reap.Kind != mp.ReapComplete || resources.Kind != mp.ResourcesClosed || !out.Census.NotChecked {
					t.Fatalf("silent shutdown: wait=%v read=%v reap=%v resources=%v", wait, ack.facts.ShutdownRead, d.Reap.Kind, resources.Kind)
				}
				return
			}
			var diagnostic PrivateCleanupDiagnostic
			condition := c.cleanupDiagnosticObserved(&diagnostic)
			if mode == "close-failed" {
				if diagnostic.ShutdownRead != ShutdownMatchedPrivateV2 || diagnostic.ExitWrite != CleanupSucceededPrivateV2 || diagnostic.EarlyStdinClose != CleanupFailedPrivateV2 || condition != "stderr_delivery_error" || resources.Kind != mp.ResourcesClosed {
					t.Fatalf("early close failure: %+v condition=%s", diagnostic, condition)
				}
				t.Logf("local early close=%s, later condition=%s", diagnostic.EarlyStdinClose, condition)
				return
			}
			data := string(d.Stderr.Bytes)
			joined := c.cleanupJoined()
			t.Logf("ack=%t exit=%t stderr=%q cause=%q trigger=%q forcedClose=%t joined=%t reap=%s resources=%s", ack.acknowledged, ack.exitNotified, data, d.StderrDelivery.PrivateStderrCause, out.PreparedDirectTrigger, out.PrivateStderrCloseInitiated, joined, d.Reap.Kind, resources.Kind)
			if mode == "exit-write-refused" {
				if joined || data != "" || !out.PrivateStderrCloseInitiated || d.Reap.Kind != mp.ReapComplete || resources.Kind != mp.ResourcesClosed {
					t.Error("failed exit write did not retain ordinary refusal and cleanup")
				}
				return
			}
			if !ack.acknowledged || !ack.exitNotified || !out.Census.NotChecked || d.Reap.Kind != mp.ReapComplete || resources.Kind != mp.ResourcesClosed || d.Stderr.Truncated {
				t.Fatal("indexed lifecycle incomplete")
			}
			const full = "exit;stdin-eof;known-suffix"
			if mode == "cooperative" || mode == "delayed" {
				if data != full || !joined || out.PrivateStderrCloseInitiated || out.PreparedDirectTrigger != "" || d.Kind != mp.DeathExited || d.ExitCode != 0 || d.StderrDelivery.Err != nil || d.StderrDelivery.PrivateStderrCause != "" {
					t.Error("peer did not finish EOF-driven clean shutdown")
				}
			} else if joined || !out.PrivateStderrCloseInitiated || out.PreparedDirectTrigger != "grace_timer" || data != full {
				t.Error("stubborn control did not remain refused")
			}
		})
	}
}
