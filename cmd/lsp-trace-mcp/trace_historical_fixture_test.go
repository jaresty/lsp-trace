package main

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Historical encoding fixture only: no public executor requests retired output.
func historicalMixedTraceFixture(t *testing.T) ([]byte, []byte) {
	t.Helper()
	ctx := context.Background()
	workspace := t.TempDir()
	path := filepath.Join(workspace, "a.go")
	if err := os.WriteFile(path, []byte("package fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	uri := fileuri.FromPath(path)
	line, char := uint32(0), uint32(0)
	client := acquisition.WithDocumentSupply(acquisition.NewWireClient(func(context.Context, acquisition.WireRequest) (json.RawMessage, error) {
		return json.RawMessage(`[]`), nil
	}), func(_ context.Context, _ acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
		return acquisition.Supply{URI: l.URI, LanguageID: "go"}, nil
	})
	q := acquisition.Request{Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "historical-fixture", SessionID: "fixture", Generation: 1, PositionEncoding: "utf-16"}, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: uri, Line: &line, Character: &char}, DownDepth: 1, UpDepth: 1}, Limits: acquisition.Limits{MaxNodes: 10, MaxRequests: new(10), MaxEvidenceBytes: 1 << 20, MaxPathWork: 100, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 16}}
	r, err := acquisition.AcquireMixed(ctx, client, q, func(context.Context, acquisition.AcquisitionContext, acquisition.Supply, string, lsp.Position, int, int) (acquisition.DefinitionObservation, error) {
		return acquisition.DefinitionObservation{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v4, err := graphprovenance.CaptureV4(r, manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable})
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := graphprovenance.CaptureV2(ctx, r, workspace)
	if err != nil {
		t.Fatal(err)
	}
	v5, err := graphprovenance.CaptureMixedV5(carrier, "fixture", 1, manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable}, nil, graphprovenance.V5Enrichment{ServerCommand: "historical-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	return v4, v5
}
