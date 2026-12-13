package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"lsp-trace/internal/publication"
)

// Payload-only sublimit of the already spent range. Never serialize, refund or
// use this debit as credit for the cursor CAS, quota metadata or a new window.

func observationPayloadQuote(n uint64) countersV2 {
	// Write the anonymous source and conservatively charge the installed clone.
	// Two bounded rereads (+1 each), two native equality passes and two caller
	// equality passes (each touches both buffers), then hash raw for the receipt.
	return countersV2{WriteBytes: 2 * n, ReadHashBytes: 11*n + 2}
}

func (d *candidateObservationDebit) publish(root *publication.Root, raw []byte, trace publication.BoundFileTrace) error {
	if !d.used.CompareAndSwap(false, true) || len(raw) == 0 || len(raw) > folderPriorObservationMax {
		return ErrDiscoveryProvenance
	}
	if !observationPayloadQuote(uint64(len(raw))).within(d.cap) {
		return ErrDiscoveryProvenance
	}
	return publishObservationObject(root, "observation.json", raw, trace)
}

// Spend once for the whole page set; a failed prefix never replenishes the debit.
func (d *candidateObservationDebit) publishPages(ctx context.Context, root *publication.Root, raw []byte) ([]byte, error) {
	return d.publishPagesForStatus(ctx, root, raw, false)
}

func (d *candidateObservationDebit) publishPagesForStatus(ctx context.Context, root *publication.Root, raw []byte, documentStatus bool) ([]byte, error) {
	if !d.used.CompareAndSwap(false, true) {
		return nil, ErrDiscoveryProvenance
	}
	manifest, parts, e := encodeObservationPages(raw)
	if e != nil {
		return nil, e
	}
	quote := func(manifest []byte) countersV2 {
		n := uint64(len(manifest) + len(raw))
		objects := uint64(len(parts) + 1)
		// Each object's existing two-pass publication quote, plus a bounded reopen,
		// page/whole-payload hashing, equality and manifest validation. n is bounded
		// by the codec before this arithmetic. Never issue a separate grant per page.
		q := observationPayloadQuote(n)
		q.ReadHashBytes += 2*(objects-1) + 8*n + objects
		return q
	}
	if documentStatus {
		var m observationPages
		if err := json.Unmarshal(manifest, &m); err != nil {
			return nil, err
		}
		m.StatusPageWork = statusPageWork(len(raw))
		funded, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		q := quote(funded)
		q.ReadHashBytes += m.StatusPageWork
		if q.within(d.cap) {
			manifest = funded
		}
	}
	n := uint64(len(manifest) + len(raw))
	if !quote(manifest).within(d.cap) {
		return nil, ErrDiscoveryProvenance
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		id := observationPageID(p)
		if !seen[id] {
			if e := publishObservationObject(root, "observation-page-"+id, p, nil); e != nil {
				return nil, e
			}
			seen[id] = true
		}
	}
	if e = publishObservationObject(root, "observation.json", manifest, nil); e != nil {
		return nil, e
	}
	stored, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "observation.json", int64(len(manifest)))
	if e != nil || !bytes.Equal(stored, manifest) {
		return nil, ErrDiscoveryProvenance
	}
	got, total, e := readStoredObservationPages(ctx, root, stored, sha256.Sum256(raw))
	if e != nil || total != n || !bytes.Equal(got, raw) {
		return nil, ErrDiscoveryProvenance
	}
	return stored, nil
}

func publishObservationObject(root *publication.Root, name string, raw []byte, trace publication.BoundFileTrace) error {
	passes := 0
	r, err := publication.PublishBoundFileWithTrace(root, name, raw, func(b []byte) error {
		passes++
		if passes > 2 || !bytes.Equal(b, raw) {
			return ErrDiscoveryProvenance
		}
		return nil
	}, trace)
	if err != nil {
		return err
	}
	if passes != 2 || r == nil || r.VerificationStatus != "VERIFIED" || r.CloseStatus != publication.CloseComplete || r.DirectorySyncStatus != publication.DirectorySyncComplete {
		return ErrDiscoveryProvenance
	}
	return nil
}
