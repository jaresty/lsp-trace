package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/structure"
)

const partitionDetailPrefix = structure.DetailPrefix
const partitionDetailVersion = structure.Version

// Test-visible typed shape; the independent structure owner performs storage.
type partitionDetail struct {
	Version   string
	Structure json.RawMessage
}

func retainPartition(ctx context.Context, p *preparationDocument, deps ReferenceDependencies) error {
	id, err := structure.RetainDetail(ctx, p.Structure, deps.Artifacts)
	if err != nil {
		return err
	}
	p.Detail, p.StructureSHA256 = &id, digest(p.Structure)
	return nil
}
func resolvePartition(ctx context.Context, p *preparationDocument, deps ReferenceDependencies) ([]byte, error) {
	if p == nil || p.Detail == nil || !p.Detail.Valid() || !validDigest(p.StructureSHA256) {
		return nil, ErrInvalid
	}
	restored, err := structure.ReadDetail(ctx, *p.Detail, deps.Artifacts)
	if err != nil {
		return nil, fmt.Errorf("%w: partition detail: %w", ErrInvalid, err)
	}
	if digest(restored) != p.StructureSHA256 || len(p.Structure) != 0 && !bytes.Equal(restored, p.Structure) {
		return nil, ErrInvalid
	}
	return restored, nil
}
func persistedSnapshot(s snapshot) snapshot {
	if s.Partition != nil {
		p := *s.Partition
		p.Structure = nil
		s.Partition = &p
	}
	return s
}
