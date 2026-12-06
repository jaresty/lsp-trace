//go:build darwin || linux

package applicationinventory

import (
	"context"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"os"
	"path/filepath"
	"testing"
)

func TestFrozenFolderProjectionKeepsNonSourceOrdinal(t *testing.T) {
	s := ownedTestStore(t)
	base := enumerationTestConfig(t, 2)
	if err := os.WriteFile(filepath.Join(base.Enumeration.Workspace, "go.mod"), []byte("module fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	l := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 1, Vector: is.NewInventoryNativeProfileV1().Allocation}
	c, e := RetainedAcquisitionConfig(*base.Enumeration, 1<<30, l)
	if e != nil {
		t.Fatal(e)
	}
	_, st := enumerationRun(t, s, c)
	_, b, e := s.headContext(context.Background(), st.RunID)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.RemoveAll(base.Enumeration.Workspace); e != nil {
		t.Fatal(e)
	}
	v, e := is.VerifyFrozenFolderProjectionV1(context.Background(), s.Root, st.RunID, b)
	if e != nil || len(v.Files) != 3 || len(v.Members) != 2 {
		t.Fatalf("projection: %#v %v", v, e)
	}
	var mod bool
	for i, f := range v.Files {
		if f.Record != 1+i || f.Segment != 0 {
			t.Fatal("lost ordinal", f)
		}
		if f.Path == "go.mod" {
			mod = f.Role == "NOT_SOURCE" && f.Language == ""
		}
	}
	if !mod {
		t.Fatal("missing go.mod discovery input")
	}
}

func TestFrozenFolderProjection(t *testing.T) {
	for _, n := range []int{0, 2, 16, 17, 140} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			s := ownedTestStore(t)
			base := enumerationTestConfig(t, n)
			l := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 1, Vector: is.NewInventoryNativeProfileV1().Allocation}
			c, err := RetainedAcquisitionConfig(*base.Enumeration, 1<<30, l)
			if err != nil {
				t.Fatal(err)
			}
			_, st := enumerationRun(t, s, c)
			h, b, err := s.headContext(context.Background(), st.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(base.Enumeration.Workspace); err != nil {
				t.Fatal(err)
			}
			p, err := is.VerifyFrozenFolderProjectionV1(context.Background(), s.Root, st.RunID, b)
			if n < 1 || n > 16 {
				if err == nil || len(p.Members) != 0 {
					t.Fatal("unsupported population was narrowed", n)
				}
				return
			}
			if err != nil || p.Denominator != "sha256:"+h.Enumeration.Last || len(p.Members) != n || p.Counts.Selected != uint64(n) {
				t.Fatal("projection", p, err)
			}
			for _, m := range p.Members {
				if filepath.Dir(m.Path) != base.Enumeration.Workspace || m.LanguageID != "go" {
					t.Fatal("member", m)
				}
			}
			if _, err = is.VerifyFrozenFolderProjectionV1(context.Background(), s.Root, "different-run", b); err == nil {
				t.Fatal("foreign run")
			}
		})
	}
}
