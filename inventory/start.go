package inventory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"lsp-trace/census"
	"lsp-trace/structure"
)

// StartRetained admits an exact capture reference. It never consults a mutable
// capture manifest, acquires evidence, or accepts an externally supplied partition.
func StartRetained(ctx context.Context, path string, ref census.Reference, request *structure.CaptureRequest, deps ReferenceDependencies) (*Owner, RunID, error) {
	if ctx == nil || path == "" {
		return nil, "", ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if err := deps.validate(); err != nil {
		return nil, "", err
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}
	if _, err = os.Lstat(path); err == nil {
		return nil, "", ErrExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	q := structure.CaptureRequest{Mode: structure.CaptureCommunities}
	if request != nil {
		q = clone(*request)
	}
	result, err := structure.DeriveCapture(ctx, ref, census.Dependencies{Artifacts: deps.Artifacts, Objects: deps.Objects}, q)
	if err != nil {
		return nil, "", err
	}
	b, p, err := capturePreparation(result)
	if err != nil {
		return nil, "", err
	}
	if err = retainPartition(ctx, &p, deps); err != nil {
		return nil, "", err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return nil, "", err
	}
	state := snapshot{Version: 6, Origin: referenceOrigin, Run: RunID(hex.EncodeToString(id[:])), Scope: Scope{Roots: result.Scope.Roots}, Status: "ready", Batch: b, Partition: &p}
	if len(p.Tasks) == 0 {
		state.Status = "failed"
		state.Failure = "capture grouping " + result.Disposition + ": " + result.Reason
	}
	o := &Owner{path: path, state: state, references: &deps}
	if err = o.save(ctx, state); err != nil {
		return nil, "", err
	}
	return o, state.Run, nil
}

// BatchFromCensus is metadata-only capture projection; it grants no task authority.
func BatchFromCensus(ctx context.Context, ref census.Reference, deps ReferenceDependencies) (Batch, error) {
	result, err := structure.DeriveCapture(ctx, ref, census.Dependencies{Artifacts: deps.Artifacts, Objects: deps.Objects}, structure.CaptureRequest{Mode: structure.CaptureCommunities})
	if err != nil {
		return Batch{}, err
	}
	b, _, err := capturePreparation(result)
	return b, err
}
