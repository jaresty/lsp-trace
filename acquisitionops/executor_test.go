package acquisitionops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/sessionclient"
	"lsp-trace/internal/acquisitionorchestration"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/hydratedinspection"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/seedbinding"
	"lsp-trace/internal/session"
	"lsp-trace/internal/v5sourcesnapshot"
	"lsp-trace/sessionruntime"
	"net/url"
	"os"
	"path/filepath"
)

type forbiddenRuntime struct{ calls int }

func (r *forbiddenRuntime) Metadata(string, uint64) (sessionruntime.SessionMetadata, session.Failure) {
	r.calls++
	return sessionruntime.SessionMetadata{}, session.SessionNotFound
}
func (r *forbiddenRuntime) RoundTrip(context.Context, sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult {
	r.calls++
	return sessionruntime.RoundTripResult{}
}
func (r *forbiddenRuntime) Records() []sessionruntime.Record { r.calls++; return nil }

const validManifest = `{"schema_version":"lsp-trace.seed-manifest.v2","coordinate_convention":"zero-based-session","root":{"id":"root","locator":{"uri":"file:///fixture/a.go","line":0,"character":0}},"required_targets":[]}`

func executeTrustedV5(ctx context.Context, runtime Runtime, request operation.Request) (operation.Result, *operation.Failure) {
	if request.RequestID == "" {
		request.RequestID = "test-trusted-v5"
	}
	return acquisitionorchestration.ExecuteLegacyManifest(ctx, runtime, request)
}

func TestManifestClosedPreflight(t *testing.T) {
	store := nativeTestStore(t)
	for _, change := range []struct{ name, old, new string }{
		{"empty-symbol-with-position", `"character":0`, `"character":0,"symbol":""`},
		{"empty-language", `"character":0`, `"character":0,"language_id":""`},
		{"unknown-selector", `"character":0`, `"character":0,"name":"a"`},
		{"partial-position", `,"character":0`, ``},
		{"null-coordinate", `"character":0`, `"character":null`},
		{"duplicate-coordinate", `"character":0`, `"character":0,"character":1`},
		{"negative", `"character":0`, `"character":-1`},
		{"fraction", `"character":0`, `"character":0.5`},
		{"overflow", `"character":0`, `"character":4294967296`},
		{"URI", `file:///fixture/a.go`, `file:///fixture/../a.go`},
		{"version", `.v2`, `.v99`},
		{"root-id", `"id":"root"`, `"id":"primary"`},
	} {
		t.Run(change.name, func(t *testing.T) {
			raw := strings.Replace(validManifest, change.old, change.new, 1)
			r := &forbiddenRuntime{}
			_, fail := NewExecutor(r).Execute(context.Background(), operation.Request{Name: SliceV3, ArtifactStore: store, Input: json.RawMessage(`{"session_id":"s","generation":1,"seed_manifest":` + raw + `}`)})
			if fail == nil || fail.Code != "INVALID_INPUT" || r.calls != 0 {
				t.Fatalf("ASSERT_PREFLIGHT_BEFORE_RUNTIME: failure=%v calls=%d", fail, r.calls)
			}
		})
	}
}
func request(mode, raw string) operation.Request {
	return operation.Request{Name: operation.Name(mode), Input: json.RawMessage(raw)}
}

func TestCloneGraphForV5DoesNotMutateFrozenV2Graph(t *testing.T) {
	fixture := func() graph.Result {
		origin := graph.NewNode(graph.Item{Name: "root", Kind: 12, URI: "file:///fixture.go"})
		candidate := graph.NewNode(graph.Item{Name: "sibling", Kind: 12, URI: "file:///fixture.go"})
		return graph.Result{
			SchemaVersion: graph.SchemaVersionV3,
			Invocation:    graph.Invocation{Seeds: []graph.InvocationSeed{{Label: "root"}}},
			Seeds:         []graph.SeedResult{{Label: "root"}},
			SiblingCandidates: []graph.SiblingCandidate{{
				SeedLabel: "root", Origin: origin, Candidate: candidate,
				ProviderEvidence: []string{"captured-provider"},
			}},
		}
	}
	carrier := func(source graph.Result) graphprovenance.EvidenceV2 {
		graphBytes, err := json.Marshal(source)
		if err != nil {
			t.Fatal(err)
		}
		return graphprovenance.EvidenceV2{
			SchemaVersion: graphprovenance.VersionV2,
			Policy:        graphprovenance.PolicyV2,
			GraphBytes:    graphBytes,
			Acquisition:   acquisition.Result{Graph: source},
		}
	}

	shallowCarrier := carrier(fixture())
	shallow := shallowCarrier.Acquisition.Graph
	shallow.SiblingCandidates[0].SeedIdentity = "enriched"
	shallow.SiblingCandidates[0].ProviderEvidence[0] = "enriched-provider"
	if _, err := json.Marshal(shallowCarrier); err == nil || !strings.Contains(err.Error(), "V2 typed graph differs from captured bytes") {
		t.Fatalf("ASSERT_V5_SHALLOW_CONTROL_REPRODUCES_CARRIER_FAILURE: %v", err)
	}

	source := fixture()
	frozenCarrier := carrier(source)
	before, err := json.Marshal(frozenCarrier)
	if err != nil {
		t.Fatal(err)
	}
	cloned, err := cloneGraphForV5(source)
	if err != nil {
		t.Fatal(err)
	}
	independentSiblings, err := cloneSiblingCandidatesForV5(source.SiblingCandidates)
	if err != nil {
		t.Fatal(err)
	}
	cloned.SiblingCandidates = independentSiblings
	cloned.SiblingCandidates[0].SeedIdentity = "enriched"
	cloned.SiblingCandidates[0].ProviderEvidence[0] = "enriched-provider"
	after, err := json.Marshal(frozenCarrier)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("ASSERT_V5_DEEP_CLONE_PRESERVES_FROZEN_V2_CARRIER_BYTES: before=%s after=%s", before, after)
	}
}

func TestUngroupedProductionV5PreservesExactBaselineBytesAndSchema(t *testing.T) {
	store := nativeTestStore(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	selector, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "v5-baseline", Workspace: root, Profile: "fake", EnvironmentReference: "hermetic"})
	if err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(root, "a.go")}).String()
	manifest := Manifest{SchemaVersion: ManifestVersion, CoordinateConvention: "zero-based-session", Root: Target{ID: "root", Locator: lspLocator(uri)}, RequiredTargets: []Target{}, Expansion: Expansion{TopmostSiblings: true}}
	run := func(input Input) []byte {
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		result, failure := executeTrustedV5(context.Background(), &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}, operation.Request{Name: SliceV3, ArtifactStore: store, Input: raw})
		if failure != nil {
			t.Fatalf("ASSERT_UNGROUPED_PRODUCTION_V5_BASELINE_SUCCESS: %v", failure)
		}
		return result.Artifact
	}
	baseline := run(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.NativeRecordFormat})
	production := run(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest})
	nativeTestOpen(t, store, baseline)
	nativeTestOpen(t, store, production)
	if !bytes.Equal(baseline, production) {
		t.Fatalf("ASSERT_UNGROUPED_PRODUCTION_V5_BYTE_FOR_BYTE_BASELINE: baseline=%s production=%s", baseline, production)
	}
}

func TestGroupedSliceRejectsInvalidModesBeforeRuntime(t *testing.T) {
	store := nativeTestStore(t)
	for _, raw := range []string{
		`{"session_id":"s","generation":1,"seed_manifest":` + validManifest + `,"group_by":"unknown"}`,
		`{"session_id":"s","generation":1,"seed_manifest":` + validManifest + `,"group_by":"leiden"}`,
		`{"session_id":"s","generation":1,"seed_manifest":` + validManifest + `,"group_by":"leiden","group_options":{"seed":1,"pagerank_top_k":1,"hub_top_k":1},"output_selector":"graph.json","output_version":"lsp-trace.native-acquisition-record.v1"}`,
	} {
		runtime := &forbiddenRuntime{}
		_, failure := NewExecutor(runtime).Execute(context.Background(), operation.Request{Name: SliceV3, ArtifactStore: store, Input: json.RawMessage(raw)})
		if failure == nil || failure.Code != operation.FailureInvalidInput || runtime.calls != 0 {
			t.Fatalf("ASSERT_GROUPED_SLICE_PREFLIGHT_BEFORE_ACQUISITION: failure=%v calls=%d", failure, runtime.calls)
		}
	}
}

type v3ParityRuntime struct {
	profile runtimeprofile.Profile
	uri     string
	queries int
	methods []string
}

func (r *v3ParityRuntime) Metadata(string, uint64) (sessionruntime.SessionMetadata, session.Failure) {
	return sessionruntime.SessionMetadata{PositionEncoding: "utf-16", CallHierarchySupport: true, ServerCommand: "controlled-v3-parity-runtime"}, ""
}
func (r *v3ParityRuntime) Records() []sessionruntime.Record {
	return []sessionruntime.Record{{SessionID: "fixture", Profile: r.profile, Generation: 9007199254740993, State: session.Ready}}
}
func (r *v3ParityRuntime) PrepareDocument(_ context.Context, req sessionruntime.DocumentRequest) sessionruntime.DocumentResult {
	content := []byte("package fixture\n\nsiblingX\n\n\n")
	params, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": req.URI, "languageId": "go", "version": 1, "text": string(content)}})
	return sessionruntime.DocumentResult{URI: req.URI, LanguageID: "go", Supply: &sessionruntime.DocumentSupply{URI: req.URI, SessionID: req.SessionID, Generation: req.Generation, DocumentVersion: 1, Classification: graphprovenance.Supplied, Method: "textDocument/didOpen", Params: params, Content: content}}
}
func (r *v3ParityRuntime) RoundTrip(_ context.Context, req sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult {
	r.methods = append(r.methods, req.Method)
	leafRange := lsp.Range{End: lsp.Position{Character: 4}}
	siblingRange := lsp.Range{Start: lsp.Position{Line: 2}, End: lsp.Position{Line: 2, Character: 7}}
	if req.Method == "textDocument/documentSymbol" {
		rootRange := lsp.Range{End: lsp.Position{Line: 4}}
		raw, _ := json.Marshal([]lsp.DocumentSymbol{{Name: "Fixture", Kind: 5, Range: rootRange, SelectionRange: rootRange, Children: []lsp.DocumentSymbol{{Name: "leaf", Kind: 12, Range: leafRange, SelectionRange: leafRange}, {Name: "sibling", Kind: 12, Range: siblingRange, SelectionRange: siblingRange}}}})
		return sessionruntime.RoundTripResult{Result: raw}
	}
	if req.Method == "textDocument/prepareCallHierarchy" {
		item := lsp.CallHierarchyItem{Name: "leaf", Kind: 12, URI: r.uri, Range: leafRange, SelectionRange: leafRange}
		if bytes.Contains(req.Params, []byte(`"line":2`)) {
			preparedRange := siblingRange
			preparedRange.End.Character++
			item = lsp.CallHierarchyItem{Name: "sibling", Kind: 12, URI: r.uri, Range: preparedRange, SelectionRange: siblingRange}
		}
		raw, _ := json.Marshal([]lsp.CallHierarchyItem{item})
		return sessionruntime.RoundTripResult{Result: raw}
	}
	return sessionruntime.RoundTripResult{Result: json.RawMessage(`[]`)}
}
func (r *v3ParityRuntime) Diagnostics(string, uint64) manageddiagnostic.QueryResult {
	r.queries++
	return manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable, Records: []manageddiagnostic.Record{}}
}
func (r *v3ParityRuntime) SeedCustodyProvenance(string, uint64) (seedbinding.CustodyMode, bool) {
	return seedbinding.VerifiedHost, true
}
func (r *v3ParityRuntime) SeedCustodyReceipt(string, uint64) (string, bool) {
	return "host-receipt:fixture:9007199254740993", true
}

type zeroSiblingRuntime struct{ *v3ParityRuntime }

func (r *zeroSiblingRuntime) RoundTrip(ctx context.Context, req sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult {
	if req.Method == "textDocument/documentSymbol" {
		leafRange := lsp.Range{End: lsp.Position{Character: 4}}
		raw, _ := json.Marshal([]lsp.DocumentSymbol{{Name: "leaf", Kind: 12, Range: leafRange, SelectionRange: leafRange}})
		return sessionruntime.RoundTripResult{Result: raw}
	}
	return r.v3ParityRuntime.RoundTrip(ctx, req)
}

func TestManagedV5AdmitsAttemptedExpansionWithNoExactSiblingRelations(t *testing.T) {
	store := nativeTestStore(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	selector, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "v5-zero-siblings", Workspace: root, Profile: "fake", EnvironmentReference: "hermetic"})
	if err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(root, "a.go")}).String()
	manifest := Manifest{SchemaVersion: ManifestVersion, CoordinateConvention: "zero-based-session", Root: Target{ID: "root", Locator: lspLocator(uri)}, RequiredTargets: []Target{}, Expansion: Expansion{TopmostSiblings: true}}
	run := func(grouped bool) operation.Result {
		input := Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.NativeRecordFormat}
		request := operation.Request{Name: SliceV3, ArtifactStore: store}
		if grouped {
			input.OutputVersion = graphprovenance.NativeRecordFormat
			input.GroupBy = "leiden"
			input.GroupOptions = &GroupOptions{Seed: 19, PageRankTopK: 1, HubTopK: 1}
			input.OutputSelector = "graph.json"
			publicationRoot, openErr := publication.OpenRoot(t.TempDir())
			if openErr != nil {
				t.Fatal(openErr)
			}
			defer publicationRoot.Close()
			request.PublicationRoot = publicationRoot
		}
		raw, marshalErr := json.Marshal(input)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		request.Input = raw
		result, failure := executeTrustedV5(context.Background(), &zeroSiblingRuntime{v3ParityRuntime: &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}}, request)
		if failure != nil {
			t.Fatalf("ASSERT_V5_ZERO_EXACT_SIBLINGS_ADMITTED/grouped=%t: %v", grouped, failure)
		}
		return result
	}

	ungrouped := run(false)
	opened := nativeTestOpen(t, store, ungrouped.Artifact)
	if !opened.Record.Intent.Request.TopmostSiblings || len(opened.Views.Graph.SiblingCandidates) != 0 || len(opened.Views.Omissions) != 0 {
		t.Fatal("requested empty sibling expansion not preserved")
	}
	observed := false
	for _, op := range opened.Record.Operations {
		o := op.Observation
		if o.Method == "textDocument/documentSymbol" {
			observed = true
			if !o.Attempted || !o.CaptureComplete || o.Outcome != "SUCCESS" {
				t.Fatal("empty sibling enumeration not successful", o.Outcome)
			}
		}
	}
	if !observed {
		t.Fatal("requested sibling enumeration not recorded")
	}
	grouped := run(true)
	assertSharedMixedGrouping(t, grouped.Artifact, nil, 1, store)
	if !bytes.Contains(grouped.Artifact, []byte(programcpresentation.MixedVersion)) {
		t.Fatalf("ASSERT_V5_ZERO_EXACT_SIBLINGS_GROUPED_LEIDEN: %s", grouped.Artifact)
	}
}

func TestManagedV5DoesNotRequestOptionalSiblingExpansion(t *testing.T) {
	store := nativeTestStore(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	selector, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "v5-siblings-not-requested", Workspace: root, Profile: "fake", EnvironmentReference: "hermetic"})
	if err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(root, "a.go")}).String()
	manifest := Manifest{SchemaVersion: ManifestVersion, CoordinateConvention: "zero-based-session", Root: Target{ID: "root", Locator: lspLocator(uri)}, RequiredTargets: []Target{}}
	runtime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
	input, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.NativeRecordFormat})
	got, failure := executeTrustedV5(context.Background(), runtime, operation.Request{Name: SliceV3, ArtifactStore: store, Input: input})
	if failure != nil {
		t.Fatalf("ASSERT_V5_OPTIONAL_SIBLINGS_NOT_REQUESTED_ADMITTED: %v", failure)
	}
	if slices.Contains(runtime.methods, "textDocument/documentSymbol") {
		t.Fatalf("ASSERT_V5_OPTIONAL_SIBLINGS_NOT_ACQUIRED: methods=%v", runtime.methods)
	}
	opened := nativeTestOpen(t, store, got.Artifact)
	if opened.Record.Intent.Request.TopmostSiblings || len(opened.Views.Graph.SiblingCandidates) != 0 {
		t.Fatal("unrequested sibling expansion changed")
	}
	for _, op := range opened.Record.Operations {
		if op.Observation.Method == "textDocument/documentSymbol" {
			t.Fatal("unrequested enumeration recorded")
		}
	}
	publicationDir := t.TempDir()
	publicationRoot, err := publication.OpenRoot(publicationDir)
	if err != nil {
		t.Fatal(err)
	}
	defer publicationRoot.Close()
	groupedInput, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.NativeRecordFormat, GroupBy: "leiden", GroupOptions: &GroupOptions{Seed: 19, PageRankTopK: 1, HubTopK: 1}, OutputSelector: "graph.json"})
	groupedRuntime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
	grouped, groupedFailure := executeTrustedV5(context.Background(), groupedRuntime, operation.Request{Name: SliceV3, ArtifactStore: store, Input: groupedInput, PublicationRoot: publicationRoot})
	if groupedFailure != nil || !bytes.Contains(grouped.Artifact, []byte(programcpresentation.MixedVersion)) || slices.Contains(groupedRuntime.methods, "textDocument/documentSymbol") {
		t.Fatalf("ASSERT_V5_OPTIONAL_SIBLINGS_GROUPED_LEIDEN: failure=%v methods=%v artifact=%s", groupedFailure, groupedRuntime.methods, grouped.Artifact)
	}
	published, err := os.ReadFile(filepath.Join(publicationDir, "graph.json"))
	if err != nil {
		t.Fatal(err)
	}
	nativeTestOpen(t, store, published)
	assertSharedMixedGrouping(t, grouped.Artifact, published, 1, store)
}

func TestFR23CanonicalPublicSurfaceByteParity(t *testing.T) {
	store := nativeTestStore(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	selector, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "fr23-parity", Workspace: root, Profile: "fake", EnvironmentReference: "hermetic"})
	if err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(root, "a.go")}).String()
	manifest := Manifest{SchemaVersion: ManifestVersion, CoordinateConvention: "zero-based-session", Root: Target{ID: "root", Locator: lspLocator(uri)}, RequiredTargets: []Target{}}
	typed, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest})
	manifestRaw, _ := json.Marshal(manifest)
	mcpRaw := []byte(`{"session_id":"fixture","generation":9007199254740993,"seed_manifest":` + string(manifestRaw) + `}`)
	run := func(name operation.Name, input []byte) ([]byte, *v3ParityRuntime) {
		runtime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
		var got operation.Result
		var failure *operation.Failure
		if name == SliceV3 {
			got, failure = executeTrustedV5(t.Context(), &custodyRuntime{v3ParityRuntime: runtime, provenance: seedbinding.CallerAssertedLocal, found: true}, operation.Request{Name: name, ArtifactStore: store, Input: input})
		} else {
			got, failure = NewExecutor(runtime).Execute(t.Context(), operation.Request{Name: name, Input: input})
		}
		if failure != nil {
			t.Fatalf("ASSERT_FR23_PUBLIC_PARITY_EXECUTION/%s: %v", name, failure)
		}
		if receipt, ok := got.CustodyReceipt.(*CustodyReceipt); ok && receipt.Authenticated {
			t.Fatalf("ASSERT_ORDINARY_PUBLIC_PARITY_HAS_NO_CUSTODY_PROMOTION/%s: %#v", name, got.CustodyReceipt)
		}
		return got.Artifact, runtime
	}
	cliV3, cliRuntime := run(SliceV3, typed)
	mcpV3, mcpRuntime := run(SliceV3, mcpRaw)
	if !bytes.Equal(cliV3, mcpV3) || cliRuntime.queries != 1 || mcpRuntime.queries != 1 {
		t.Fatalf("ASSERT_FR23_V3_CANONICAL_BYTES: equal=%v queries=%d/%d", bytes.Equal(cliV3, mcpV3), cliRuntime.queries, mcpRuntime.queries)
	}
	nativeTestOpen(t, store, cliV3)
	for _, input := range [][]byte{typed, mcpRaw} {
		runtime := &forbiddenRuntime{}
		if _, failure := NewExecutor(runtime).Execute(t.Context(), operation.Request{Name: Slice, Input: input}); failure == nil || failure.Code != operation.FailureNotImplemented || runtime.calls != 0 {
			t.Fatalf("ASSERT_RETIRED_V2_PARITY_REFUSED_BEFORE_RUNTIME: %v calls=%d", failure, runtime.calls)
		}
	}
}

type custodyRuntime struct {
	*v3ParityRuntime
	provenance   seedbinding.CustodyMode
	found        bool
	receipt      string
	receiptFound bool
}

func (r *custodyRuntime) SeedCustodyProvenance(string, uint64) (seedbinding.CustodyMode, bool) {
	return r.provenance, r.found
}
func (r *custodyRuntime) SeedCustodyReceipt(string, uint64) (string, bool) {
	return r.receipt, r.receiptFound
}

func TestManagedV5ProducerCustodyClosedMatrix(t *testing.T) {
	store := nativeTestStore(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	selector, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "v5-custody", Workspace: root, Profile: "fake", EnvironmentReference: "hermetic"})
	if err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(root, "a.go")}).String()
	manifest := Manifest{SchemaVersion: ManifestVersion, CoordinateConvention: "zero-based-session", Root: Target{ID: "root", Locator: lspLocator(uri)}, RequiredTargets: []Target{}, Expansion: Expansion{TopmostSiblings: true}}
	input, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.NativeRecordFormat})
	for _, tc := range []struct {
		name         string
		mode         seedbinding.CustodyMode
		found        bool
		receipt      string
		receiptFound bool
		wantClass    graph.SourceCustodyClass
		wantFailure  bool
		wantPromoted bool
	}{
		{name: "caller-local-ordinary-rejected", mode: seedbinding.CallerAssertedLocal, found: true, wantFailure: true},
		{name: "verified-host-ordinary-rejected", mode: seedbinding.VerifiedHost, found: true, receipt: "host-receipt:fixture:9007199254740993", receiptFound: true, wantFailure: true},
		{name: "lsp-supplied-no-promotion", mode: seedbinding.CustodyMode(graph.SourceCustodyLSPSuppliedUnauthenticated), found: true, wantFailure: true},
		{name: "retained-offline-no-promotion", mode: seedbinding.CustodyMode(graph.SourceCustodyRetainedByteConsistency), found: true, wantFailure: true},
		{name: "unknown-reject", mode: seedbinding.CustodyMode(graph.Unknown), found: true, wantFailure: true},
		{name: "missing-reject", found: false, wantFailure: true},
		{name: "verified-host-missing-receipt", mode: seedbinding.VerifiedHost, found: true, wantFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime := &custodyRuntime{v3ParityRuntime: &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}, provenance: tc.mode, found: tc.found, receipt: tc.receipt, receiptFound: tc.receiptFound}
			got, failure := NewExecutor(runtime).Execute(context.Background(), operation.Request{Name: SliceV3, ArtifactStore: store, Input: input})
			if tc.wantFailure {
				if failure == nil || failure.Code != "OUTPUT_VALIDATION_FAILED" {
					t.Fatalf("ASSERT_V5_PRODUCER_CUSTODY_REJECTS_WITHOUT_PROMOTION: mode=%q failure=%v", tc.mode, failure)
				}
				return
			}
			if failure != nil {
				t.Fatal(failure)
			}
			receipt, ok := got.CustodyReceipt.(*CustodyReceipt)
			if !ok || receipt.Authenticated != tc.wantPromoted || receipt.HostReceiptID != tc.receipt {
				t.Fatalf("ASSERT_V5_PRODUCER_CUSTODY_RECEIPT_AUTHORITY_CEILING: %#v", got.CustodyReceipt)
			}
			var envelope graphprovenance.EvidenceV5
			if err := json.Unmarshal(got.Artifact, &envelope); err != nil {
				t.Fatal(err)
			}
			native, _ := base64.StdEncoding.DecodeString(envelope.GraphV5)
			decoded, err := graph.DecodeNativeV3(native)
			if err != nil || len(decoded.SiblingCandidates) != 1 || decoded.SiblingCandidates[0].Custody.Class != tc.wantClass || decoded.SiblingCandidates[0].Custody.HostReceiptID != tc.receipt {
				t.Fatalf("ASSERT_V5_PRODUCER_CUSTODY_EXACT_EMBEDDED_BINDING: class=%q receipt=%q err=%v", decoded.SiblingCandidates[0].Custody.Class, decoded.SiblingCandidates[0].Custody.HostReceiptID, err)
			}
		})
	}
}

func TestTopmostSiblingsRejectsExplicitLegacyBeforeRuntime(t *testing.T) {
	manifest := Manifest{SchemaVersion: ManifestVersion, CoordinateConvention: "zero-based-session", Root: Target{ID: "root", Locator: lspLocator("file:///fixture/a.go")}, RequiredTargets: []Target{}, Expansion: Expansion{TopmostSiblings: true}}
	for _, version := range []string{graphprovenance.VersionV2, graphprovenance.VersionV3} {
		t.Run(version, func(t *testing.T) {
			runtime := &forbiddenRuntime{}
			input, _ := json.Marshal(Input{SessionID: "fixture", Generation: 1, SeedManifest: manifest, OutputVersion: version})
			_, failure := NewExecutor(runtime).Execute(context.Background(), operation.Request{Name: SliceV3, Input: input})
			if failure == nil || failure.Code != "OUTPUT_VERSION_INCOMPATIBLE" || runtime.calls != 0 {
				t.Fatalf("ASSERT_TOPMOST_REJECTS_EXPLICIT_LEGACY_BEFORE_RUNTIME: version=%q failure=%v calls=%d", version, failure, runtime.calls)
			}
		})
	}
	req, err := manifest.Request(SliceV3)
	if err != nil || req.TopmostSiblings {
		t.Fatalf("ASSERT_MANIFEST_REQUEST_PRESERVES_LEGACY_DEFAULT: topmost=%t err=%v", req.TopmostSiblings, err)
	}
}

func TestManagedV5ExplicitOutputAndNoDowngrade(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package fixture\n\nsiblingX\n\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	selector, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "v5", Workspace: root, Profile: "fake", EnvironmentReference: "hermetic"})
	if err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(root, "a.go")}).String()
	manifest := Manifest{SchemaVersion: ManifestVersion, CoordinateConvention: "zero-based-session", Root: Target{ID: "root", Locator: lspLocator(uri)}, RequiredTargets: []Target{}, Expansion: Expansion{TopmostSiblings: true}}
	storePath := t.TempDir()
	if err := os.Chmod(storePath, 0700); err != nil {
		t.Fatal(err)
	}
	storeRoot, err := publication.OpenRoot(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer storeRoot.Close()
	runtime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
	input, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.NativeRecordFormat})
	got, failure := executeTrustedV5(context.Background(), runtime, operation.Request{Name: SliceV3, Input: input, ArtifactStore: storeRoot})
	if failure != nil {
		t.Fatalf("ASSERT_MANAGED_V5_SUCCESS: %v", failure)
	}
	opened, err := graphprovenance.OpenNativeRecordBytes(t.Context(), storeRoot, got.Artifact, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatalf("ASSERT_MANAGED_NATIVE_VALID: %v", err)
	}
	if opened.Record.Seed != nil {
		t.Fatal("ordinary acquisition invented explicit seed authority")
	}
	decoded := opened.Views.Graph
	if err != nil || len(decoded.SiblingCandidates) == 0 {
		t.Fatalf("ASSERT_MANAGED_V5_NONEMPTY_EXACT_SIBLINGS: count=%d err=%v", len(decoded.SiblingCandidates), err)
	}
	sibling := decoded.SiblingCandidates[0]
	if sibling.Declaration == nil || sibling.Declaration.ID == sibling.Candidate.ID {
		t.Fatalf("ASSERT_MANAGED_V5_DISTINCT_DECLARATION_PREPARED_IDENTITY_SURVIVES_V3_CAPTURE: declaration=%v candidate=%q", sibling.Declaration, sibling.Candidate.ID)
	}
	if !slices.Contains(runtime.methods, "textDocument/documentSymbol") || !slices.Contains(runtime.methods, "textDocument/prepareCallHierarchy") {
		t.Fatalf("ASSERT_MANAGED_V5_SHARED_INVOKE_REQUESTS_OBSERVED: %v", runtime.methods)
	}
	publicationDir := t.TempDir()
	publicationRoot, err := publication.OpenRoot(publicationDir)
	if err != nil {
		t.Fatal(err)
	}
	defer publicationRoot.Close()
	groupedInput, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.NativeRecordFormat, GroupBy: "leiden", GroupOptions: &GroupOptions{Seed: 19, PageRankTopK: 2, HubTopK: 2}, OutputSelector: "graph.json"})
	groupedRuntime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
	grouped, groupedFailure := executeTrustedV5(context.Background(), groupedRuntime, operation.Request{Name: SliceV3, Input: groupedInput, PublicationRoot: publicationRoot, ArtifactStore: storeRoot})
	if groupedFailure != nil || !bytes.Contains(grouped.Artifact, []byte(programcpresentation.MixedVersion)) {
		t.Fatalf("ASSERT_GROUPED_SLICE_PRESENTATION_SUCCESS: failure=%v artifact=%s", groupedFailure, grouped.Artifact)
	}
	published, err := os.ReadFile(filepath.Join(publicationDir, "graph.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphprovenance.OpenNativeRecordBytes(t.Context(), storeRoot, published, graphprovenance.NativeRetentionLimits{}, nil); err != nil {
		t.Fatalf("ASSERT_GROUPED_SLICE_SEPARATE_EXACT_V5_PUBLICATION: %v", err)
	}
	assertSharedMixedGrouping(t, grouped.Artifact, published, 2, storeRoot)

	parityRuntime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
	parity, parityFailure := executeTrustedV5(context.Background(), parityRuntime, operation.Request{Name: SliceV3, Input: input, ArtifactStore: storeRoot})
	if parityFailure != nil || !bytes.Equal(got.Artifact, parity.Artifact) {
		t.Fatalf("ASSERT_MANAGED_V5_EXACT_ROUTE_BYTES_PARITY: failure=%v equal=%v", parityFailure, bytes.Equal(got.Artifact, parity.Artifact))
	}

	snapshotInput, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: v5sourcesnapshot.Version})
	snapshotRuntime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
	_, snapshotFailure := executeTrustedV5(context.Background(), snapshotRuntime, operation.Request{Name: SliceV3, Input: snapshotInput})
	if snapshotFailure == nil || snapshotFailure.Code != "OUTPUT_VERSION_INCOMPATIBLE" {
		t.Fatalf("ASSERT_MIXED_OLD_V1_REFUSED: %v", snapshotFailure)
	}
	oldInput, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.VersionV5})
	oldRuntime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
	if _, f := executeTrustedV5(t.Context(), oldRuntime, operation.Request{Name: SliceV3, Input: oldInput, ArtifactStore: storeRoot}); f == nil || len(oldRuntime.methods) != 0 {
		t.Fatal("old mixed output not refused before provider", f)
	}
	referenceInput, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: retainedmanifest.VersionV2})
	reference, failure := executeTrustedV5(context.Background(), &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}, operation.Request{Name: SliceV3, Input: referenceInput, ArtifactStore: storeRoot})
	if failure != nil {
		t.Fatalf("ASSERT_MANAGED_MIXED_REFERENCE_SUCCESS: %v", failure)
	}
	metadata, _, err := retainedmanifest.AdmitNativeReference(t.Context(), storeRoot, reference.Artifact, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := publication.ReadObjectExactContext(t.Context(), storeRoot, graphprovenance.NativeRecordPrefix, metadata.Parent.Object)
	if err != nil || metadata.Generation != 9007199254740993 || !bytes.Equal(parent, got.Artifact) {
		t.Fatalf("ASSERT_EXACT_REFERENCE_PARENT_AND_GENERATION: %v", err)
	}
	referenceAgain, failure := executeTrustedV5(context.Background(), &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}, operation.Request{Name: SliceV3, Input: referenceInput, ArtifactStore: storeRoot})
	if failure != nil || !bytes.Equal(reference.Artifact, referenceAgain.Artifact) {
		t.Fatalf("ASSERT_REFERENCE_DETERMINISM: %v", failure)
	}
	// Build the historical offline control from a deterministic in-memory client,
	// not from a retired managed producer. Keep all snapshot/inspection assertions.
	classicRequest, err := manifest.Request(IncomingV3)
	if err != nil {
		t.Fatal(err)
	}
	classicRequest.TopmostSiblings = manifest.Expansion.TopmostSiblings
	classicRequest.Context = acquisition.AcquisitionContext{ID: "offline-classic-fixture", SessionID: "fixture", Generation: 9007199254740993, PositionEncoding: "utf-16"}
	classicAcquisition, err := acquisition.Acquire(t.Context(), sessionclient.New(&v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}), classicRequest)
	if err != nil {
		t.Fatal(err)
	}
	classicCarrierRaw, err := graphprovenance.CaptureV2(t.Context(), classicAcquisition, root)
	if err != nil {
		t.Fatal(err)
	}
	var classicCarrier graphprovenance.EvidenceV2
	if err := json.Unmarshal(classicCarrierRaw, &classicCarrier); err != nil {
		t.Fatal(err)
	}
	classicNative, err := graphprovenance.ProjectGraphV5(classicAcquisition, root, graphprovenance.V5Enrichment{ServerCommand: "controlled-v3-parity-runtime", Custody: &graphprovenance.V5CustodyAssertion{Provenance: seedbinding.CallerAssertedLocal}})
	if err != nil {
		t.Fatal(err)
	}
	classicRaw, err := graphprovenance.CaptureV5(classicNative, "fixture", 9007199254740993, manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable, Records: []manageddiagnostic.Record{}}, &classicCarrier)
	if err != nil {
		t.Fatal(err)
	}
	var classicEnvelope graphprovenance.EvidenceV5
	if err := json.Unmarshal(classicRaw, &classicEnvelope); err != nil {
		t.Fatal(err)
	}
	classicGraphBytes, err := base64.StdEncoding.DecodeString(classicEnvelope.GraphV5)
	if err != nil {
		t.Fatal(err)
	}
	classicGraph, err := graph.DecodeNativeV3(classicGraphBytes)
	if err != nil || len(classicGraph.SiblingCandidates) != 1 {
		t.Fatal("classic sibling fixture", err)
	}
	sibling = classicGraph.SiblingCandidates[0]
	legacyRaw, err := v5sourcesnapshot.Build(classicRaw, root, "utf-16")
	if err != nil {
		t.Fatal(err)
	}
	snapshotResult := operation.Result{Artifact: legacyRaw}
	if _, err := v5sourcesnapshot.Validate(snapshotResult.Artifact); err != nil {
		t.Fatalf("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_VALID: %v", err)
	}
	for _, mutation := range []struct {
		name  string
		apply func(map[string]any)
	}{
		{"v5-parent-digest", func(doc map[string]any) { doc["graph_v5_digest"] = "sha256:" + strings.Repeat("0", 64) }},
		{"receipt-content", func(doc map[string]any) { doc["receipts"].([]any)[0].(map[string]any)["content"] = "bXV0YXRlZA==" }},
		{"receipt-digest", func(doc map[string]any) {
			doc["receipts"].([]any)[0].(map[string]any)["content_digest"] = "sha256:" + strings.Repeat("0", 64)
		}},
		{"receipt-id", func(doc map[string]any) {
			doc["receipts"].([]any)[0].(map[string]any)["id"] = "sha256:" + strings.Repeat("0", 64)
		}},
		{"missing-receipt", func(doc map[string]any) { doc["receipts"] = []any{} }},
		{"duplicate-receipt", func(doc map[string]any) {
			doc["receipts"] = append(doc["receipts"].([]any), doc["receipts"].([]any)[0])
		}},
		{"binding-source-digest", func(doc map[string]any) {
			doc["bindings"].([]any)[0].(map[string]any)["source_digest"] = "sha256:" + strings.Repeat("0", 64)
		}},
		{"binding-receipt-id", func(doc map[string]any) {
			doc["bindings"].([]any)[0].(map[string]any)["receipt_ids"] = []any{"sha256:" + strings.Repeat("0", 64)}
		}},
		{"binding-identity", func(doc map[string]any) { doc["bindings"].([]any)[0].(map[string]any)["node_id"] = "wrong" }},
	} {
		t.Run("source-snapshot-rejects-"+mutation.name, func(t *testing.T) {
			var doc map[string]any
			if err := json.Unmarshal(snapshotResult.Artifact, &doc); err != nil {
				t.Fatal(err)
			}
			mutation.apply(doc)
			bad, _ := json.Marshal(doc)
			if _, err := v5sourcesnapshot.Validate(bad); err == nil {
				t.Fatal("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_MUTATION_REJECTED")
			}
		})
	}
	if _, err := v5sourcesnapshot.Validate(append(append([]byte{}, snapshotResult.Artifact...), []byte(`{}`)...)); err == nil {
		t.Fatal("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_TRAILING_JSON_REJECTED")
	}
	duplicate := bytes.Replace(snapshotResult.Artifact, []byte(`{"schema_version":`), []byte(`{"schema_version":"duplicate","schema_version":`), 1)
	if _, err := v5sourcesnapshot.Validate(duplicate); err == nil {
		t.Fatal("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_DUPLICATE_JSON_REJECTED")
	}
	var snapshot v5sourcesnapshot.Artifact
	if err := json.Unmarshal(snapshotResult.Artifact, &snapshot); err != nil || len(snapshot.Bindings) != 6 {
		t.Fatalf("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_SIX_EXACT_ENDPOINT_RANGES: bindings=%d err=%v", len(snapshot.Bindings), err)
	}
	for _, binding := range snapshot.Bindings {
		if binding.Status != "RETAINED_BYTES" || len(binding.ReceiptIDs) != 1 {
			t.Fatalf("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_RETAINED_BYTES: %+v", binding)
		}
	}
	replayBytes, replayFailure := v5sourcesnapshot.Build(classicRaw, root, "utf-16")
	if replayFailure != nil || !bytes.Equal(snapshotResult.Artifact, replayBytes) {
		t.Fatalf("ASSERT_LEGACY_SNAPSHOT_DETERMINISM: %v", replayFailure)
	}
	inspect := hydratedinspection.DefaultRequest()
	inspect.Input = string(snapshotResult.Artifact)
	inspect.SiblingRelationIDs = []string{sibling.RelationID}
	inspect.IncludeBodies = true
	view, err := hydratedinspection.Inspect(inspect)
	if err != nil {
		t.Fatalf("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_HYDRATES: %v", err)
	}
	if len(view.Manifest.Origins) != 1 || view.Manifest.Origins[0].Kind != "SIBLING_RELATION" || len(view.Manifest.Origins[0].Sites) != 6 {
		t.Fatalf("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_SIX_HYDRATED_SITES: %+v", view.Manifest.Origins)
	}
	seenNode := map[string]bool{}
	for _, site := range view.Manifest.Origins[0].Sites {
		if site.Status != "MAPPED" || site.RelationID != sibling.RelationID || len(site.SourceIDs) == 0 || len(site.OriginIDs) == 0 {
			t.Fatalf("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_EXACT_SITE: %+v", site)
		}
		seenNode[site.NodeID] = true
	}
	if len(seenNode) != 3 {
		t.Fatalf("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_DISTINCT_IDENTITIES: %v", seenNode)
	}

	sourcePath := filepath.Join(root, "a.go")
	originalSource, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(sourcePath); err != nil {
		t.Fatal(err)
	}
	if _, err := v5sourcesnapshot.Build(snapshot.GraphV5Bytes, root, snapshot.PositionEncoding); err == nil {
		t.Fatal("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_MISSING_SOURCE_REJECTED")
	}
	if err := os.Mkdir(sourcePath, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := v5sourcesnapshot.Build(snapshot.GraphV5Bytes, root, snapshot.PositionEncoding); err == nil {
		t.Fatal("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_NONREGULAR_SOURCE_REJECTED")
	}
	if err := os.Remove(sourcePath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sourcePath, originalSource, 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := v5sourcesnapshot.Build(snapshot.GraphV5Bytes, root, snapshot.PositionEncoding); err == nil {
		t.Fatal("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_UNREADABLE_SOURCE_REJECTED")
	}
	if err := os.Chmod(sourcePath, 0o600); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "inside")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := v5sourcesnapshot.Build(snapshot.GraphV5Bytes, inside, snapshot.PositionEncoding); err == nil {
		t.Fatal("ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_OUTSIDE_WORKSPACE_REJECTED")
	}

	manifest.Expansion.TopmostSiblings = false
	optional, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.NativeRecordFormat})
	optionalRuntime := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
	if _, failure := executeTrustedV5(context.Background(), optionalRuntime, operation.Request{Name: SliceV3, Input: optional, ArtifactStore: storeRoot}); failure != nil {
		t.Fatalf("ASSERT_MANAGED_V5_OPTIONAL_SIBLING_EXPANSION_ACCEPTED: failure=%v", failure)
	}
}

func lspLocator(uri string) acquisition.Locator {
	zero := uint32(0)
	return acquisition.Locator{URI: uri, Line: &zero, Character: &zero, LanguageID: "go"}
}

func TestManifestDefaultsAndBounds(t *testing.T) {
	m, err := DecodeManifest([]byte(validManifest), Slice)
	if err != nil {
		t.Fatal(err)
	}
	r, err := m.Request(Slice)
	if err != nil || r.Root.DownDepth != 2 || r.Root.UpDepth != 2 || r.Limits.MaxRequests != nil {
		t.Fatal("ASSERT_EXPLICIT_DEFAULTS")
	}
	zero := 0
	m.Root.DownDepth = &zero
	m.Root.UpDepth = &zero
	m.Limits.MaxNodes = &zero
	m.Limits.MaxRequests = &zero
	m.Limits.MaxEvidenceBytes = &zero
	m.Limits.MaxPathWork = &zero
	r, err = m.Request(Incoming)
	if err != nil || r.Root.DownDepth != 0 || r.Root.UpDepth != 0 || (r.Limits.MaxRequests == nil || *r.Limits.MaxRequests != 0) || r.Limits.MaxNodes != 0 || r.Limits.MaxPathWork != 0 || r.Limits.MaxEvidenceBytes != 0 {
		t.Fatal("ASSERT_ZERO_NOT_DEFAULT")
	}
	for i := 0; i < 63; i++ {
		target := m.Root
		target.ID = fmt.Sprintf("target-%d", i)
		m.RequiredTargets = append(m.RequiredTargets, target)
	}
	if _, err := m.Request(Slice); err != nil {
		t.Fatal("ASSERT_64_TOTAL_ACCEPTED", err)
	}
	m.RequiredTargets = append(m.RequiredTargets, m.RequiredTargets[0])
	if _, err := m.Request(Slice); err == nil {
		t.Fatal("ASSERT_65_TOTAL_REJECTED")
	}
	m.RequiredTargets = m.RequiredTargets[:63]
	m.RequiredTargets[1].ID = m.RequiredTargets[0].ID
	if _, err := m.Request(Slice); err == nil {
		t.Fatal("ASSERT_DUPLICATE_IDS_REJECTED")
	}
}
