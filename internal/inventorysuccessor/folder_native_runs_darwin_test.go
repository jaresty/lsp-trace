package inventorysuccessor

import (
	"context"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeRunOrderOracle(t *testing.T) {
	ws, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	for _, arm := range []string{"shuffled", "duplicate-pages", "underfunded", "changed-root"} {
		t.Run(arm, func(t *testing.T) {
			dir := t.TempDir()
			if e := os.Chmod(dir, 0700); e != nil {
				t.Fatal(e)
			}
			root, e := publication.OpenRoot(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer root.Close()
			ctx := context.Background()
			s := nativeSorter{ctx: ctx, r: root, run: "oracle", funded: 100 << 20}
			var rows []scopejob.Record
			var files []censusacquisition.SourceFile
			sizes := map[string]uint32{}
			eligible := map[string]bool{}
			var oracles []censusacquisition.SourceFile
			for i := 0; i < 2305; i++ {
				p := fmt.Sprintf("path %%/member-%04d.go", i)
				f := censusacquisition.SourceFile{Path: p, URI: (&url.URL{Scheme: "file", Path: filepath.Join(ws, p)}).String()}
				r := scopejob.Record{Path: p, Kind: "REGULAR_FILE", Role: "NOT_SOURCE", Size: int64(i + 1)}
				if i%11 == 0 {
					r.Role = "SUPPORTED_UNACQUIRED"
					r.LanguageID = "go"
					f.LanguageID = "go"
					r.Size = sessionruntime.MaxDocumentSupplyBytes
					eligible[f.URI] = true
				}
				sizes[f.URI] = uint32(r.Size)
				rows = append(rows, r)
				files = append(files, f)
			}
			rng := rand.New(rand.NewSource(237))
			rng.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
			if arm == "duplicate-pages" {
				rows[len(rows)-1] = rows[0]
			}
			if arm == "underfunded" {
				s.funded = 20
			}
			for i := 0; i < len(rows); i += 128 {
				e = s.add(rows[i:min(len(rows), i+128)])
				if e != nil {
					break
				}
			}
			if arm == "underfunded" {
				if !errors.Is(e, errNativeBudget) || s.written != 0 {
					t.Fatal(e, s.written)
				}
				return
			}
			var staged StagedNativePlan
			cfg := scopejob.Config{Workspace: ws}
			if e == nil {
				staged, e = s.finish(cfg)
			}
			if arm == "duplicate-pages" {
				if !errors.Is(e, censussourceplan.ErrDuplicateIdentity) {
					t.Fatal("cross-page duplicate not rejected", e)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if arm == "changed-root" {
				if err := os.WriteFile(filepath.Join(dir, nativePrefix+staged.Root.ID+".json"), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
				_, err := s.walk(cfg, nativeRun{staged.Root, staged.Regular}, nil)
				if err == nil {
					t.Fatal("accepted corrupt sorted run")
				}
				return
			}
			plan, e := firstFolderPartitions(ws, files, censusacquisition.Filters{})
			if e != nil {
				t.Fatal(e)
			}
			plan, e = priceFolderRanges(plan, sizes, eligible)
			if e != nil {
				t.Fatal(e)
			}
			if plan.Identity != staged.Identity || uint64(len(plan.Partitions)) != staged.Ranges {
				t.Fatal("native plan mismatch", plan.Identity, staged)
			}
			seen := make([]int, len(plan.Partitions))
			_, e = s.walk(cfg, nativeRun{staged.Root, staged.Regular}, func(ord int, f censusacquisition.SourceFile, cap uint32, selected bool) error {
				if ord >= len(seen) || seen[ord] >= len(plan.Partitions[ord].Members) || plan.Partitions[ord].Members[seen[ord]] != f || sizes[f.URI] != cap || eligible[f.URI] != selected {
					t.Fatal("wrong range/identity/role", ord, f)
				}
				seen[ord]++
				oracles = append(oracles, f)
				return nil
			})
			if e != nil || len(oracles) != len(files) {
				t.Fatal(e, len(oracles))
			}
		})
	}
}
