package applicationinventory

import (
	"bytes"
	"context"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaimedPartitionReplayCorruptTail(t *testing.T) { claimedTail(t, false, false) }
func TestClaimedIndexCorruptTail(t *testing.T)           { claimedTail(t, true, false) }
func TestClaimedMembershipPagesCorruptTail(t *testing.T) { claimedTail(t, true, true) }
func claimedTail(t *testing.T, indexed, pages bool) {
	ctx := context.Background()
	ec := *enumerationTestConfig(t, 16).Enumeration
	var err error
	ec.Selection, err = scopejob.FreezeSelection([]string{"go"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(ec.Workspace, "go.mod"), []byte("module example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if pages {
		for i := range 600 {
			if err = os.WriteFile(filepath.Join(ec.Workspace, fmt.Sprintf("p%03d.go", i)), []byte("package p"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		dir := filepath.Join(ec.Workspace, strings.Repeat("a", 220), strings.Repeat("b", 220), strings.Repeat("c", 220))
		for range 110 {
			dir = filepath.Join(dir, "q")
		}
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 5700; i++ {
			if err = os.Mkdir(filepath.Join(dir, fmt.Sprintf("d%04d", i)), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, v, _ := is.InventoryRetainedBatchQuoteV1(1)
	c, err := RetainedAcquisitionConfig(ec, 64<<20, InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: v})
	if err != nil {
		t.Fatal(err)
	}
	c, err = OrdinaryEnumerationFunding(c, false, false)
	if err != nil {
		t.Fatal(err)
	}
	c.EnumerationRequireGoRoot = true
	c.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
	c.AcquisitionLimits.FirstFolder = true
	c.AcquisitionLimits.PartitionCursorV2 = true
	c, err = BindFolderEnumerationFunding(c, scopejob.DefaultBudget())
	if err != nil {
		t.Fatal(err)
	}
	s := ownedTestStore(t)
	_, ready := enumerationRun(t, s, c)
	claim := func() (is.FolderPartitionsV2, publication.BoundFileCommit, error) {
		if indexed {
			return s.IndexedFolderOwner(ctx, ready)
		}
		return s.FirstFolderPartitionOwnerV2(ctx, ready.RunID, ready.Head)
	}
	p, proof, err := claim()
	if err != nil || !p.NeedsClaimedReplay() {
		t.Fatal("no funded claim", err)
	}
	h, b, err := s.head(ready.RunID)
	if err != nil || h.Status != "CLAIMED" || !pages && h.Enumeration.MetadataBytes <= 12<<20 {
		t.Fatal("no extended replay", err)
	}
	name := filepath.Join(s.Directory, enumerationName(ready.RunID, h.Enumeration.Batches-1))
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(raw, []byte(h.RunID), []byte(strings.Repeat("0", len(h.RunID))), 1)
	if bytes.Equal(bad, raw) {
		t.Fatal("wrong record")
	}
	if err = os.WriteFile(name, bad, 0600); err != nil {
		t.Fatal(err)
	}
	attempt := func() error {
		_, e := p.Execute(ctx, proof, func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error) {
			t.Fatal("provider after corrupt tail")
			panic("unreachable")
		}, func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
			panic("unexpected discovery")
		}, func(context.Context, int, string, string, string, sessionruntime.PrivateDiscoveryOwnedMethods) (is.RangeCapture, error) {
			panic("unexpected capture")
		})
		return e
	}
	if attempt() == nil {
		t.Fatal("corrupt tail accepted")
	}
	if indexed {
		if h.IndexWindows == nil || (!pages && h.IndexWindows.Count < 2) || (pages && h.IndexWindows.PageControl == 0) {
			t.Fatal("no bound window plan")
		}
		if _, statErr := os.Lstat(filepath.Join(s.Directory, "inventory-folder-cursor-v2-"+ready.RunID+".json")); !os.IsNotExist(statErr) {
			t.Fatal("cursor before verified seal", statErr)
		}
	}
	if err = os.WriteFile(name, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if attempt() == nil {
		t.Fatal("replayed consumed commit proof")
	}
	if _, _, err = claim(); err == nil {
		t.Fatal("reclaimed spent predecessor")
	}
	_, after, err := s.head(ready.RunID)
	if err != nil || !bytes.Equal(b, after) {
		t.Fatal("spent head changed", err)
	}
}
