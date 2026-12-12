package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
)

func init() { verifyDocumentRangeStatus = readDocumentRangeStatus }

// Only the two-range p0 receipt is qualified here; unsupported forms fail closed.
func readDocumentRangeStatus(ctx context.Context, s DurableStore, run string, h twoRangeHead) error {
	if !h.valid() || h.Stage != "NEXT_1" || h.DocumentReadWork == 0 {
		return ErrDurableInventory
	}
	var manifest FrozenRangeManifest
	var prefix is.CapturedRangePrefix
	read := func(ns string, ref publication.StoredObject, to any) error {
		b, e := publication.ReadObject(s.Root, ns, ref)
		if e != nil {
			return e
		}
		return json.Unmarshal(b, to)
	}
	if read("folder-frozen-", h.Snapshot, &manifest) != nil || manifest.Snapshot.Run != run || manifest.Deadline != h.Deadline || len(manifest.Snapshot.Plan.Partitions) != 2 || read("folder-prefix-", h.Prefix, &prefix) != nil || prefix.Ordinal != 0 || prefix.Captured.DocumentReadWork != h.DocumentReadWork {
		return ErrDurableInventory
	}
	var cursor struct {
		Next  int
		Phase string
	}
	if json.Unmarshal(prefix.Cursor, &cursor) != nil || cursor.Phase != "READY" || cursor.Next != 1 {
		return ErrDurableInventory
	}
	dur, e := s.Root.OpenPrivateChild("durable", false)
	if e != nil {
		return e
	}
	_, e = restoreRangeCapture(ctx, dur, manifest, prefix)
	if e = errors.Join(e, dur.Close()); e != nil {
		return e
	}
	part, e := s.Root.OpenPrivateChild(fmt.Sprintf("partition-%s-%06d", run, 0), false)
	if e != nil {
		return e
	}
	return errors.Join(is.VerifyDocumentRangeObservation(ctx, part, manifest.Snapshot, prefix, h.DocumentReadWork), part.Close())
}
