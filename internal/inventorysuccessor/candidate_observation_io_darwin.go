package inventorysuccessor

import (
	"bytes"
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
	passes := 0
	r, err := publication.PublishBoundFileWithTrace(root, "observation.json", raw, func(b []byte) error {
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
