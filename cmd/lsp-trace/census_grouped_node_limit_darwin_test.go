package main

import (
	"fmt"
	"testing"

	"lsp-trace/internal/acquisitionmanifest"
	"lsp-trace/internal/censusacquisition"
)

func TestGroupedFolderRequestUsesFrozenNodeLimit(t *testing.T) {
	batch := censusacquisition.BatchRequest{DownDepth: 2, UpDepth: 2}
	for i := range 115 {
		batch.Targets = append(batch.Targets, censusacquisition.PreparedTarget{URI: fmt.Sprintf("file:///fixture/f%d.go", i), LanguageID: "go", CensusOrdinal: i})
	}
	frame := 65536
	m := batch.AcquisitionManifest(acquisitionmanifest.Limits{MaxResponseBytes: &frame})
	for _, limit := range []int{114, 115, 10000} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			r, err := groupedFolderRequest(m, censusCLIOptions{MaxNodes: limit, MaxBatchTargets: 16})
			if (err == nil) != (limit >= len(batch.Targets)) || r.Limits.MaxNodes != limit || r.Limits.MaxResponseBytes != frame {
				t.Fatalf("frozen node limit: want %d, got %d, frame %d, err %v", limit, r.Limits.MaxNodes, r.Limits.MaxResponseBytes, err)
			}
		})
	}
}
