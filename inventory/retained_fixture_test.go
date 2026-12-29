package inventory

import (
	"context"
	"encoding/json"
	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"os"
	"path/filepath"
)

// Controlled fixture capture. Production inventory has no record-import API.
func ReferenceBatch(ctx context.Context, raw []byte, d ReferenceDependencies) (Batch, error) {
	var r provider.Record
	if err := json.Unmarshal(raw, &r); err != nil {
		return Batch{}, err
	}
	if err := r.Validate(); err != nil {
		return Batch{}, err
	}
	dir, err := os.MkdirTemp("", "census-fixture-")
	if err != nil {
		return Batch{}, err
	}
	defer os.RemoveAll(dir)
	m, err := census.Capture(ctx, filepath.Join(dir, "census.json"), census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}, func(context.Context) (provider.Record, error) { return r, nil })
	if m.Evidence == nil {
		return Batch{}, err
	}
	return BatchFromCensus(ctx, *m.Evidence, d)
}
