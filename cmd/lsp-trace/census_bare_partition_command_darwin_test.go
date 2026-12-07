//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Real command and starter, with PATH containing only the synthetic wire peer.
func TestBarePartitionCommand(t *testing.T) { runMixedRelationshipFixture(t, "process") }

type peerRequest struct {
	Method, ID string
	Params     json.RawMessage
}

func TestPartitionCommandPeer(t *testing.T) {
	dir := os.Getenv("PARTITION_COMMAND_PEER_LOG")
	if dir == "" {
		t.Skip()
	}
	ws, e := os.Getwd()
	if e != nil {
		t.Fatal(e)
	}
	var issued []folderInventoryReply
	wire := mixedRangeWire(t, ws, &issued, "scoped")
	go func() { _, _ = io.Copy(wire.Stdin(), os.Stdin); wire.Stdin().Close() }()
	finished := make(chan struct{})
	go func() { io.Copy(os.Stdout, wire.Stdout()); close(finished) }()
	<-wire.done
	wire.output.Close()
	<-finished
	rows := make([]peerRequest, 0, len(issued))
	for _, q := range issued {
		rows = append(rows, peerRequest{q.method, q.id, q.params})
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, fmt.Sprint(os.Getpid())), raw, 0600); e != nil {
		t.Fatal(e)
	}
	os.Exit(0)
}
func verifyBareCommand(t *testing.T, ws, home, bin string, files map[string]string) {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	logDir := t.TempDir()
	peer := filepath.Join(bin, "gopls")
	script := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run='^TestPartitionCommandPeer$'\n"
	if e = os.WriteFile(peer, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestFirstDescribeProcess$", "--", "census", ws)
	cmd.Env = append(os.Environ(), "PARTITION_COMMAND_PEER_LOG="+logDir, "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
	var diag strings.Builder
	cmd.Stderr = &diag
	raw, e := cmd.Output()
	if e != nil {
		t.Fatal(e, diag.String())
	}
	entries, e := os.ReadDir(logDir)
	if e != nil || len(entries) != 2 {
		t.Fatal("expected two synthetic peers", entries, e)
	}
	var issued [2][]folderInventoryReply
	for _, entry := range entries {
		b, e := os.ReadFile(filepath.Join(logDir, entry.Name()))
		var rows []peerRequest
		if e != nil || json.Unmarshal(b, &rows) != nil {
			t.Fatal("peer log", e)
		}
		docs := 0
		for _, q := range rows {
			if q.Method == "textDocument/documentSymbol" {
				docs++
			}
		}
		i := 0
		if docs == 1 {
			i = 1
		} else if docs != 16 {
			t.Fatal("unexpected serviced range", docs)
		}
		if issued[i] != nil {
			t.Fatal("duplicate provider for range", i)
		}
		for _, q := range rows {
			issued[i] = append(issued[i], folderInventoryReply{method: q.Method, id: q.ID, params: q.Params})
		}
	}
	verifyScopedRanges(t, ws, home, files, issued, raw, "scoped")
}
