package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
)

const partitionDetailPrefix = "inventory-capture-detail-"
const partitionDetailVersion = "lsp-trace.inventory-capture-detail.v1"

type partitionDetail struct {
	Version   string
	Structure json.RawMessage
}

func retainPartition(ctx context.Context, p *preparationDocument, deps ReferenceDependencies) error {
	encoded, err := readablejson.Build(ctx, p.Structure)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(partitionDetail{partitionDetailVersion, encoded})
	if err != nil {
		return err
	}
	id, err := publication.StoreObjectContext(ctx, deps.Artifacts, partitionDetailPrefix, raw)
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
	raw, err := publication.ReadObjectExactContext(ctx, deps.Artifacts, partitionDetailPrefix, *p.Detail)
	if err != nil {
		return nil, fmt.Errorf("%w: capture detail: %w", ErrInvalid, err)
	}
	var d partitionDetail
	if json.Unmarshal(raw, &d) != nil || d.Version != partitionDetailVersion {
		return nil, ErrInvalid
	}
	canonical, _ := json.Marshal(d)
	if !bytes.Equal(raw, canonical) {
		return nil, ErrInvalid
	}
	restored, err := readablejson.Restore(ctx, d.Structure)
	if err != nil {
		return nil, err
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
