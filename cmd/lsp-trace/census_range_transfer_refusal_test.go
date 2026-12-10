//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// Test the renderer's checkpoint contract independently of the cursor CAS.
type testTransferCheckpoint struct{ error }

func (e testTransferCheckpoint) Unwrap() error                            { return e.error }
func (testTransferCheckpoint) CursorCheckpoint() (string, uint64, uint64) { return "READY", 1, 1 }

// Set only by the Darwin test fixture build; ordinary tests still run the
// direct controls and the wrapped refusal without the checkpoint seam.
var newTransferCheckpointForTest func(error) error

func TestCensusRangeTransferRefusalStreams(t *testing.T) {
	dir := t.TempDir()
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	end := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), end)
	defer cancel()
	c := ai.FolderRangeCapture{Root: root, Deadline: end, ByteLimit: 32767}
	_, refusal := c.Transfer(ctx, 0, strings.Repeat("a", 64), "plan", "observation", sessionruntime.PrivateDiscoveryOwnedMethods{})
	if !errors.Is(refusal, ai.ErrDurableInventory) {
		t.Fatalf("transfer refusal lost compatibility: %v", refusal)
	}
	var stdout, stderr bytes.Buffer
	if code := writeCensusOwnerFailure(&stderr, refusal); code != 1 || stdout.Len() != 0 {
		t.Fatalf("confirmed exit/stdout = %d / %q", code, stdout.String())
	}
	t.Logf("confirmed diagnostic stderr: %s", bytes.TrimSpace(stderr.Bytes()))
	var got map[string]any
	if err := json.Unmarshal(stderr.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{"status": "CAPACITY_BYTES", "stage": "FolderRangeCapture.transfer", "ordinal": float64(0), "requested_bytes": float64(32768), "limit_bytes": float64(32767), "scope": "capture_total", "scope_spent_bytes": float64(0), "capture_claim_attempted": false, "retry": false} {
		if got[k] != want {
			t.Errorf("diagnostic %s = %v; want %v", k, got[k], want)
		}
	}
	if _, ok := got["last_verified_cursor"]; ok {
		t.Fatal("invented a cursor checkpoint")
	}
	stderr.Reset()
	if code := writeCensusOwnerFailure(&stderr, testTransferCheckpoint{refusal}); code != 1 {
		t.Fatalf("checkpoint refusal exit = %d", code)
	}
	got = nil
	if err := json.Unmarshal(stderr.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	cursor, ok := got["last_verified_cursor"].(map[string]any)
	if !ok || cursor["phase"] != "READY" || cursor["next"] != float64(1) || cursor["spent"] != float64(1) {
		t.Fatalf("checkpoint not rendered: %s", stderr.Bytes())
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("preclaim refusal wrote files: %v, %v", entries, err)
	}
	for _, uncertain := range []error{ai.ErrRangeCaptureSpent, context.DeadlineExceeded, errors.Join(refusal, context.DeadlineExceeded)} {
		stderr.Reset()
		if code := writeCensusOwnerFailure(&stderr, uncertain); code != 1 {
			t.Fatalf("uncertain exit = %d", code)
		}
		got = nil
		if err := json.Unmarshal(stderr.Bytes(), &got); err != nil || got["Status"] != "REFUSED_OR_UNCERTAIN" {
			t.Fatalf("uncertain stderr = %q (%v)", stderr.String(), err)
		}
	}

	checkFallback := func(name string, uncertain error) {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := writeCensusOwnerFailure(&stderr, uncertain); code != 1 || stdout.Len() != 0 {
				t.Errorf("fallback exit/stdout = %d / %q; want 1 / empty", code, stdout.String())
			}
			var got map[string]any
			if err := json.Unmarshal(stderr.Bytes(), &got); err != nil {
				t.Fatalf("fallback stderr is not JSON: %q (%v)", stderr.String(), err)
			}
			if got["Schema"] != "lsp-trace.census-owner-refusal.v1" || got["Status"] != "REFUSED_OR_UNCERTAIN" {
				t.Errorf("fallback classifier = %q", stderr.String())
			}
			if _, confirmed := got["schema"]; confirmed {
				t.Errorf("confirmed diagnostic schema leaked: %q", stderr.String())
			}
		})
	}
	checkFallback("wrapped_refusal", fmt.Errorf("outer: %w", refusal))
	if checkpoint := newTransferCheckpointForTest; checkpoint != nil {
		checkFallback("wrapped_committed_checkpoint", fmt.Errorf("outer: %w", checkpoint(refusal)))
		checkFallback("committed_checkpoint_with_joined_causes", checkpoint(errors.Join(refusal, context.DeadlineExceeded)))
	}

	stderr.Reset()
	if code := runCensusOwnerOperation([]string{"prepared-range"}, nil, &stdout, &stderr); code != 1 || stdout.Len() != 0 {
		t.Fatalf("unconfirmed exit/ stdout = %d / %q", code, stdout.String())
	}
	got = nil
	if err := json.Unmarshal(stderr.Bytes(), &got); err != nil || got["Status"] != "REFUSED_OR_UNCERTAIN" {
		t.Fatalf("unconfirmed stderr = %q (%v)", stderr.String(), err)
	}
}
