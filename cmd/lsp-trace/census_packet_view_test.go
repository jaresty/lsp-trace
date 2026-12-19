//go:build darwin || linux

package main

import (
	"bytes"
	"strings"
	"testing"
)

func packetViewFixture(raw []byte) *semanticIOFake {
	f := semanticFixture()
	f.raw = raw
	f.t.InputSHA256 = ""
	f.t.Schema = "lsp-trace.durable-inventory-task.v1"
	f.t.Artifacts[0].Bytes = len(raw)
	return f
}

func TestPacketViewLegacyAdvertisement(t *testing.T) {
	f := semanticFixture()
	f.t.Schema = "lsp-trace.durable-inventory-task.v1"
	f.t.InputSHA256 = ""
	f.t.Contract.Operations = map[string][]string{"read": {"lsp-trace", "census", "durable", "read", "run", "exact", "input", "0", "32768", "--store", "/private/store"}}
	got := censusOwnerTask(f.t, "/private/exact store").Contract.Operations["packet_view"]
	want := "lsp-trace|census|durable|packet-view|run|exact|-|-|0|text|--store|/private/exact store"
	if strings.Join(got, "|") != want {
		t.Fatalf("legacy advertisement missing or unpinned: %q", got)
	}
}

func TestPacketViewDispatch(t *testing.T) {
	var out, diagnostic bytes.Buffer
	code := runCensusDurable([]string{"packet-view", "run", "exact", "-", "-", "0", "text", "--store", "/nonexistent-packet-view-test-store"}, strings.NewReader(""), &out, &diagnostic)
	if code == 0 || out.Len() != 0 || !strings.Contains(diagnostic.String(), `"operation":"packet-view"`) {
		t.Fatalf("dispatch not recognized: %d %s %s", code, &out, &diagnostic)
	}
}
