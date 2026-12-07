//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"fmt"
	"lsp-trace/internal/graphprovenance"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// Fresh producer liveness is a necessary gate, not qualification of graph contents.
// TestTraceProcessV5ParityAndNoSeedSpecCustody exercises the prepared trace caller.
func TestFreshMixedProducerLiveness(t *testing.T) {
	for _, arm := range []string{"v4", "v5", "leiden"} {
		t.Run(arm, func(t *testing.T) {
			ws := t.TempDir()
			if e := os.WriteFile(filepath.Join(ws, "peer.log"), nil, 0600); e != nil {
				t.Fatal(e)
			}
			source := filepath.Join(ws, "A.go")
			if e := os.WriteFile(source, []byte("package typed\nfunc A(){}\n"), 0600); e != nil {
				t.Fatal(e)
			}
			uri := (&url.URL{Scheme: "file", Path: source}).String()
			manifest := filepath.Join(t.TempDir(), "seed.json")
			if e := os.WriteFile(manifest, []byte(fmt.Sprintf(`{"schema_version":"lsp-trace.seed-manifest.v2","coordinate_convention":"zero-based-session","root":{"id":"root","locator":{"uri":%q,"line":1,"character":5,"language_id":"go"},"down_depth":1,"up_depth":1},"required_targets":[],"limits":{},"expansion":{"topmost_siblings":%t}}`, uri, arm != "v4")), 0600); e != nil {
				t.Fatal(e)
			}
			args := []string{"--workspace", ws, "--server", os.Args[0], "--server-arg", "-test.run=^TestSharedDepthStdioPeer$", "--server-env", "SHARED_DEPTH_WS=" + ws, "--server-env", "SHARED_DEPTH_ARM=definition", "--server-env", "SHARED_DEPTH_LOG=" + filepath.Join(ws, "peer.log"), "--seed-manifest", manifest, "--language-id", "go"}
			v := graphprovenance.VersionV5
			if arm == "v4" {
				v = graphprovenance.VersionV4
			}
			args = append(args, "--output-version", v)
			if arm == "leiden" {
				args = append(args, "--group-by", "leiden", "--community-seed", "1", "--pagerank-top-k", "2", "--hub-top-k", "2", "--output", filepath.Join(t.TempDir(), "graph.json"))
			}
			var out, diag bytes.Buffer
			if code := runAcquisitionVersion("slice", "v3", args, &out, &diag); code != 0 {
				t.Fatalf("fresh producer %s: exit=%d stderr=%s", arm, code, diag.String())
			}
		})
	}
}
