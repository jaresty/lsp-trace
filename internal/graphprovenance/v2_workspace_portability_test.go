package graphprovenance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
)

// Generates actual, independently validated synthetic acquisition evidence. Fixed
// URI cases are offline identities; this helper never opens those source paths.
func workspaceAcquisitionV2(t *testing.T, workspace string, privateV2 bool) (acquisition.Result, []string) {
	t.Helper()
	uris := make([]string, 6)
	for i := range uris {
		uris[i] = strings.TrimSuffix(workspace, "/") + "/" + string(rune('a'+i)) + ".go"
	}
	zero := uint32(0)
	target := acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: uris[0], Line: &zero, Character: &zero}, UpDepth: 1}
	req := acquisition.Request{RootTraversalPolicy: acquisition.CensusFrontiersV1, CompletionPolicy: acquisition.CensusEvidenceV1, Mode: acquisition.Incoming, Context: acquisition.AcquisitionContext{ID: "workspace-fixture", SessionID: "workspace-fixture", Generation: 1, PositionEncoding: "utf-16"}, Root: target, Limits: acquisition.Limits{MaxNodes: 64, MaxRequests: new(64), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
	for i := 1; i < 4; i++ {
		extra := target
		extra.ID, extra.Locator.URI = fmt.Sprintf("nomination-%d", i), uris[i]
		req.RequiredTargets = append(req.RequiredTargets, extra)
	}
	if privateV2 {
		d, err := acquisition.NewFrozenQueryDeclarationPrivateV2(uris)
		if err != nil {
			t.Fatal(err)
		}
		req, err = req.WithFrozenQueryDeclarationPrivateV2(d)
		if err != nil {
			t.Fatal(err)
		}
	}
	item := func(uri string) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: "Fixture", Kind: 12, URI: uri, Range: lsp.Range{End: lsp.Position{Character: 1}}, SelectionRange: lsp.Range{End: lsp.Position{Character: 1}}}
	}
	client := acquisition.NewWireClient(func(_ context.Context, w acquisition.WireRequest) (json.RawMessage, error) {
		if w.Method == "textDocument/prepareCallHierarchy" {
			var params lsp.PrepareCallHierarchyParams
			if err := json.Unmarshal(w.Params, &params); err != nil {
				return nil, err
			}
			return json.Marshal([]lsp.CallHierarchyItem{item(params.TextDocument.URI)})
		}
		return json.Marshal([]lsp.CallHierarchyIncomingCall{{From: item(uris[4]), FromRanges: []lsp.Range{}}, {From: item(uris[5]), FromRanges: []lsp.Range{}}})
	})
	r, err := acquisition.Acquire(context.Background(), client, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := acquisition.ValidateResult(r); err != nil {
		t.Fatal("independent acquisition validity", err)
	}
	return r, uris
}

// Constructs a complete synthetic offline envelope from the acquired result and
// the real census, supply, receipt and binding builders, not a validator bypass.
func workspaceEvidenceV2(t *testing.T, workspace, kind string) (EvidenceV2, *sourceProfilePrivate) {
	t.Helper()
	r, uris := workspaceAcquisitionV2(t, workspace, kind == "private-v2")
	raw, err := json.Marshal(r.Graph)
	if err != nil {
		t.Fatal(err)
	}
	r.Graph, err = graph.DecodeNativeV3(raw)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("package p\n")
	p := SourcePolicyPrivateV1{SchemaVersion: VersionSourcePolicyPrivateV1, WorkspaceURI: workspace, SessionID: r.Request.Context.SessionID, Generation: r.Request.Context.Generation}
	q := SourcePolicyPrivateV2{SchemaVersion: VersionSourcePolicyPrivateV2, WorkspaceURI: workspace, SessionID: p.SessionID, Generation: p.Generation}
	for i, uri := range uris {
		role := "CONTEXT_ONLY"
		if i < 4 {
			role = "NOMINATION"
		}
		p.Members = append(p.Members, SourceMemberPrivateV1{uri, sourceHashPrivateV1(body), role})
		q.Members = append(q.Members, SourceMemberPrivateV2{uri, sourceHashPrivateV1(body), role})
	}
	var profile *sourceProfilePrivate
	switch kind {
	case "private-v1":
		profile, err = sourceProfileV1Private(p)
	case "private-v2":
		profile, err = sourceProfileV2Private(q)
	}
	if err != nil {
		t.Fatal(err)
	}
	e := EvidenceV2{SchemaVersion: VersionV2, Policy: PolicyV2, GraphBytes: raw, GraphDigest: digest(VersionV2+":graph", raw), WorkspaceURI: workspace, AnalyzedVersion: Unverified, DependencyCompleteness: "UNKNOWN_INCOMPLETE", Acquisition: r, Captures: []Receipt{}}
	if profile != nil {
		e.SchemaVersion, e.Policy = profile.version, profile.policy
	}
	e.Bindings, err = CensusV2(r)
	if err != nil {
		t.Fatal(err)
	}
	e.Supplies, err = suppliesV2(r, workspace)
	if err != nil {
		t.Fatal(err)
	}
	for _, uri := range sourceURIsV2(e.Bindings) {
		name, status := RelativeURI(workspace, uri)
		if status != "" {
			t.Fatal("fixture containment", uri, status)
		}
		e.Captures = append(e.Captures, receiptV2(uri, name, PostTraversal, "READABLE", body, nil))
		e.CaptureBudget.Attempts++
		e.CaptureBudget.ChargedBytes += len(body)
	}
	e.CaptureBudget.RootStatus = "OPENED" // Synthetic observation metadata, not a live open.
	if err := bindV2(&e); err != nil {
		t.Fatal(err)
	}
	if len(e.Captures) != 6 {
		t.Fatal("fixture must exercise every member", len(e.Captures))
	}
	// Also exercise complete public/private wire validators with all independent
	// acquisition, policy, graph, supply, census, receipt and binding checks active.
	switch kind {
	case "public":
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ValidateFor(raw, Family, "v2"); err != nil {
			t.Fatal("public wire fixture", err)
		}
	case "private-v1":
		wrapped := SourceWithholdingPrivateV1{SchemaVersion: VersionSourceWithholdingPrivateV1, Policy: p, Evidence: e, SourceCompleteness: "UNKNOWN", Partial: true}
		raw, err := json.Marshal(wrapped)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ParseSourceWithholdingPrivateV1(raw); err != nil {
			t.Fatal("private V1 wire fixture", err)
		}
	case "private-v2":
		wrapped := SourceWithholdingPrivateV2{SchemaVersion: VersionSourceWithholdingPrivateV2, Policy: q, Evidence: e, SourceCompleteness: "UNKNOWN", Partial: true, FrozenQueryScope: true}
		raw, err := json.Marshal(wrapped)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ParseSourceWithholdingPrivateV2(raw); err != nil {
			t.Fatal("private V2 wire fixture", err)
		}
	}
	return e, profile
}

func TestV2WorkspacePortableValidation(t *testing.T) {
	for _, workspace := range []string{"file:///workspace", "file:///C:/Workspace", "file:///c:/"} {
		for _, kind := range []string{"public", "private-v1", "private-v2"} {
			t.Run(kind+"/"+workspace, func(t *testing.T) {
				e, profile := workspaceEvidenceV2(t, workspace, kind)
				validate := func(e EvidenceV2) error {
					if profile == nil {
						return ValidateV2(e)
					}
					return validateV2ProfilePrivate(e, profile)
				}
				graphBytes := append([]byte(nil), e.GraphBytes...)
				graphDigest := e.GraphDigest
				receipts, _ := json.Marshal(e.Captures)
				if err := validate(e); err != nil {
					t.Fatal("canonical lexical workspace", err)
				}
				afterReceipts, _ := json.Marshal(e.Captures)
				if e.WorkspaceURI != workspace || e.GraphDigest != graphDigest || !bytes.Equal(e.GraphBytes, graphBytes) || !bytes.Equal(receipts, afterReceipts) {
					t.Fatal("validation rewrote retained identity")
				}
				for _, uri := range []string{"file://host/workspace", "file://localhost/workspace", "file:workspace", "file:////server/share", "file:///workspace?x", "file:///workspace?", "file:///workspace#fragment", "file:///workspace#", "file:///workspace/../other", "file:///workspace/", "file:///C:relative", "file:///a%2Fb", "file:///a%00b", "file:///a%5Cb", "file:///a%FFb", "relative"} {
					bad := e
					bad.WorkspaceURI = uri
					if err := validate(bad); err == nil || err.Error() != "V2 invalid host workspace" {
						t.Fatalf("workspace grammar %q: %v", uri, err)
					}
				}
				for name, mutate := range map[string]func(*EvidenceV2){
					"graph-bytes":    func(b *EvidenceV2) { b.GraphBytes = []byte(`{}`) },
					"graph-digest":   func(b *EvidenceV2) { b.GraphDigest = "wrong" },
					"capture-budget": func(b *EvidenceV2) { b.CaptureBudget.Attempts++ },
					"census-binding": func(b *EvidenceV2) { b.Bindings = nil },
					"supply":         func(b *EvidenceV2) { b.Supplies = append([]SupplyReceiptV2{{RequestID: "invented"}}, b.Supplies...) },
					"capture":        func(b *EvidenceV2) { b.Captures = nil },
				} {
					bad := e
					mutate(&bad)
					if err := validate(bad); err == nil {
						t.Fatal("independent evidence check bypassed", name)
					}
				}
			})
		}
	}
}

func TestV2WorkspaceNativeCapture(t *testing.T) {
	base := sourceReaderWorkspacePrivateV1(t)
	workspace := filepath.Join(base, "native # percent% ü")
	if err := os.Mkdir(workspace, 0755); err != nil {
		t.Fatal(err)
	}
	uri := fileuri.FromPath(workspace)
	r, _ := workspaceAcquisitionV2(t, uri, false)
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go"} {
		sourceReaderWritePrivateV1(t, filepath.Join(workspace, name), []byte("package p\n"))
	}
	first, err := CaptureV2(context.Background(), r, workspace)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CaptureV2(context.Background(), r, workspace)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("stable native capture", err)
	}
	var e EvidenceV2
	if err := json.Unmarshal(first, &e); err != nil {
		t.Fatal(err)
	}
	if e.WorkspaceURI != uri {
		t.Fatal("native encoder identity", e.WorkspaceURI, uri)
	}
	if err := ValidateV2(e); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateFor(first, Family, "v2"); err != nil {
		t.Fatal(err)
	}
	if len(e.Captures) != 6 || e.CaptureBudget.Attempts != 6 || e.CaptureBudget.ChargedBytes != 60 {
		t.Fatal("capture accounting", e.CaptureBudget)
	}
	for _, row := range e.Captures {
		if row.Status != "READABLE" || string(row.Content) != "package p\n" {
			t.Fatal("native source read", row.URI, row.Status)
		}
	}
	for _, bad := range []string{"", ".", "relative", workspace + string(filepath.Separator) + "."} {
		if out, err := CaptureV2(context.Background(), r, bad); err == nil || out != nil {
			t.Fatal("native gate weakened", bad, err)
		}
	}
	if out, err := CaptureV2(nil, r, workspace); err == nil || out != nil {
		t.Fatal("context gate weakened", err)
	}
}
