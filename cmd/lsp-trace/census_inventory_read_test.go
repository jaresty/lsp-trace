package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCensusOfflineInventoryDispatch(t *testing.T) {
	p := filepath.Join(t.TempDir(), "inventory.json")
	if err := os.WriteFile(p, []byte(`{"Schema":"lsp-trace.ordinary-discovery-inventory.v1","Groups":[],"EvidenceIDs":{},"Explanation":{"Items":{}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	deps := censusRunnerDependencies{
		runOwnedOperation: func([]string, io.Reader, io.Writer, io.Writer) int { t.Fatal("owner operation called"); return 99 },
		runOwnedInventory: func(censusCLIOptions, io.Writer, io.Writer) int { t.Fatal("owner creation called"); return 99 },
	}
	var out, errout bytes.Buffer
	if code := runCensusWithDependencies([]string{"inventory", p, "overview", "--json"}, &out, &errout, deps); code != 0 || !bytes.Contains(out.Bytes(), []byte(`"snapshot"`)) {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, out.String(), errout.String())
	}
	out.Reset()
	errout.Reset()
	if code := runCensusWithDependencies([]string{"inventory", p, "overview", "unexpected"}, &out, &errout, deps); code == 0 || out.Len() != 0 {
		t.Fatalf("invalid arguments emitted stdout: %d %s", code, out.String())
	}
}
