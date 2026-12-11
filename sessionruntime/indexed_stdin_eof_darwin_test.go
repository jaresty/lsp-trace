package sessionruntime

import (
	"context"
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
	if mode == "stubborn" {
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}

func TestIndexedStdinEOF(t *testing.T) {
	for _, mode := range []string{"cooperative", "stubborn", "exit-write-refused"} {
		t.Run(mode, func(t *testing.T) {
			w := refusal53Window()
			if mode == "exit-write-refused" {
				// Fund the shutdown request and response but not the exit frame.
				w.remaining.Messages = 2
			}
			deadline := time.Now().Add(5 * time.Second)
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
			p, s := backend.Start(ctx, mp.Spec{Path: "__managedprocess_helper__", Args: []string{"-test.run=^TestIndexedEOFPeer$"}, Env: []string{"INDEXED_EOF_PEER=" + mode}})
			if s.Kind != mp.StartStarted {
				t.Fatal(s)
			}
			w.ctx = ctx
			w.indexedOrdinaryAckWait = true
			c := &privateDiscoveryChild{wireChild: p, window: w, preparedDirect: p}
			w.child = c
			m := &Manager{limits: Limits{MaxObservations: 4}, wire: lspwire.DefaultLimits()}
			ack := m.gracefulShutdownWithResponsePrivateV2(c, lspwire.NewPendingObserved(2, nil), 1, nil)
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
			if mode == "cooperative" {
				if data != full || !joined || out.PrivateStderrCloseInitiated || out.PreparedDirectTrigger != "" || d.Kind != mp.DeathExited || d.ExitCode != 0 || d.StderrDelivery.Err != nil || d.StderrDelivery.PrivateStderrCause != "" {
					t.Error("peer did not finish EOF-driven clean shutdown")
				}
			} else if joined || !out.PrivateStderrCloseInitiated || out.PreparedDirectTrigger != "grace_timer" || data != full {
				t.Error("stubborn control did not remain refused")
			}
		})
	}
}
