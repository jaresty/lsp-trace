package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Scan current executable Go sources, including files excluded by build tags. Historical
// artifacts and tests are not runtime entry points. This prevents retaining the
// retired owner behind a compatibility adapter or a special build tag.
func TestPrivateDiscoveryOwnerRetired(t *testing.T) {
	banned := map[string]bool{
		"RunPrivateDiscovery": true, "PrivateDiscoveryConstruction": true,
		"PrivateDiscoverySession": true, "privateDiscoveryWindow": true,
		"privateDiscoveryFrom": true, "privateDiscoveryBase": true,
		"ControlledInventoryPipeFixture": true, "controlledInventoryProtocol": true,
		"censusPrivateDiscoverySupplier": true, "AcquireFolderMixed": true,
		"FolderLocationProbePrivate": true, "privateDiscoveryChild": true,
		"privateDiscoveryGrantedChild": true, "PrivateDiscoveryOwnedMethods": true,
		"PrivateDiscoveryRefusal": true, "PrivateDiscoveryResponseSummary": true,
		"PrivateDiscoveryResponses": true, "PrivateRetainedDirectionalOriginalV3": true,
		"ObservePartitionQuotes": true,
	}
	for _, dir := range []string{".", "../../sessionruntime", "../../internal/acquisition/sessionclient", "../../internal/censusresult"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && banned[id.Name] {
					t.Errorf("RETIRED_OWNER: %s in %s", id.Name, path)
				}
				return true
			})
		}
	}
	for _, path := range []string{"../../sessionruntime/private_discovery_window.go", "../../sessionruntime/controlled_inventory_pipe_fixture.go"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("RETIRED_OWNER: executable owner file remains: %s", path)
		}
	}
	if !t.Failed() {
		t.Log("RETIRED_OWNER: PASS")
	}
}
