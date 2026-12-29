package lsp

import (
	"context"
	"fmt"
	"testing"
)

func TestCaptureExact(t *testing.T) {
	raws := []string{
		`{ "capabilities":{}, "Capabilities":"opaque-extension" }`,
		`{ "Capabilities":"opaque-extension", "capabilities":{} }`,
		`{"capabilities":{"definitionProvider":false,"DefinitionProvider":true,"referencesProvider":false,"ReferencesProvider":true,"callHierarchyProvider":false,"CallHierarchyProvider":true,"documentSymbolProvider":false,"DocumentSymbolProvider":true,"positionEncoding":"utf-16","PositionEncoding":"utf-8","typeHierarchyProvider":false,"TypeHierarchyProvider":true,"workspaceSymbolProvider":false,"WorkspaceSymbolProvider":true}}`,
		`{"capabilities":{"TypeHierarchyProvider":true,"typeHierarchyProvider":false,"WorkspaceSymbolProvider":true,"workspaceSymbolProvider":false,"PositionEncoding":"utf-8","positionEncoding":"utf-16","DocumentSymbolProvider":true,"documentSymbolProvider":false,"CallHierarchyProvider":true,"callHierarchyProvider":false,"ReferencesProvider":true,"referencesProvider":false,"DefinitionProvider":true,"definitionProvider":false}}`,
	}
	for i, raw := range raws {
		for _, guard := range []string{"success", "notification", "notification-receipt", "bytes", "definition", "references", "calls", "symbols", "type-hierarchy", "workspace-symbols", "encoding"} {
			t.Run(fmt.Sprintf("case-%d/%s", i, guard), func(t *testing.T) {
				w := &captureInitWriter{result: raw}
				c := captureInitClient(t, w)
				o, err := c.InitializeObserved(context.Background(), "file:///scope")
				switch guard {
				case "success":
					if err != nil {
						t.Fatal("P1.C.success: legal initialization refused:", err)
					}
				case "notification":
					if !w.notified {
						t.Fatal("P1.C.notification: initialized not sent")
					}
				case "notification-receipt":
					if !o.NotificationAttempted {
						t.Fatal("P1.C.notification-receipt: initialized observation missing")
					}
				case "bytes":
					if string(o.Result) != raw {
						t.Fatal("P2.C.bytes: original initialize token changed")
					}
				case "definition":
					want := ""
					if i >= 2 {
						want = "false"
					}
					if string(c.InitializeResult.Capabilities.DefinitionProvider) != want {
						t.Fatal("P1.C.definition: case extension changed support")
					}
				case "references":
					want := ""
					if i >= 2 {
						want = "false"
					}
					if string(c.InitializeResult.Capabilities.ReferencesProvider) != want {
						t.Fatal("P1.C.references: case extension changed support")
					}
				case "calls":
					if c.SupportsCallHierarchy() {
						t.Fatal("P1.C.calls: case extension changed support")
					}
				case "symbols":
					if c.SupportsDocumentSymbols() {
						t.Fatal("P1.C.symbols: case extension changed support")
					}
				case "type-hierarchy":
					want := ""
					if i >= 2 {
						want = "false"
					}
					if string(c.InitializeResult.Capabilities.TypeHierarchyProvider) != want {
						t.Fatal("P1.C.type-hierarchy: case extension changed support")
					}
				case "workspace-symbols":
					want := ""
					if i >= 2 {
						want = "false"
					}
					if string(c.InitializeResult.Capabilities.WorkspaceSymbolProvider) != want {
						t.Fatal("P1.C.workspace-symbols: case extension changed support")
					}
				case "encoding":
					want := ""
					if i >= 2 {
						want = `"utf-16"`
					}
					if string(c.InitializeResult.Capabilities.PositionEncoding) != want {
						t.Fatal("P1.C.encoding: case extension changed encoding")
					}
				}
			})
		}
	}
}
