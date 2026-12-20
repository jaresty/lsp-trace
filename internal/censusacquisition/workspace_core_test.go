package censusacquisition

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/captureset"
	"lsp-trace/internal/census"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/seedformat"
	"lsp-trace/sessionruntime"
)

type workspaceAcquireFunc func(context.Context, BatchRequest) (AcquiredWorkspace, error)

func (f workspaceAcquireFunc) AcquireWorkspace(ctx context.Context, b BatchRequest) (AcquiredWorkspace, error) {
	return f(ctx, b)
}

func workspaceDiscoveryFixture(t *testing.T, n int) Discovery {
	t.Helper()
	d := Discovery{Session: SessionIdentity{"workspace-test", 7}, Workspace: t.TempDir(), Complete: true, Closure: DiscoveryClosureSuccessful}
	for i := 0; i < n; i++ {
		path := fmt.Sprintf("f%03d.go", i)
		if err := os.WriteFile(filepath.Join(d.Workspace, path), []byte("package p\nfunc A() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		raw, err := seedformat.EncodeCanonical(seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Seeds: []seedformat.Seed{{Type: seedformat.PositionType, Position: &seedformat.Position{Label: fmt.Sprintf("census-%06d", i), Path: path, Line: 1, Column: 1}}}}, d.Workspace)
		if err != nil {
			t.Fatal(err)
		}
		r := lsp.Range{End: lsp.Position{Character: 1}}
		target := PreparedTarget{CensusOrdinal: i, CanonicalSeedV2: raw, URI: (&url.URL{Scheme: "file", Path: filepath.Join(d.Workspace, path)}).String(), LanguageID: "go", Name: "A", Kind: 12, Range: r, SelectionRange: r, SymbolIdentity: fmt.Sprintf("%s#0:0:12:A:%d", path, i)}
		d.Targets = append(d.Targets, target)
		d.Accounting.Files = append(d.Accounting.Files, census.FileEntry{Ordinal: i, Disposition: census.FileSelected})
		d.Accounting.Symbols = append(d.Accounting.Symbols, census.SymbolEntry{Ordinal: i, Disposition: census.SymbolSelected})
		d.FileLedger.Entries = append(d.FileLedger.Entries, captureset.LedgerEntry{Ordinal: i, Identity: path, Disposition: FileProcessed})
		d.SymbolLedger.Entries = append(d.SymbolLedger.Entries, captureset.LedgerEntry{Ordinal: i, Identity: target.SymbolIdentity, Disposition: SymbolPrepared})
		d.EnumerationSymbols = append(d.EnumerationSymbols, EnumerationSymbol{Ordinal: i, FileOrdinal: i, Name: "A", Kind: 12, DeclarationRange: r, SelectionRange: r, SelectionStart: r.Start, Disposition: census.SymbolSelected})
	}
	d.Accounting.FileDenominator = n
	d.Accounting.SymbolDenominator = n
	d.FileLedger.Denominator = n
	d.SymbolLedger.Denominator = n
	return d
}

// Actual AcquireMixed -> CaptureV2 -> CaptureV3 carriers with controlled wire
// observations. No provider, managed session, publication, or live store.
func workspaceCarrier(t *testing.T, b BatchRequest, workspace, mode string) []byte {
	t.Helper()
	q := acquisition.Request{Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "controlled", SessionID: b.Session.SessionID, Generation: b.Session.Generation, PositionEncoding: "utf-16"}, Limits: acquisition.Limits{MaxNodes: 10000, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
	for i, target := range b.Targets {
		line, ch := target.Position().Line, target.Position().Character
		a := acquisition.Target{ID: batchTargetID(i, target), Locator: acquisition.Locator{URI: target.URI, LanguageID: target.LanguageID, Line: &line, Character: &ch}, DownDepth: b.DownDepth, UpDepth: b.UpDepth}
		if i == 0 {
			q.Root = a
		} else {
			q.RequiredTargets = append(q.RequiredTargets, a)
		}
	}
	itemFor := func(uri string) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: "A", Kind: 12, URI: uri, Range: lsp.Range{End: lsp.Position{Character: 10}}, SelectionRange: lsp.Range{End: lsp.Position{Character: 1}}}
	}
	client := acquisition.NewWireClient(func(_ context.Context, w acquisition.WireRequest) (json.RawMessage, error) {
		switch w.Method {
		case "textDocument/prepareCallHierarchy":
			if mode == "unavailable" {
				return nil, errors.New("controlled unavailable")
			}
			var p lsp.PrepareCallHierarchyParams
			if err := json.Unmarshal(w.Params, &p); err != nil {
				return nil, err
			}
			return json.Marshal([]lsp.CallHierarchyItem{itemFor(p.TextDocument.URI)})
		case "textDocument/documentSymbol":
			item := itemFor(q.Root.Locator.URI)
			return json.Marshal([]lsp.DocumentSymbol{{Name: item.Name, Kind: item.Kind, Range: item.Range, SelectionRange: item.SelectionRange}})
		default:
			return json.RawMessage(`[]`), nil
		}
	})
	supplied := acquisition.WithDocumentSupply(client, func(_ context.Context, a acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
		content := []byte("package p\nfunc A() {}\n")
		language := l.LanguageID
		if language == "" {
			language = "go"
		}
		params, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": l.URI, "languageId": language, "version": 1, "text": string(content)}})
		observation, err := json.Marshal(sessionruntime.DocumentSupply{Classification: graphprovenance.Supplied, SessionID: a.SessionID, Generation: a.Generation, URI: l.URI, DocumentVersion: 1, Method: "textDocument/didOpen", Content: content, Params: params})
		return acquisition.Supply{URI: l.URI, LanguageID: language, Observation: observation}, err
	})
	probe := func(ctx context.Context, _ acquisition.AcquisitionContext, s acquisition.Supply, method string, _ lsp.Position, _, _ int) (acquisition.DefinitionObservation, error) {
		if mode == "partial" && method == "textDocument/references" {
			acquisition.ObserveReferencesPrivate(ctx, acquisition.ReferencesLocal)
			return acquisition.DefinitionObservation{}, errors.New("DOCUMENT_SUPPLY_UNAVAILABLE")
		}
		raw := []byte(`[]`)
		if mode == "mixed" {
			item := itemFor(s.URI)
			uri := s.URI
			if method == "textDocument/definition" {
				uri += ".target"
			}
			raw, _ = json.Marshal([]lsp.Location{{URI: uri, Range: &item.SelectionRange}, {URI: uri, Range: &item.SelectionRange}})
		}
		locations, failure := syntax.ParseRaw(method, raw, 1000)
		if failure != nil {
			t.Fatal(failure)
		}
		pair, err := json.Marshal(struct{ ResultBase64 []byte }{raw})
		return acquisition.DefinitionObservation{Pair: pair, Locations: locations}, err
	}
	result, err := acquisition.AcquireMixed(context.Background(), supplied, q, probe)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := graphprovenance.CaptureV2(context.Background(), result, workspace)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := graphprovenance.CaptureV3(v2, b.Session.SessionID, b.Session.Generation, manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable, Records: []manageddiagnostic.Record{}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func workspaceTestCore(t *testing.T, d Discovery, mode string) WorkspaceCore {
	return WorkspaceCore{Planning: &PlanningConfig{DownDepth: 1, UpDepth: 1, MaxBatchTargets: 2}, Discoverer: discoveryFunc(func(context.Context, SessionIdentity) (Discovery, error) { return d, nil }), Acquirer: workspaceAcquireFunc(func(_ context.Context, b BatchRequest) (AcquiredWorkspace, error) {
		return AcquiredWorkspace{Session: b.Session, Version: graphprovenance.VersionV3, Raw: workspaceCarrier(t, b, d.Workspace, mode)}, nil
	})}
}

func TestWorkspaceCoreRoundTrip(t *testing.T) {
	for _, mode := range []string{"mixed", "partial", "empty", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			d := workspaceDiscoveryFixture(t, 5)
			c := workspaceTestCore(t, d, mode)
			p, err := c.Run(context.Background(), d.Session)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Batches) != 3 || len(p.Constituents) != 3 || len(p.Manifest.Targets) != 5 {
				t.Fatal("target partition lost")
			}
			q, err := CloneWorkspaceProjection(p)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p, q) {
				t.Fatal("clone changed exact projection")
			}
			raws := make([][]byte, len(p.Constituents))
			for i := range raws {
				raws[i] = p.Constituents[i].Raw
				var outer graphprovenance.EvidenceV3
				if err := json.Unmarshal(raws[i], &outer); err != nil {
					t.Fatal(err)
				}
				embedded, err := base64.StdEncoding.DecodeString(outer.GraphProvenanceV2)
				if err != nil {
					t.Fatal(err)
				}
				var inner graphprovenance.EvidenceV2
				if err := json.Unmarshal(embedded, &inner); err != nil {
					t.Fatal(err)
				}
				a := inner.Acquisition
				if len(a.Targets) != len(p.Batches[i].Targets) || len(a.Supplies) == 0 {
					t.Fatal("source-bound target accounting lost")
				}
				switch mode {
				case "mixed":
					if len(a.Definitions) == 0 || len(a.References) == 0 {
						t.Fatal("mixed relations lost")
					}
				case "partial":
					if a.AcquisitionComplete {
						t.Fatal("partial fixture reported complete")
					}
				case "empty":
					for _, target := range a.Targets {
						if target.Outgoing.Status != acquisition.SuccessEmpty || target.Incoming.Status != acquisition.SuccessEmpty {
							t.Fatal("empty outcomes lost")
						}
					}
				case "unavailable":
					if len(a.Graph.Nodes) != 0 {
						t.Fatal("unavailable fixture reached nodes")
					}
					for _, target := range a.Targets {
						if target.Resolution.Status != acquisition.ResolutionFailed {
							t.Fatal("unavailable resolution lost")
						}
					}
				}
				if err := ValidateWorkspaceBatchArtifact(raws[i], p.Batches[i], d.Workspace); err != nil {
					t.Fatal(err)
				}
			}
			report, err := captureset.VerifyEvidenceV2(p.Manifest, raws)
			if err != nil {
				t.Fatal(err)
			}
			if !report.OrderedSeedCarrierJoinsVerified || report.ProducerTransportVerified || report.AnalyzedSourceAuthenticated || p.Manifest.GroupingAdmissible {
				t.Fatal("authority ceiling")
			}
			decoded, err := captureset.DecodeV2(p.ManifestBytes)
			if err != nil || !reflect.DeepEqual(decoded, p.Manifest) {
				t.Fatal("manifest roundtrip", err)
			}
			planned, err := c.PlanDiscovery(d.Session, d)
			if err != nil || !reflect.DeepEqual(planned, p.Batches) {
				t.Fatal("planning drift", err)
			}
			again, err := c.Run(context.Background(), d.Session)
			if err != nil || !bytes.Equal(p.ManifestBytes, again.ManifestBytes) {
				t.Fatal("nondeterministic manifest", err)
			}
		})
	}
}

func TestWorkspaceCoreRejectsDiscoverySubstitution(t *testing.T) {
	cases := map[string]func(*Discovery){
		"missing":       func(d *Discovery) { d.Targets = d.Targets[:2] },
		"duplicate":     func(d *Discovery) { d.Targets[1] = d.Targets[0] },
		"seed":          func(d *Discovery) { d.Targets[0].CanonicalSeedV2 = d.Targets[1].CanonicalSeedV2 },
		"locator":       func(d *Discovery) { d.Targets[0].URI = d.Targets[1].URI },
		"identity":      func(d *Discovery) { d.Targets[0].SymbolIdentity = "foreign" },
		"file-ordinal":  func(d *Discovery) { d.EnumerationSymbols[0].FileOrdinal = 1 },
		"ledger-file":   func(d *Discovery) { d.FileLedger.Entries[0].Identity = "foreign.go" },
		"ledger-symbol": func(d *Discovery) { d.SymbolLedger.Entries[0].Identity = "foreign" },
		"disposition":   func(d *Discovery) { d.FileLedger.Entries[0].Disposition = "excluded" },
		"generation":    func(d *Discovery) { d.Session.Generation++ },
		"incomplete":    func(d *Discovery) { d.Complete = false },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			d := workspaceDiscoveryFixture(t, 3)
			session := d.Session
			mut(&d)
			c := workspaceTestCore(t, d, "empty")
			called := false
			c.Acquirer = workspaceAcquireFunc(func(context.Context, BatchRequest) (AcquiredWorkspace, error) {
				called = true
				return AcquiredWorkspace{}, nil
			})
			p, err := c.Run(context.Background(), session)
			if err == nil || called || !reflect.DeepEqual(p, WorkspaceProjection{}) {
				t.Fatal("discovery substitution admitted", err)
			}
		})
	}
}

func TestWorkspaceCoreFailuresAreAtomic(t *testing.T) {
	for _, mode := range []string{"error", "generation", "version", "carrier-substitution", "request-mutation", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			d := workspaceDiscoveryFixture(t, 3)
			c := workspaceTestCore(t, d, "empty")
			base := c.Acquirer
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			var phase Phase
			c.OnErrorPhase = func(p Phase) { phase = p }
			sentinel := errors.New("controlled failure")
			c.Acquirer = workspaceAcquireFunc(func(ctx context.Context, b BatchRequest) (AcquiredWorkspace, error) {
				calls++
				got, err := base.AcquireWorkspace(ctx, b)
				if err != nil {
					return got, err
				}
				if b.Ordinal == 0 {
					return got, nil
				}
				switch mode {
				case "error":
					return got, sentinel
				case "generation":
					got.Session.Generation++
				case "version":
					got.Version = graphprovenance.VersionV5
				case "carrier-substitution":
					b.Targets[0].LanguageID = "foreign"
					got.Raw = workspaceCarrier(t, b, d.Workspace, "empty")
				case "request-mutation":
					b.Targets[0].URI = d.Targets[0].URI
					b.CanonicalSeedsV2[0] = '!'
					got.Raw = workspaceCarrier(t, b, d.Workspace, "empty")
				case "cancel":
					cancel()
				}
				return got, nil
			})
			p, err := c.Run(ctx, d.Session)
			if err == nil || calls != 2 || !reflect.DeepEqual(p, WorkspaceProjection{}) {
				t.Fatal("partial success leaked", err, calls)
			}
			wantPhase := PhaseBatchAdmission
			if mode == "error" || mode == "cancel" {
				wantPhase = PhaseBatchAcquire
			}
			if phase != wantPhase {
				t.Fatalf("admission order: got %s want %s", phase, wantPhase)
			}
			if mode == "error" && !errors.Is(err, sentinel) {
				t.Fatal("error lost")
			}
			if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost")
			}
		})
	}
}

func TestWorkspaceCoreCancellationCheckpoints(t *testing.T) {
	for _, afterDiscovery := range []bool{false, true} {
		t.Run(fmt.Sprint(afterDiscovery), func(t *testing.T) {
			d := workspaceDiscoveryFixture(t, 1)
			c := workspaceTestCore(t, d, "empty")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			discovered := false
			c.Discoverer = discoveryFunc(func(context.Context, SessionIdentity) (Discovery, error) { discovered = true; cancel(); return d, nil })
			if !afterDiscovery {
				cancel()
			}
			c.Acquirer = workspaceAcquireFunc(func(context.Context, BatchRequest) (AcquiredWorkspace, error) {
				t.Fatal("acquired after cancellation")
				return AcquiredWorkspace{}, nil
			})
			p, err := c.Run(ctx, d.Session)
			if !errors.Is(err, context.Canceled) || discovered != afterDiscovery || !reflect.DeepEqual(p, WorkspaceProjection{}) {
				t.Fatal("checkpoint", err)
			}
		})
	}
}

func TestWorkspaceProjectionMutationAndAliasGuards(t *testing.T) {
	d := workspaceDiscoveryFixture(t, 3)
	p, err := workspaceTestCore(t, d, "mixed").Run(context.Background(), d.Session)
	if err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(*WorkspaceProjection){
		"request-seed":     func(p *WorkspaceProjection) { p.Batches[0].CanonicalSeedsV2[0] = '!' },
		"target-seed":      func(p *WorkspaceProjection) { p.Batches[0].Targets[0].CanonicalSeedV2[0] = '!' },
		"language":         func(p *WorkspaceProjection) { p.Batches[0].Targets[0].LanguageID = "foreign" },
		"raw":              func(p *WorkspaceProjection) { p.Constituents[0].Raw[0] = '!' },
		"substitution":     func(p *WorkspaceProjection) { p.Constituents[0] = p.Constituents[1] },
		"manifest-seed":    func(p *WorkspaceProjection) { p.Manifest.Batches[0].CanonicalSeedsV2 = "foreign" },
		"manifest-target":  func(p *WorkspaceProjection) { p.Manifest.Targets[0].FileOrdinal++ },
		"manifest-symbol":  func(p *WorkspaceProjection) { p.Manifest.SymbolLedger.Entries[0].Identity = "foreign" },
		"manifest-file":    func(p *WorkspaceProjection) { p.Manifest.FileLedger.Entries[0].Identity = "foreign" },
		"manifest-meta":    func(p *WorkspaceProjection) { p.Manifest.Constituents[0].ByteLength++ },
		"manifest-bytes":   func(p *WorkspaceProjection) { p.ManifestBytes[0] = '!' },
		"discovery-seed":   func(p *WorkspaceProjection) { p.Discovery.Targets[0].CanonicalSeedV2[0] = '!' },
		"discovery-ledger": func(p *WorkspaceProjection) { p.Discovery.SymbolLedger.Entries[0].Identity = "foreign" },
		"discovery-row":    func(p *WorkspaceProjection) { p.Discovery.EnumerationSymbols[0].FileOrdinal++ },
		"planning":         func(p *WorkspaceProjection) { p.Planning.MaxBatchTargets = 1 },
	}
	for name, mut := range mutations {
		t.Run(name, func(t *testing.T) {
			q, err := CloneWorkspaceProjection(p)
			if err != nil {
				t.Fatal(err)
			}
			mut(&q)
			if _, err := CloneWorkspaceProjection(q); err == nil {
				t.Fatal("mutation admitted")
			}
			if err := ValidateWorkspaceProjection(p); err != nil {
				t.Fatal("alias mutated original", err)
			}
		})
	}
	// Source discovery storage was detached at the boundary too.
	d.Targets[0].CanonicalSeedV2[0] = '!'
	d.FileLedger.Entries[0].Identity = "foreign"
	if err := ValidateWorkspaceProjection(p); err != nil {
		t.Fatal("discovery alias", err)
	}
}

func TestWorkspaceV3NeverEntersPrivateV5Projection(t *testing.T) {
	d := workspaceDiscoveryFixture(t, 1)
	public, err := workspaceTestCore(t, d, "empty").Run(context.Background(), d.Session)
	if err != nil {
		t.Fatal(err)
	}
	private, err := run(t, discovery(1), nil)
	if err != nil {
		t.Fatal(err)
	}
	private.Constituents[0].Raw = public.Constituents[0].Raw
	if _, err := CloneProjection(private); err == nil {
		t.Fatal("public V3 admitted by private V5 clone")
	}
}
