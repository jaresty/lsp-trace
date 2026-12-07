//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/sessionclient"
	mr "lsp-trace/internal/adr0011methodresult"
	"lsp-trace/internal/lsp"
	"lsp-trace/sessionruntime"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSourceBoundFirstDefinitionExchange(t *testing.T) {
	cfg := newInitializedRunnerTestConfig(t, 4*time.Second)
	ws := cfg.start.Process.Dir
	uri := func(n string) string { return (&url.URL{Scheme: "file", Path: filepath.Join(ws, n+".go")}).String() }
	log := filepath.Join(t.TempDir(), "peer")
	if e := os.WriteFile(log, nil, 0600); e != nil {
		t.Fatal(e)
	}
	for _, n := range []string{"A", "B"} {
		if e := os.WriteFile(filepath.Join(ws, n+".go"), []byte("package typed\nfunc "+n+"(){     }\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	cfg.start.Process.Args = []string{"-test.run=^TestSharedDepthStdioPeer$"}
	cfg.start.Process.Env = []string{"SHARED_DEPTH_WS=" + ws, "SHARED_DEPTH_LOG=" + log, "SHARED_DEPTH_ARM=definition"}
	var pair sessionruntime.OwnedMethodPair
	var candidate mr.Result
	code := runInitializedAcquisitionSession(cfg, func(ctx context.Context, s initializedAcquisitionSession) int {
		r := s.(*initializedAcquisitionRuntime)
		d := r.PrepareDocument(ctx, sessionruntime.DocumentRequest{SessionID: r.SessionID(), Generation: r.Generation(), URI: uri("A"), LanguageID: "go", CaptureSupply: true})
		if d.Supply == nil {
			t.Errorf("missing supplied A: %v", d.Failure)
			return 1
		}
		source := sessionruntime.OwnedDocumentBinding{URI: d.Supply.URI, Version: d.Supply.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(d.Supply.Content))}
		ac := acquisition.AcquisitionContext{SessionID: r.SessionID(), Generation: r.Generation()}
		op, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		var e error
		pair, candidate, e = sessionclient.ObserveDefinitionPrivate(op, r, ac, source, lsp.Position{Line: 1, Character: 5}, 65536, 4)
		if e != nil {
			t.Error(e)
			return 1
		}
		// Exercise the existing source guard on the exact returned B location.
		hit := candidate.Items[0]
		dB := r.PrepareDocument(op, sessionruntime.DocumentRequest{SessionID: ac.SessionID, Generation: ac.Generation, URI: hit.URI, CaptureSupply: true, PreparedNoFollow: true, PrivateSourceByteLimit: 4096})
		if dB.Supply == nil {
			t.Fatalf("bounded B supply: %v", dB.Failure)
		}
		b := sessionruntime.OwnedDocumentBinding{URI: hit.URI, Version: dB.Supply.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(dB.Supply.Content))}
		params, _ := json.Marshal(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: b.URI}, Position: lsp.Position{Line: hit.Range.Start.Line, Character: hit.Range.Start.Character}})
		for i, version := range []int{b.Version, b.Version + 1, b.Version, b.Version} {
			if i == 2 {
				b.SHA256 = source.SHA256
			}
			if i == 3 {
				b = source
			}
			b.Version = version
			attempt := r.RoundTrip(op, sessionruntime.RoundTripRequest{SessionID: ac.SessionID, Generation: ac.Generation, Method: "textDocument/prepareCallHierarchy", Params: params, Deadline: time.Now().Add(time.Second), MaxBytes: 65536, MaxMessages: 4, ExpectedOwnedDocument: &b})
			if i == 0 {
				if attempt.Failure != "" || attempt.RequestBytes == 0 {
					t.Fatalf("exact prepare: %+v", attempt)
				}
			} else if attempt.Failure != sessionruntime.DocumentSupplyUnavailable || attempt.RequestBytes != 0 {
				t.Fatalf("unexpected guarded prepare B version=%d: %+v", version, attempt)
			}
			t.Logf("guarded prepare(B) supplied version=%d expected=%d failure=%s requestBytes=%d", dB.Supply.DocumentVersion, version, attempt.Failure, attempt.RequestBytes)
		}
		source.Version++
		if _, _, e = sessionclient.ObserveDefinitionPrivate(op, r, ac, source, lsp.Position{Line: 1, Character: 5}, 65536, 4); e == nil {
			t.Error("stale source accepted")
		}
		return 0
	})
	if code != 0 {
		t.Fatalf("runner: %d %s", code, cfg.stderr)
	}
	raw, e := os.ReadFile(log)
	if e != nil {
		t.Fatal(e)
	}
	req, reply, prep := 0, 0, 0
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var row [5]string
		if e = json.Unmarshal(line, &row); e != nil {
			t.Fatal(e)
		}
		if row[2] == "textDocument/prepareCallHierarchy" && row[3] == "B" {
			if row[0] == "request" {
				prep++
			}
		}
		if row[2] != "textDocument/definition" {
			continue
		}
		if row[1] != fmt.Sprint(pair.Key.ID) {
			t.Fatalf("unexpected definition write id=%s", row[1])
		}
		if row[0] == "request" && row[4] == string(pair.Params) {
			req++
		}
		if row[0] == "reply" && row[4] == string(pair.Result) {
			reply++
		}
	}
	var hits []lsp.Location
	if prep != 1 {
		t.Fatalf("guarded prepare writes=%d", prep)
	}
	if json.Unmarshal(pair.Result, &hits) != nil || len(hits) != 1 || hits[0].URI != uri("B") || req != 1 || reply != 1 {
		t.Fatalf("wrong exchange %s (%d,%d)", pair.Result, req, reply)
	}
	artifact, e := mr.BuildOwnerPairCanonical(pair)
	if e != nil {
		t.Fatal(e)
	}
	if len(candidate.Items) != 1 || candidate.Items[0].URI != hits[0].URI || candidate.Items[0].Ordinal != 0 {
		t.Fatalf("wrong observed candidates: %+v", candidate)
	}
	t.Logf("captured definition A -> location B: key=%v canonical bytes=%d; stale source produced no second peer write", pair.Key, len(artifact))
}
