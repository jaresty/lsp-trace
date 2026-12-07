package inventorysuccessor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
	"os"
	"testing"
)

func TestFreezePagesHandoff(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint("late-failure=", fail), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			r, e := publication.OpenRoot(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			s := FrozenRangeSnapshot{Run: "test", Den: "test", Sizes: map[string]uint32{}, Eligible: map[string]bool{}}
			for i := 0; i < 35; i++ {
				f := censusacquisition.SourceFile{Path: fmt.Sprintf("%02d.go", i), URI: fmt.Sprintf("file:///fixture/%02d.go", i)}
				n := i / 16
				if len(s.Plan.Partitions) == n {
					s.Plan.Partitions = append(s.Plan.Partitions, censussourceplan.Partition{Ordinal: n})
				}
				s.Plan.Partitions[n].Members = append(s.Plan.Partitions[n].Members, f)
				s.Sizes[f.URI] = 9
			}
			count := 0
			snap, first, e := s.freezePages(context.Background(), r, func(f censusacquisition.SourceFile) ([32]byte, error) {
				count++
				if fail && count == 35 {
					return [32]byte{}, errors.New("late read failed")
				}
				return sha256.Sum256([]byte(f.Path)), nil
			})
			if count != 35 {
				t.Fatal(count)
			}
			if fail {
				if e == nil || first != nil || len(snap.Pages) != 0 {
					t.Fatal("partial freeze escaped")
				}
				return
			}
			if e != nil || len(first) != 16 || len(snap.Pages) != 3 {
				t.Fatal(e, len(first), len(snap.Pages))
			}
			for i := range snap.Pages {
				window, e := snap.loadPages(context.Background(), r, i, false)
				if e != nil {
					t.Fatal(e)
				}
				for _, f := range window.Plan.Files {
					want := sha256.Sum256([]byte(f.Path))
					if window.Digests[f.URI] != want {
						t.Fatal("wrong page digest", f.Path)
					}
					if v, ok := first[f.URI]; ok != (i == 0) || ok && v != want {
						t.Fatal("wrong live digest", f.Path)
					}
				}
			}
		})
	}
}
