//go:build darwin || linux

package applicationinventory

import (
	"context"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"strings"
)

var recoveryArtifactNames = [5]string{"catalog-base.json", "catalog-proposed.json", "catalog-corrected.json", "report.json", "inventory.json"}
var recoveryArtifactPrefixes = [5]string{"inventory-catalog-", "inventory-catalog-", "inventory-catalog-", "inventory-report-", "inventory-recovery-artifact-"}

// The first four payloads already have immutable content-addressed custody.
// Only the derived inventory projection needs a new object. No catalog is
// embedded or duplicated in the bounded plan transport.
func (s DurableStore) freezeRecoveryArtifacts(ctx context.Context, p *reviewerRecoveryPlan) error {
	if len(p.Artifacts) != 5 {
		return ErrReviewerRecoveryBinding
	}
	p.ArtifactRefs = nil
	for n, a := range p.Artifacts {
		if e := ctx.Err(); e != nil {
			return e
		}
		if a.Name != recoveryArtifactNames[n] || len(a.Bytes) == 0 || len(a.Bytes) > recoveryRecordLimit {
			return ErrReviewerRecoveryBinding
		}
		ref := recoveryReference(a.Bytes)
		if n == 4 {
			stored, e := publication.StoreObject(s.Root, recoveryArtifactPrefixes[n], a.Bytes)
			if e != nil {
				return e
			}
			if stored != ref {
				return ErrReviewerRecoveryBinding
			}
		}
		p.ArtifactRefs = append(p.ArtifactRefs, reviewerRecoveryArtifact{a.Name, ref})
	}
	return ctx.Err()
}

func (s DurableStore) reopenRecoveryArtifacts(ctx context.Context, i reviewerRecoveryIntent, v durableInventoryState, p *reviewerRecoveryPlan, b *cat.CallerBudgetV3) error {
	if len(p.ArtifactRefs) != 5 {
		return ErrReviewerRecoveryBinding
	}
	var e error
	p.Manifest, e = s.recoveryObject(ctx, "inventory-publication-manifest-", p.Head.Manifest, b)
	if e != nil {
		return e
	}
	var m PublicationManifestV3
	if strictInventory(p.Manifest, &m) != nil || len(m.Artifacts) != 5 {
		return ErrReviewerRecoveryBinding
	}
	expected := []publication.StoredObject{v.Base, v.Proposed, i.Request.Corrected, p.Head.Report, {ID: strings.TrimPrefix(m.Artifacts[4].SHA256, "sha256:"), Bytes: m.Artifacts[4].Bytes}}
	p.Artifacts = nil
	for n, a := range p.ArtifactRefs {
		if a.Name != recoveryArtifactNames[n] || a.Object != expected[n] || !a.Object.Valid() || a.Object.Bytes > recoveryRecordLimit || m.Artifacts[n] != (PublishedArtifactV3{a.Name, "sha256:" + a.Object.ID, a.Object.Bytes}) {
			return ErrReviewerRecoveryBinding
		}
		recoveryObserve(ctx, "artifact-target:"+a.Name)
		raw, e := s.recoveryObject(ctx, recoveryArtifactPrefixes[n], a.Object, b)
		if e != nil {
			return e
		}
		p.Artifacts = append(p.Artifacts, ArtifactV3{a.Name, raw})
	}
	if strictInventory(p.Artifacts[3].Bytes, &p.Report) != nil {
		return ErrReviewerRecoveryBinding
	}
	return ctx.Err()
}
