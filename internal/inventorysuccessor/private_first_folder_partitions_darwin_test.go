package inventorysuccessor

import (
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/sessionruntime"
	"slices"
	"testing"
)

func TestFrozenFirstFolderThreePartitions(t *testing.T) {
	// No workspace exists: selection and partition traversal must use only the supplied snapshot.
	const ws = "/absent/workspace"
	var files []censusacquisition.SourceFile
	for i := 0; i < 33; i++ {
		p := fmt.Sprintf("m%02d.go", i)
		files = append(files, censusacquisition.SourceFile{Path: p, URI: "file://" + ws + "/" + p, LanguageID: "go"})
	}
	original := slices.Clone(files)
	slices.Reverse(files)
	plan, err := firstFolderPartitions(ws, files, censusacquisition.Filters{})
	if err != nil {
		t.Fatal(err)
	}
	var visited []censusacquisition.SourceFile
	if len(plan.Partitions) != 3 {
		t.Fatal(len(plan.Partitions))
	}
	for i, b := range plan.Partitions {
		if b.Ordinal != i || len(b.Members) != min(16, len(original)-len(visited)) {
			t.Fatal(b)
		}
		visited = append(visited, b.Members...)
	}
	if !slices.Equal(visited, original) {
		t.Fatal("frozen members were skipped, duplicated, or reordered")
	}
	sizes := map[string]uint32{}
	eligible := map[string]bool{}
	for _, f := range files {
		sizes[f.URI] = sessionruntime.MaxDocumentSupplyBytes
		eligible[f.URI] = true
	}
	priced, e := priceFolderRanges(plan, sizes, eligible)
	if e != nil {
		t.Fatal(e)
	}
	var widths []int
	visited = nil
	for _, p := range priced.Partitions {
		widths = append(widths, len(p.Members))
		visited = append(visited, p.Members...)
	}
	if !slices.Equal(widths, []int{8, 8, 8, 8, 1}) || !slices.Equal(visited, original) {
		t.Fatal("large files exceeded source quote or lost membership", widths)
	}
}
