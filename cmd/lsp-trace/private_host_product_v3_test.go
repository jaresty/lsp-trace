//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/censusacquisition"
	pilot "lsp-trace/internal/censuslineagepilot"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	prep "lsp-trace/internal/privatedescribeprep"
	product "lsp-trace/internal/privatehostproductv3"
)

// Own controlled stdio producer, never gopls or an external application. This
// supplies native documentSymbol/CALLS responses for exact own bodies.
func TestHostProductCLIOwnedServer(t *testing.T) { serveHostProductOwned(t, 20) }

func serveHostProductOwned(t *testing.T, count int) {
	if os.Getenv("LSP_HOST_PRODUCT_OWNED_SERVER") != "1" {
		t.Skip("controlled stdio child only")
	}
	rd := lspwire.NewReader(os.Stdin, lspwire.DefaultLimits())
	wr := lspwire.NewWriter(os.Stdout, lspwire.DefaultLimits())
	for {
		m, e := rd.Read()
		if e != nil {
			os.Exit(1)
		}
		if m.Method == "exit" {
			os.Exit(0)
		}
		if m.Method == "initialized" || strings.HasPrefix(m.Method, "textDocument/did") {
			continue
		}
		var result any = []any{}
		switch m.Method {
		case "initialize":
			result = map[string]any{"capabilities": map[string]any{"positionEncoding": "utf-16", "documentSymbolProvider": true, "callHierarchyProvider": true}}
		case "shutdown":
			result = nil
		case "textDocument/documentSymbol":
			symbols := []lsp.DocumentSymbol{}
			for i := 0; i < count; i++ {
				line := uint32(2 + i)
				symbols = append(symbols, lsp.DocumentSymbol{Name: fmt.Sprintf("Owned%02d", i), Kind: 12, Range: lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: 17}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: line, Character: 5}, End: lsp.Position{Line: line, Character: 12}}})
			}
			result = symbols
		case "textDocument/prepareCallHierarchy":
			var p lsp.PrepareCallHierarchyParams
			if json.Unmarshal(m.Params, &p) != nil {
				os.Exit(2)
			}
			result = []lsp.CallHierarchyItem{{Name: fmt.Sprintf("Owned%02d", p.Position.Line-2), Kind: 12, URI: p.TextDocument.URI, Range: lsp.Range{Start: lsp.Position{Line: p.Position.Line}, End: lsp.Position{Line: p.Position.Line, Character: 17}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: p.Position.Line, Character: 5}, End: lsp.Position{Line: p.Position.Line, Character: 12}}}}
		}
		raw, _ := json.Marshal(result)
		if wr.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: raw}) != nil {
			os.Exit(3)
		}
	}
}
func TestHostProductServerPinV3(t *testing.T) {
	r, _, root := hostProductCLIRequestFixture(t)
	regular := filepath.Join(root, "regular")
	link := filepath.Join(root, "link")
	if err := os.WriteFile(regular, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(regular, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, pinned string
		accept             bool
	}{
		{"matching", regular, "fixture", true},
		{"mismatch", regular, "different", false},
		{"matching-symlink", link, "fixture", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i, arg := range r.CensusArguments {
				if arg == "--server" {
					r.CensusArguments[i+1] = tc.path
					break
				}
			}
			r.ServerSHA256 = pilot.Digest([]byte(tc.pinned))
			err := hostProductServerPinV3(r)
			if (err == nil) != tc.accept {
				t.Fatalf("pin acceptance: want %t, got error %v", tc.accept, err)
			}
		})
	}
}

func hostProductCLIRequestFixture(t *testing.T) (hostProductRequestV3, string, string) {
	t.Helper()
	return hostProductRequestFixtureN(t, 20, "TestHostProductCLIOwnedServer")
}

func hostProductRequestFixtureN(t *testing.T, count int, serverTest string) (hostProductRequestV3, string, string) {
	t.Helper()
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	os.Chmod(base, 0700)
	source, pub := filepath.Join(base, "source"), filepath.Join(base, "publication")
	os.Mkdir(source, 0700)
	os.Mkdir(pub, 0700)
	var body strings.Builder
	body.WriteString("package owned\n\n")
	for i := 0; i < count; i++ {
		fmt.Fprintf(&body, "func Owned%02d() {}\n", i)
	}
	if os.WriteFile(filepath.Join(source, "owned.go"), []byte(body.String()), 0600) != nil {
		t.Fatal("source")
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	server, e := os.ReadFile(exe)
	if e != nil {
		t.Fatal(e)
	}
	policy := pilot.ScopeEffectivePolicyPrivateV2{MaxNominationFiles: 1, MaxContextFiles: 1, MaxMembers: 3, FileBytes: 1 << 20, TotalBytes: 2 << 20, MaxPathDepth: 32, Discovery: censusacquisition.DiscoveryLimits{MaxFiles: 1, MaxSymbols: 256, MaxDepth: 64, MaxStringBytes: 1 << 20}, MaxTargets: 63, Planning: censusacquisition.PlanningConfig{DownDepth: 1, UpDepth: 1, MaxBatchTargets: 1}, MaxNodes: 128, MaxRequests: 256, MaxEvidenceBytes: 4 << 20, MaxPathWork: 100000, TimeoutMS: 30000, RequestTimeoutMS: 5000, MaxResponseBytes: 2 << 20, MaxMessages: 64}
	preparation := prep.Limits{MaxTargets: 64, MaxPartBytes: 2 << 20, MaxTotalBytes: 8 << 20, MaxParts: 256, MaxSourceBytes: 2 << 20}
	grant := pilot.PageCostPrivateV3{LogicalBytes: 1 << 40, ReadHashBytes: 1 << 40, WriteBytes: 1 << 34, Work: 1 << 32}
	c := product.Config{Profile: product.Profile, Application: pilot.Digest([]byte("actual-controlled-cli-twenty")), Store: filepath.Join(base, "application"), Requested: count, Exchange: grant, Preparation: preparation, Seeds: []uint64{3, 7}, MaxCalls: 40, MaxRequestBytes: 1 << 20, MaxResponseBytes: 64 << 10, MaxTotalBytes: 8 << 20, AllowanceRevision: 1}
	r := hostProductRequestV3{Schema: "private-existing-host-request.v3.1", Configuration: c, CensusArguments: []string{"--workspace", source, "--server", exe, "--server-arg", "-test.run=^" + serverTest + "$", "--publication-root", pub, "--source", ".", "--include", "*.go", "--batch-targets", "1", "--max-nodes", "128", "--down-depth", "1", "--up-depth", "1", "--timeout", "30s", "--request-timeout", "5s", "--machine", "--private-enumeration-projection"}, Policy: policy, RevisionAssertion: strings.Repeat("a", 40), AuxiliaryRoot: filepath.Join(base, "auxiliary"), ServerSHA256: pilot.Digest(server), ApplicationAllowance: grant, BootstrapAllowance: grant, PayloadBytes: 64 << 10, ComputationUnitBytes: 1 << 20, OperationTimeoutMS: 240000, ExchangeTimeoutMS: 10000, FileDenominator: 1}
	f, e := hostProductPreviewV3(context.Background(), r)
	if e != nil {
		t.Fatal("preview", e)
	}
	r.Configuration.ScopeSHA256 = pilot.Digest(f.ManifestBytes())
	r.Configuration.ProducerConfigSHA256 = hostProductProducerDigestV3(r)
	r.Configuration.RolePromptSHA256 = [2]string{product.PromptDigest("interpreter"), product.PromptDigest("reviewer")}
	r.Configuration.ApprovalSHA256 = product.ConfigDigest(r.Configuration)
	r.RuntimeGrantSHA256 = hostProductRequestDigestV3(r)
	path := filepath.Join(base, "request.json")
	raw, _ := json.Marshal(r)
	if os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("request")
	}
	return r, path, base
}
