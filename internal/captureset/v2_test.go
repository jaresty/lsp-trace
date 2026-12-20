package captureset

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/seedformat"
	"lsp-trace/sessionruntime"
)

// Synthetic wire observations only; no managed producer, provider or live store.
func v2Fixture(t *testing.T, count, batchSize int, mode string) (ManifestV2, [][]byte) {
	t.Helper()
	workspace := t.TempDir()
	plan := PlanV2{Workspace: workspace, SessionID: "session", Generation: 1, CensusPolicy: "census.v1", DuplicatePolicy: "retain-occurrences.v1", FileLedger: Ledger{Denominator: count, Entries: []LedgerEntry{}}, SymbolLedger: Ledger{Denominator: count, Entries: []LedgerEntry{}}, Targets: []TargetV2{}, Constituents: []ConstituentV2{}, Batches: []BatchV2{}}
	for i := 0; i < count; i++ {
		path := fmt.Sprintf("%02d.go", i)
		if err := os.WriteFile(filepath.Join(workspace, path), []byte("package p\n"), 0600); err != nil {
			t.Fatal(err)
		}
		seed, err := seedformat.EncodeCanonical(seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Seeds: []seedformat.Seed{{Type: seedformat.PositionType, Position: &seedformat.Position{Label: fmt.Sprintf("census-%06d", i), Path: path, Line: 1, Column: 1}}}}, workspace)
		if err != nil {
			t.Fatal(err)
		}
		identity := fmt.Sprintf("symbol-%d", i)
		plan.Targets = append(plan.Targets, TargetV2{Target: Target{CensusOrdinal: i, CanonicalSeedV2: string(seed), CanonicalSeedV2SHA256: rawDigest(seed)}, FileOrdinal: i, SymbolIdentity: identity, LanguageID: "go"})
		plan.FileLedger.Entries = append(plan.FileLedger.Entries, LedgerEntry{Ordinal: i, Identity: path, Disposition: "processed"})
		plan.SymbolLedger.Entries = append(plan.SymbolLedger.Entries, LedgerEntry{Ordinal: i, Identity: identity, Disposition: "prepared"})
	}
	var exact [][]byte
	for start := 0; start < count; start += batchSize {
		end := start + batchSize
		if end > count {
			end = count
		}
		batch := BatchV2{Batch: Batch{Ordinal: len(exact), TargetStart: start, TargetCount: end - start, ConstituentIndex: len(exact)}, DownDepth: 1, UpDepth: 1}
		seeds, err := CanonicalBatchSeedsV2(plan.Targets[start:end], workspace, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		batch.CanonicalSeedsV2, batch.CanonicalSeedsV2SHA256 = string(seeds), rawDigest(seeds)
		q := acquisition.Request{Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "context", SessionID: "session", Generation: 1, PositionEncoding: "utf-16"}, Limits: acquisition.Limits{MaxNodes: 10000, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
		for i, target := range plan.Targets[start:end] {
			p, err := targetSeedV2(target, workspace)
			if err != nil {
				t.Fatal(err)
			}
			line, ch := uint32(0), uint32(0)
			id := fmt.Sprintf("target-%06d", target.CensusOrdinal)
			if i == 0 {
				id = "root"
			}
			a := acquisition.Target{ID: id, Locator: acquisition.Locator{URI: (&url.URL{Scheme: "file", Path: filepath.Join(workspace, p.Path)}).String(), Line: &line, Character: &ch, LanguageID: "go"}, DownDepth: 1, UpDepth: 1}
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
		probe := func(ctx context.Context, _ acquisition.AcquisitionContext, s acquisition.Supply, method string, _ lsp.Position, _, _ int) (acquisition.DefinitionObservation, error) {
			item := itemFor(s.URI)
			raw := []byte(`[]`)
			if mode == "mixed" {
				uri := s.URI
				if method == "textDocument/definition" {
					uri += ".target"
				}
				raw, _ = json.Marshal([]lsp.Location{{URI: uri, Range: &item.SelectionRange}, {URI: uri, Range: &item.SelectionRange}})
			}
			if mode == "partial" && method == "textDocument/references" {
				acquisition.ObserveReferencesPrivate(ctx, acquisition.ReferencesLocal)
				return acquisition.DefinitionObservation{}, errors.New("DOCUMENT_SUPPLY_UNAVAILABLE")
			}
			locations, failure := syntax.ParseRaw(method, raw, 1000)
			if failure != nil {
				t.Fatal(failure)
			}
			pair, err := json.Marshal(struct{ ResultBase64 []byte }{raw})
			return acquisition.DefinitionObservation{Pair: pair, Locations: locations}, err
		}
		supplied := acquisition.WithDocumentSupply(client, func(_ context.Context, a acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
			content := []byte("package p\n")
			params, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": l.URI, "languageId": "go", "version": 1, "text": string(content)}})
			observation, err := json.Marshal(sessionruntime.DocumentSupply{Classification: graphprovenance.Supplied, SessionID: a.SessionID, Generation: a.Generation, URI: l.URI, DocumentVersion: 1, Method: "textDocument/didOpen", Content: content, Params: params})
			return acquisition.Supply{URI: l.URI, LanguageID: "go", Observation: observation}, err
		})
		var result acquisition.Result
		if mode == "calls" {
			result, err = acquisition.Acquire(context.Background(), client, q)
		} else {
			result, err = acquisition.AcquireMixed(context.Background(), supplied, q, probe)
		}
		if err != nil {
			t.Fatal(err)
		}
		v2, err := graphprovenance.CaptureV2(context.Background(), result, workspace)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := graphprovenance.CaptureV3(v2, "session", 1, manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable, Records: []manageddiagnostic.Record{}})
		if err != nil {
			t.Fatal(err)
		}
		c, err := AdmitConstituentV2(raw)
		if mode == "calls" {
			return ManifestV2{}, [][]byte{raw}
		}
		if err != nil {
			t.Fatal(err)
		}
		plan.Constituents = append(plan.Constituents, c)
		plan.Batches = append(plan.Batches, batch)
		exact = append(exact, raw)
	}
	m, err := PrepareV2(plan)
	if err != nil {
		t.Fatal(err)
	}
	return m, exact
}

// CaptureSetV2FixtureForTest is visible only to external-package qualification tests.
func CaptureSetV2FixtureForTest(t *testing.T) (ManifestV2, [][]byte) {
	return v2Fixture(t, 3, 2, "mixed")
}

func cloneV2(t *testing.T, m ManifestV2) ManifestV2 {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out ManifestV2
	if err = json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func resignV2(m ManifestV2) ManifestV2 { setIdentityV2(&m); return m }

func TestV2ClosedAdmission(t *testing.T) {
	if _, err := AdmitConstituentV2([]byte(`{"schema_version":"lsp-trace.graph-provenance.v3"}`)); err == nil {
		t.Fatal("incomplete carrier admitted")
	}
	if VersionV2 == Version || CaptureSetSelectorPrefixV2 == CaptureSetSelectorPrefix {
		t.Fatal("V1 namespace reused")
	}
	m, raw := v2Fixture(t, 1, 1, "mixed")
	c := m.Constituents[0]
	if c.SHA256 != rawDigest(raw[0]) || c.ByteLength != len(raw[0]) || c.ArtifactIdentity != graphprovenance.VersionV3+"/sha256/"+c.SHA256[7:] {
		t.Fatal("untruthful exact artifact identity")
	}
	for _, name := range []string{"digest", "length", "selector", "schema", "artifact"} {
		t.Run(name, func(t *testing.T) {
			bad := c
			switch name {
			case "digest":
				bad.SHA256 = "sha256:" + strings.Repeat("0", 64)
			case "length":
				bad.ByteLength++
			case "selector":
				bad.ImmutableSelector += "x"
			case "schema":
				bad.SchemaID = NativeV5SchemaID
			case "artifact":
				bad.ArtifactIdentity += "x"
			}
			if err := VerifyConstituentV2(bad, raw[0]); err == nil {
				t.Fatal("forged constituent identity admitted")
			}
		})
	}
	if _, err := AdmitConstituentV2(append(bytes.Clone(raw[0]), ' ')); err == nil {
		t.Fatal("noncanonical carrier admitted")
	}
	_, calls := v2Fixture(t, 1, 1, "calls")
	if _, err := AdmitConstituentV2(calls[0]); err == nil {
		t.Fatal("CALLS-only compatibility admitted")
	}
	if _, err := NativeV5Authority().Constituent(raw[0]); err == nil {
		t.Fatal("V1 native authority admitted V3")
	}
	var outer graphprovenance.EvidenceV3
	json.Unmarshal(raw[0], &outer)
	embedded, _ := base64.StdEncoding.DecodeString(outer.GraphProvenanceV2)
	var inner graphprovenance.EvidenceV2
	json.Unmarshal(embedded, &inner)
	inner.Acquisition.Targets[0].Requested.ID = "forged"
	embedded, _ = json.Marshal(inner)
	outer.GraphProvenanceV2 = base64.StdEncoding.EncodeToString(embedded)
	outer.GraphProvenanceV2SHA256 = rawDigest(embedded)
	altered, _ := json.Marshal(outer)
	if _, err := AdmitConstituentV2(append(altered, '\n')); err == nil {
		t.Fatal("semantic alteration admitted after recomputing embedded digest")
	}
}

func TestV2Roundtrip(t *testing.T) {
	for _, mode := range []string{"mixed", "empty", "partial", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			m, raw := v2Fixture(t, 4, 2, mode)
			before := bytes.Clone(raw[0])
			report, err := VerifyEvidenceV2(m, raw)
			if err != nil {
				t.Fatal(err)
			}
			if !report.ManifestValid || !report.ExactConstituentsVerified || !report.OrderedSeedCarrierJoinsVerified || report.BatchRequestAdapterValidated || report.ProducerTransportVerified || report.AnalyzedSourceAuthenticated {
				t.Fatal("verification claims collapsed")
			}
			manifest, err := EncodeCanonicalV2(m)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(manifest, []byte("native_v5")) {
				t.Fatal("private identity label leaked")
			}
			decoded, err := DecodeV2(manifest)
			if err != nil {
				t.Fatal(err)
			}
			again, err := EncodeCanonicalV2(decoded)
			if err != nil || !bytes.Equal(manifest, again) {
				t.Fatal("manifest not exact roundtrip")
			}
			reversed := [][]byte{raw[1], raw[0]}
			bundle, err := EncodeBundleV2(m, reversed)
			if err != nil {
				t.Fatal(err)
			}
			b, err := DecodeBundleV2(bundle)
			if err != nil {
				t.Fatal(err)
			}
			reencoded, err := EncodeBundleV2(b.Manifest, b.Constituents)
			if err != nil || !bytes.Equal(bundle, reencoded) || !bytes.Equal(b.Constituents[0], before) || !bytes.Equal(raw[0], before) {
				t.Fatal("exact constituent bytes lost")
			}
			_, inner, err := admitV2(b.Constituents[0])
			if err != nil {
				t.Fatal(err)
			}
			if mode == "mixed" && (len(inner.Acquisition.References) < 2 || len(inner.Acquisition.Definitions) < 2) {
				t.Fatalf("occurrence multiplicity lost: definitions=%d references=%d", len(inner.Acquisition.Definitions), len(inner.Acquisition.References))
			}
			if mode == "unavailable" && (len(inner.Acquisition.Graph.Nodes) != 0 || inner.Acquisition.AcquisitionComplete) {
				t.Fatal("unavailable evidence inflated")
			}
			if mode == "partial" && inner.Acquisition.AcquisitionComplete {
				t.Fatal("partial evidence inflated")
			}
			if mode == "partial" || mode == "empty" {
				want := acquisition.SuccessEmpty
				if mode == "partial" {
					want = acquisition.Unavailable
				}
				found := false
				for _, target := range inner.Acquisition.Targets {
					for _, exp := range target.Incoming.Expansions {
						for _, method := range exp.Methods {
							if method.Method == "textDocument/references" && method.Status == want {
								found = true
							}
						}
					}
				}
				if !found {
					t.Fatal("empty/unavailable reference facet not preserved")
				}
			}
			if m.Authority != 0 || m.SourceGraphComplete != "UNKNOWN" || m.GroupingAdmissible || len(m.CrossCaptureEdges) != 0 {
				t.Fatal("claim ceiling")
			}
			if _, err := RedactV2(m); !errors.Is(err, ErrRedactionUnsupportedV2) {
				t.Fatal("redaction not explicitly unsupported")
			}
			// V1 parsing and namespaces stay separate in both directions.
			if _, err := Decode(manifest); err == nil {
				t.Fatal("V1 parsed V2 manifest")
			}
			if _, err := decodePrivateBundle(bundle, NativeV5Authority()); err == nil {
				t.Fatal("V1 parsed V2 bundle")
			}
			if ValidatePublicationSelector(CaptureSetPublicationSelectorV2(m)) == nil || ValidatePublicationSelectorV2(CaptureSetSelectorPrefix+strings.Repeat("0", 64)+".bundle") == nil {
				t.Fatal("cross-version selector admitted")
			}
		})
	}
}

func TestV2ManifestJoins(t *testing.T) {
	m, raw := v2Fixture(t, 3, 2, "empty")
	for _, name := range []string{"missing", "duplicate", "reordered", "seed", "ledger", "ledger-order", "prepared-omitted", "file", "batch-gap", "batch-overlap", "batch-duplicate", "batch-seeds", "batch-depth", "authority", "complete", "grouping", "cross-edge", "redaction", "unknown", "identity"} {
		t.Run(name, func(t *testing.T) {
			bad := cloneV2(t, m)
			switch name {
			case "missing":
				bad.Targets = bad.Targets[:2]
			case "duplicate":
				bad.Targets[1] = bad.Targets[0]
			case "reordered":
				bad.Targets[0], bad.Targets[1] = bad.Targets[1], bad.Targets[0]
			case "seed":
				bad.Targets[0].CanonicalSeedV2 += " "
			case "ledger":
				bad.SymbolLedger.Entries[0].Identity = "other"
			case "ledger-order":
				bad.SymbolLedger.Entries[0], bad.SymbolLedger.Entries[1] = bad.SymbolLedger.Entries[1], bad.SymbolLedger.Entries[0]
			case "prepared-omitted":
				bad.SymbolLedger.Denominator++
				bad.SymbolLedger.Entries = append(bad.SymbolLedger.Entries, LedgerEntry{Ordinal: 3, Identity: "omitted", Disposition: "prepared"})
			case "file":
				bad.Targets[0].FileOrdinal = 1
			case "batch-gap":
				bad.Batches[1].TargetStart++
			case "batch-overlap":
				bad.Batches[1].TargetStart--
			case "batch-duplicate":
				bad.Batches[1].ConstituentIndex = 0
			case "batch-seeds":
				bad.Batches[0].CanonicalSeedsV2 = bad.Batches[1].CanonicalSeedsV2
			case "batch-depth":
				bad.Batches[0].DownDepth++
			case "authority":
				bad.Authority = 1
			case "complete":
				bad.SourceGraphComplete = "COMPLETE"
			case "grouping":
				bad.GroupingAdmissible = true
			case "cross-edge":
				bad.CrossCaptureEdges = []string{"forged"}
			case "redaction":
				bad.Disclosure = "REDACTED"
			case "unknown":
				bad.SchemaVersion = Version
			case "identity":
				bad.LogicalDigest = "sha256:" + strings.Repeat("0", 64)
			}
			if name != "identity" {
				bad = resignV2(bad)
			}
			if err := ValidateManifestV2(bad); err == nil {
				t.Fatal("invalid manifest join admitted")
			}
		})
	}
	// Structurally valid manifests must still fail evidence joins.
	for _, name := range []string{"association", "session", "generation", "workspace", "locator", "depth", "language"} {
		t.Run(name, func(t *testing.T) {
			bad := cloneV2(t, m)
			switch name {
			case "association":
				bad.Batches[0].ConstituentIndex, bad.Batches[1].ConstituentIndex = bad.Batches[1].ConstituentIndex, bad.Batches[0].ConstituentIndex
			case "session":
				bad.SessionID += "x"
			case "generation":
				bad.Generation++
			case "workspace":
				bad.Workspace += "x"
			case "locator":
				f, _ := seedformat.Decode([]byte(bad.Targets[0].CanonicalSeedV2), bad.Workspace)
				f.Seeds[0].Position.Column++
				s, _ := seedformat.EncodeCanonical(f, bad.Workspace)
				bad.Targets[0].CanonicalSeedV2 = string(s)
				bad.Targets[0].CanonicalSeedV2SHA256 = rawDigest(s)
			case "depth":
				bad.Batches[0].DownDepth++
			case "language":
				bad.Targets[0].LanguageID = "other"
			}
			for i, b := range bad.Batches {
				s, e := CanonicalBatchSeedsV2(bad.Targets[b.TargetStart:b.TargetStart+b.TargetCount], bad.Workspace, b.DownDepth, b.UpDepth)
				if e != nil {
					t.Fatal(e)
				}
				bad.Batches[i].CanonicalSeedsV2 = string(s)
				bad.Batches[i].CanonicalSeedsV2SHA256 = rawDigest(s)
			}
			bad = resignV2(bad)
			if err := ValidateManifestV2(bad); err != nil {
				t.Fatal("counterexample did not reach evidence gate", err)
			}
			if _, err := VerifyEvidenceV2(bad, raw); err == nil {
				t.Fatal("structurally valid substituted request admitted")
			}
		})
	}
	if _, err := VerifyEvidenceV2(m, raw[:1]); err == nil {
		t.Fatal("missing carrier admitted")
	}
	if _, err := VerifyEvidenceV2(m, [][]byte{raw[0], raw[0]}); err == nil {
		t.Fatal("duplicate carrier admitted")
	}
}

func TestV2StrictCodec(t *testing.T) {
	m, raw := v2Fixture(t, 1, 1, "empty")
	manifest, _ := EncodeCanonicalV2(m)
	for _, bad := range [][]byte{append(bytes.Clone(manifest), ' '), append(bytes.Clone(manifest), manifest...), bytes.Replace(manifest, []byte(`"authority":0`), []byte(`"authority":0,"authority":0`), 1), bytes.Replace(manifest, []byte(`"authority":0`), []byte(`"authority":0,"unrecognized":false`), 1), bytes.Replace(manifest, []byte(`"cross_capture_edges":[]`), []byte(`"cross_capture_edges":null`), 1)} {
		if _, err := DecodeV2(bad); err == nil {
			t.Fatal("noncanonical or nonclosed manifest admitted")
		}
	}
	bundle, err := EncodeBundleV2(m, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"magic", "truncated", "trailing", "manifest-length", "carrier-length", "carrier"} {
		t.Run(name, func(t *testing.T) {
			bad := bytes.Clone(bundle)
			switch name {
			case "magic":
				bad[7] = '1'
			case "truncated":
				bad = bad[:len(bad)-1]
			case "trailing":
				bad = append(bad, 0)
			case "manifest-length":
				binary.BigEndian.PutUint64(bad[8:16], ^uint64(0))
			case "carrier-length":
				binary.BigEndian.PutUint64(bad[16+len(manifest):], ^uint64(0))
			case "carrier":
				bad[len(bad)-2] ^= 1
			}
			if _, err := DecodeBundleV2(bad); err == nil {
				t.Fatal("invalid bundle admitted")
			}
		})
	}
	plan := m.PlanV2
	detached, err := PrepareV2(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.Targets[0].SymbolIdentity = "changed"
	if detached.Targets[0].SymbolIdentity == "changed" {
		t.Fatal("Prepare aliases caller")
	}
}

func TestV2Publication(t *testing.T) {
	m, raw := v2Fixture(t, 2, 1, "mixed")
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	p := NewPublisherV2(root)
	ctx := context.Background()
	result := p.Publish(ctx, m, raw)
	if result.Err != nil || !result.Committed || result.Receipt == nil || result.Code != "PUBLISHED" {
		t.Fatalf("publish: %+v", result)
	}
	bundle, _ := EncodeBundleV2(m, raw)
	if result.BundleSHA256 != rawDigest(bundle) || result.BundleByteLength != uint64(len(bundle)) {
		t.Fatal("stream bytes not bound")
	}
	anchor, err := publication.ReadVerifiedBoundFile(root, result.Receipt.FinalSelector, indexByteExtentV2())
	if err != nil || result.Receipt.Digest != rawDigest(anchor) || result.Receipt.ByteLength != uint64(len(anchor)) {
		t.Fatal("root receipt bytes not bound", err)
	}
	got, report, err := p.Verify(ctx, result.Receipt.FinalSelector)
	if err != nil || got.LogicalDigest != m.LogicalDigest || !report.ExactConstituentsVerified {
		t.Fatal("verify", err)
	}
	resolved, err := p.ResolveConstituent(ctx, result.Receipt.FinalSelector, m.Constituents[0].ImmutableSelector)
	if err != nil || !bytes.Equal(resolved, raw[0]) {
		t.Fatal("resolve", err)
	}
	if _, err = p.ResolveConstituent(ctx, result.Receipt.FinalSelector, ConstituentSelectorPrefixV2+strings.Repeat("0", 64)); err == nil {
		t.Fatal("unassociated constituent resolved")
	}
	duplicate := p.Publish(ctx, m, raw)
	if !errors.Is(duplicate.Err, os.ErrExist) || duplicate.Committed || duplicate.Receipt != nil {
		t.Fatal("no replace", duplicate)
	}
	after, err := publication.ReadVerifiedBoundFile(root, result.Receipt.FinalSelector, indexByteExtentV2())
	if err != nil || !bytes.Equal(after, anchor) {
		t.Fatal("no-replace altered final bytes", err)
	}
	wrong := CaptureSetSelectorPrefixV2 + strings.Repeat("0", 64) + ".bundle"
	_, err = publication.PublishBoundFile(root, wrong, anchor, func([]byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = p.Verify(ctx, wrong); err == nil {
		t.Fatal("selector/content mismatch verified")
	}
}

func TestV2PublicationFailures(t *testing.T) {
	m, raw := v2Fixture(t, 1, 1, "empty")
	for _, stage := range []string{"cancelled", "precommit-cancel", "committed-cancel", "committed-corruption", "invalid", "closed-root"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			root, err := publication.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			selector := CaptureSetPublicationSelectorV2(m)
			trace := func(e publication.BoundFileTraceEvent) {
				if stage == "precommit-cancel" && e.Stage == "TARGET" && e.Result == "ABSENT" {
					cancel()
				}
				if e.Stage == "HARDLINK" && e.Result == "INSTALLED" {
					if stage == "committed-cancel" {
						cancel()
					}
					if stage == "committed-corruption" {
						if err := os.WriteFile(filepath.Join(root.Path(), selector), []byte("altered"), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			p := NewPublisherV2WithTrace(root, trace)
			input := raw
			switch stage {
			case "cancelled":
				cancel()
			case "invalid":
				input = [][]byte{[]byte(`{}`)}
			case "closed-root":
				root.Close()
			}
			result := p.Publish(ctx, m, input)
			committed := strings.HasPrefix(stage, "committed-")
			if result.Err == nil || result.Committed != committed || (result.Receipt != nil) != committed {
				t.Fatalf("failure boundary %s: %+v", stage, result)
			}
			if strings.Contains(stage, "cancel") && !errors.Is(result.Err, context.Canceled) {
				t.Fatal("cancellation identity lost", result.Err)
			}
			if stage != "closed-root" {
				_, err := os.Stat(filepath.Join(root.Path(), selector))
				if committed && err != nil {
					t.Fatal("committed final disappeared", err)
				}
				if !committed && !os.IsNotExist(err) {
					t.Fatal("precommit final exists", err)
				}
			}
		})
	}
}
