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

// StartRetained initializes semantic work from independently retained inputs.
// The host owns exclusive writer admission. No provider or workspace is consulted.
// A nil structural result derives through the independent structure owner.
func StartRetained(ctx context.Context, path string, ref census.Reference, derived *structure.Result, deps ReferenceDependencies) (*Owner, RunID, error) {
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
	cd := census.Dependencies{Artifacts: deps.Artifacts, Objects: deps.Objects}
	_, e, err := census.OpenReady(ctx, ref, cd)
	if err != nil {
		return nil, "", err
	}
	if e.Failure() != "" {
		return nil, "", ErrInvalid
	}
	b, err := projectReferenceMetadata(ctx, e.Scope(), e.Discovery(), e.Sources(), e.Failure(), e.Projection())
	if err != nil {
		return nil, "", err
	}
	b = bindReference(b, ref)
	if derived == nil {
		s, err := structure.Derive(ctx, ref, cd)
		if err != nil {
			return nil, "", err
		}
		derived = &s
	}
	ownedStructure := clone(*derived)
	derived = &ownedStructure
	if derived.Census != ref {
		return nil, "", ErrInvalid
	}
	doc, err := structure.Open(ctx, *derived, cd)
	if err != nil {
		return nil, "", err
	}
	p := preparationDocument{Version: partitionVersion, Structure: mustStructureBytes(doc), Roots: derived.Roots, Communities: derived.Communities, Detail: &derived.Detail, StructureSHA256: derived.StructureSHA256}
	if err = bindPartition(&p, b.Reference); err != nil {
		return nil, "", err
	}
	if err = validatePartition(ctx, &p, b.Reference); err != nil {
		return nil, "", err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return nil, "", err
	}
	state := snapshot{Version: 5, Origin: referenceOrigin, Run: RunID(hex.EncodeToString(id[:])), Scope: Scope{Roots: e.Scope().Roots}, Status: "ready", Batch: b, Partition: &p}
	if len(p.Tasks) == 0 {
		state.Status = "failed"
		state.Failure = errNoEligible.Error()
	}
	o := &Owner{path: path, state: state, references: &deps}
	if err = o.save(ctx, state); err != nil {
		return nil, "", err
	}
	return o, state.Run, nil
}

// BatchFromCensus derives only inventory projection metadata. Acquisition and
// retention are exclusively owned by census; this function cannot acquire.
func BatchFromCensus(ctx context.Context, ref census.Reference, deps ReferenceDependencies) (Batch, error) {
	_, e, err := census.Open(ctx, ref, census.Dependencies{Artifacts: deps.Artifacts, Objects: deps.Objects})
	if err != nil {
		return Batch{}, err
	}
	b, err := projectReferenceMetadata(ctx, e.Scope(), e.Discovery(), e.Sources(), e.Failure(), e.Projection())
	if err != nil {
		return Batch{}, err
	}
	return bindReference(b, ref), nil
}
