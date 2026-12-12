package sessionruntime

import (
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/publication"
	"os"
	"testing"
)

// Test-only bridge keeps the gated writer out of the production construction API.
func ExerciseFrozenLocation(t *testing.T, badRef bool, f func(*PrivateDiscoverySession) acquisition.DefinitionProbePrivate) {
	t.Helper()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	testFolderGroupedLocation(t, 2, &censusDocumentWriter{root: r}, f, badRef)
}
