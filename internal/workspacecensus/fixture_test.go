package workspacecensus

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/captureset"
	"lsp-trace/internal/census"
	ca "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/seedformat"
	"lsp-trace/sessionruntime"
)

type discoverFunc func(context.Context, ca.SessionIdentity) (ca.Discovery, error)

func (f discoverFunc) Discover(c context.Context, s ca.SessionIdentity) (ca.Discovery, error) {
	return f(c, s)
}

type acquireFunc func(context.Context, ca.BatchRequest) (ca.AcquiredWorkspace, error)

func (f acquireFunc) AcquireWorkspace(c context.Context, b ca.BatchRequest) (ca.AcquiredWorkspace, error) {
	return f(c, b)
}

// Controlled in-process wire observations, not a provider process or live store.
// Use the actual acquisition/carrier/core admission path, never a validation stub.
func projectionFixture(t *testing.T) ca.WorkspaceProjection {
	t.Helper()
	d := ca.Discovery{Session: ca.SessionIdentity{SessionID: "workspace-test", Generation: 7}, Workspace: t.TempDir(), Complete: true, Closure: ca.DiscoveryClosureSuccessful}
	content := []byte("package p\nfunc A() {}\n")
	for i := 0; i < 2; i++ {
		name := fmt.Sprintf("f%d.go", i)
		if err := os.WriteFile(filepath.Join(d.Workspace, name), content, 0600); err != nil {
			t.Fatal(err)
		}
		raw, err := seedformat.EncodeCanonical(seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Seeds: []seedformat.Seed{{Type: seedformat.PositionType, Position: &seedformat.Position{Label: fmt.Sprintf("census-%06d", i), Path: name, Line: 1, Column: 1}}}}, d.Workspace)
		if err != nil {
			t.Fatal(err)
		}
		r := lsp.Range{End: lsp.Position{Character: 1}}
		target := ca.PreparedTarget{CensusOrdinal: i, CanonicalSeedV2: raw, URI: (&url.URL{Scheme: "file", Path: filepath.Join(d.Workspace, name)}).String(), LanguageID: "go", Name: "A", Kind: 12, Range: r, SelectionRange: r, SymbolIdentity: fmt.Sprintf("%s#0:0:12:A:%d", name, i)}
		d.Targets = append(d.Targets, target)
		d.Accounting.Files = append(d.Accounting.Files, census.FileEntry{Ordinal: i, Disposition: census.FileSelected})
		d.Accounting.Symbols = append(d.Accounting.Symbols, census.SymbolEntry{Ordinal: i, Disposition: census.SymbolSelected})
		d.FileLedger.Entries = append(d.FileLedger.Entries, captureset.LedgerEntry{Ordinal: i, Identity: name, Disposition: ca.FileProcessed})
		d.SymbolLedger.Entries = append(d.SymbolLedger.Entries, captureset.LedgerEntry{Ordinal: i, Identity: target.SymbolIdentity, Disposition: ca.SymbolPrepared})
		d.EnumerationSymbols = append(d.EnumerationSymbols, ca.EnumerationSymbol{Ordinal: i, FileOrdinal: i, Name: "A", Kind: 12, DeclarationRange: r, SelectionRange: r, SelectionStart: r.Start, Disposition: census.SymbolSelected})
	}
	d.Accounting.FileDenominator = 2
	d.Accounting.SymbolDenominator = 2
	d.FileLedger.Denominator = 2
	d.SymbolLedger.Denominator = 2
	core := ca.WorkspaceCore{Planning: &ca.PlanningConfig{DownDepth: 1, UpDepth: 1, MaxBatchTargets: 1}, Discoverer: discoverFunc(func(context.Context, ca.SessionIdentity) (ca.Discovery, error) { return d, nil })}
	core.Acquirer = acquireFunc(func(ctx context.Context, b ca.BatchRequest) (ca.AcquiredWorkspace, error) {
		target := b.Targets[0]
		line, ch := target.Position().Line, target.Position().Character
		q := acquisition.Request{Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "controlled", SessionID: b.Session.SessionID, Generation: b.Session.Generation, PositionEncoding: "utf-16"}, Limits: acquisition.Limits{MaxNodes: 10000, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: target.URI, LanguageID: target.LanguageID, Line: &line, Character: &ch}, DownDepth: b.DownDepth, UpDepth: b.UpDepth}}
		item := lsp.CallHierarchyItem{Name: "A", Kind: 12, URI: target.URI, Range: lsp.Range{End: lsp.Position{Character: 10}}, SelectionRange: lsp.Range{End: lsp.Position{Character: 1}}}
		client := acquisition.NewWireClient(func(_ context.Context, w acquisition.WireRequest) (json.RawMessage, error) {
			switch w.Method {
			case "textDocument/prepareCallHierarchy":
				return json.Marshal([]lsp.CallHierarchyItem{item})
			case "textDocument/documentSymbol":
				return json.Marshal([]lsp.DocumentSymbol{{Name: item.Name, Kind: item.Kind, Range: item.Range, SelectionRange: item.SelectionRange}})
			default:
				return json.RawMessage(`[]`), nil
			}
		})
		supplied := acquisition.WithDocumentSupply(client, func(_ context.Context, a acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
			params, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": l.URI, "languageId": "go", "version": 1, "text": string(content)}})
			observation, err := json.Marshal(sessionruntime.DocumentSupply{Classification: graphprovenance.Supplied, SessionID: a.SessionID, Generation: a.Generation, URI: l.URI, DocumentVersion: 1, Method: "textDocument/didOpen", Content: content, Params: params})
			return acquisition.Supply{URI: l.URI, LanguageID: "go", Observation: observation}, err
		})
		probe := func(_ context.Context, _ acquisition.AcquisitionContext, s acquisition.Supply, method string, _ lsp.Position, _, _ int) (acquisition.DefinitionObservation, error) {
			raw, err := json.Marshal([]lsp.Location{{URI: s.URI, Range: &item.SelectionRange}})
			if err != nil {
				return acquisition.DefinitionObservation{}, err
			}
			locations, failure := syntax.ParseRaw(method, raw, 1000)
			if failure != nil {
				t.Fatal(failure)
			}
			pair, err := json.Marshal(struct{ ResultBase64 []byte }{raw})
			return acquisition.DefinitionObservation{Pair: pair, Locations: locations}, err
		}
		result, err := acquisition.AcquireMixed(ctx, supplied, q, probe)
		if err != nil {
			return ca.AcquiredWorkspace{}, err
		}
		v2, err := graphprovenance.CaptureV2(ctx, result, d.Workspace)
		if err != nil {
			return ca.AcquiredWorkspace{}, err
		}
		raw, err := graphprovenance.CaptureV3(v2, b.Session.SessionID, b.Session.Generation, manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable, Records: []manageddiagnostic.Record{}})
		return ca.AcquiredWorkspace{Session: b.Session, Version: graphprovenance.VersionV3, Raw: raw}, err
	})
	p, err := core.Run(context.Background(), d.Session)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
