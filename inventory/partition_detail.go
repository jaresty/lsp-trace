package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
)

const partitionDetailPrefix = "inventory-partition-"
const partitionDetailVersion = "lsp-trace.inventory-partition-detail.v1"

// This is one typed detail in the existing artifact store, not another owner.
// The readable encoding preserves the complete canonical sg.Document, including
// all Input occurrences and Math. It does not replace deterministic admission.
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
	if id != storedIdentity(raw) {
		return ErrInvalid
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
		return nil, fmt.Errorf("%w: partition detail: %w", ErrInvalid, err)
	}
	var detail partitionDetail
	if json.Unmarshal(raw, &detail) != nil {
		return nil, ErrInvalid
	}
	canonical, err := json.Marshal(detail)
	if err != nil || !bytes.Equal(raw, canonical) || detail.Version != partitionDetailVersion {
		return nil, ErrInvalid
	}
	restored, err := readablejson.Restore(ctx, detail.Structure)
	if err != nil || digest(restored) != p.StructureSHA256 {
		return nil, ErrInvalid
	}
	if len(p.Structure) != 0 && !bytes.Equal(restored, p.Structure) {
		return nil, ErrInvalid
	}
	return restored, nil
}

// A shallow projection avoids serializing the hydrated detail into snapshots or
// page fingerprints. The owner never mutates the pointed-to partition here.
func persistedSnapshot(s snapshot) snapshot {
	if s.Partition != nil {
		p := *s.Partition
		p.Structure = nil
		s.Partition = &p
	}
	return s
}
