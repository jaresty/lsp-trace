package inventorytracediag

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRetiredInventoryCompositionStaysAbsent(t *testing.T) {
	// This is retirement of one package/composition, not of diagnostics or the
	// native acquisition routes. The remaining site and payload guards still run.
	if _, err := os.Lstat(filepath.Join("..", "inventorysuccessor")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retired inventorysuccessor returned: %v", err)
	}
	for _, p := range currentPaths {
		if _, err := os.Stat(filepath.Join("..", "..", p)); err != nil {
			t.Fatalf("live diagnostic owner missing %s: %v", p, err)
		}
	}
}
