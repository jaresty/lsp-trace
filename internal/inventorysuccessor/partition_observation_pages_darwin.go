package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"lsp-trace/internal/publication"
)

// Pages carry original serialized observation bytes only. No field is an action,
// grant, range selector or continuation. Keep the existing outer 1 MiB ceiling.
const observationPagesSchema = "lsp-trace.partition-observation-pages.v1"
const observationTotalMax = 1 << 20

type observationPageRef struct {
	Index, Bytes int
	ID           string
}
type observationPages struct {
	Schema         string
	Bytes          int
	SHA256         [32]byte
	Pages          []observationPageRef
	StatusPageWork uint64 `json:",omitempty"`
}

// readStoredObservationPages uses only fixed-prefix validated object names under
// the already-open partition root. It does not open ranges or interpret rows.
func readStoredObservationPages(ctx context.Context, root *publication.Root, manifest []byte, expected [32]byte) ([]byte, uint64, error) {
	if root == nil {
		return nil, 0, ErrDiscoveryProvenance
	}
	return readObservationPages(ctx, manifest, expected, func(id string, n int) ([]byte, error) {
		return publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "observation-page-"+id, int64(n))
	})
}

// The initial row claim covers one 64 KiB observation read and hash. Keep
// this manifest from that read: no second file access to learn its size.
func admitPreparedObservation(stored []byte, receipt string, pay func(uint64) error) (uint64, error) {
	if len(stored) > folderPriorObservationMax || digest(stored) != receipt {
		return 0, ErrDiscoveryProvenance
	}
	var m observationPages
	if json.Unmarshal(stored, &m) != nil {
		return 0, ErrDiscoveryProvenance
	}
	if m.Schema != observationPagesSchema {
		return folderPriorObservationMax, nil
	}
	if m.Bytes <= 0 || m.Bytes > observationTotalMax || len(m.Pages) != (m.Bytes+folderPriorObservationMax-1)/folderPriorObservationMax {
		return 0, ErrDiscoveryProvenance
	}
	aggregate := uint64(len(stored) + m.Bytes)
	// Read + hash every stored byte, hash the reassembled payload once more,
	// and include a limit-reader sentinel per page. Aggregate and page count
	// are bounded above before the arithmetic. Reconcile the prepaid row lane.
	cost := 2*aggregate + uint64(m.Bytes+len(m.Pages)+1)
	if cost <= 2*folderPriorObservationMax {
		return aggregate, nil
	}
	additional := cost - 2*folderPriorObservationMax
	if e := pay(additional); e != nil {
		return 0, e
	}
	return aggregate, nil
}

// expandObservation verifies the durable receipt binding before trusting page refs.
// The caller supplies the read allowance for the entire representation, not each page.
func expandObservation(ctx context.Context, root *publication.Root, stored []byte, receipt string, allowance uint64) ([]byte, uint64, bool, error) {
	if digest(stored) != receipt {
		return nil, 0, false, ErrDiscoveryProvenance
	}
	return expandAuthenticatedObservation(ctx, root, stored, allowance)
}
func expandAuthenticatedObservation(ctx context.Context, root *publication.Root, stored []byte, allowance uint64) ([]byte, uint64, bool, error) {
	if uint64(len(stored)) > allowance {
		return nil, 0, false, ErrDiscoveryProvenance
	}
	var h struct{ Schema string }
	if json.Unmarshal(stored, &h) != nil {
		return nil, 0, false, ErrDiscoveryProvenance
	}
	if h.Schema != observationPagesSchema {
		return stored, uint64(len(stored)), false, nil
	}
	var m observationPages
	if json.Unmarshal(stored, &m) != nil || m.Bytes <= 0 || uint64(m.Bytes) > allowance-uint64(len(stored)) {
		return nil, 0, true, ErrDiscoveryProvenance
	}
	b, n, e := readStoredObservationPages(ctx, root, stored, m.SHA256)
	return b, n, true, e
}

func observationPageID(p []byte) string { sum := sha256.Sum256(p); return hex.EncodeToString(sum[:]) }

// The status lane already reads the bounded descriptor. Additional work is
// one read and two hashes (page and whole payload), plus a sentinel per page.
func statusPageWork(n int) uint64 {
	if n <= 0 || n > observationTotalMax {
		return 0
	}
	return uint64(3*n + (n+folderPriorObservationMax-1)/folderPriorObservationMax)
}

// The fragments alias the caller's immutable serialization until publication.
func encodeObservationPages(raw []byte) ([]byte, [][]byte, error) {
	if len(raw) == 0 || len(raw) > observationTotalMax {
		return nil, nil, ErrDiscoveryProvenance
	}
	m := observationPages{Schema: observationPagesSchema, Bytes: len(raw), SHA256: sha256.Sum256(raw)}
	var parts [][]byte
	for len(raw) > 0 {
		n := min(folderPriorObservationMax, len(raw))
		p := raw[:n:n]
		m.Pages = append(m.Pages, observationPageRef{len(parts), n, observationPageID(p)})
		parts = append(parts, p)
		raw = raw[n:]
	}
	manifest, e := json.Marshal(m)
	return manifest, parts, e
}

// expected is supplied independently of the manifest. Callers must separately
// authenticate the manifest against the publication receipt on durable reopen.
// Success reports the manifest AND every logical page, including repeated IDs.
func readObservationPages(ctx context.Context, manifest []byte, expected [32]byte, load func(string, int) ([]byte, error)) ([]byte, uint64, error) {
	bad := ErrDiscoveryProvenance
	var m observationPages
	if ctx == nil || ctx.Err() != nil || load == nil || len(manifest) == 0 || len(manifest) > folderPriorObservationMax || json.Unmarshal(manifest, &m) != nil || m.Schema != observationPagesSchema || m.Bytes <= 0 || m.Bytes > observationTotalMax || m.SHA256 != expected || len(m.Pages) != (m.Bytes+folderPriorObservationMax-1)/folderPriorObservationMax {
		return nil, 0, bad
	}
	canonical, e := json.Marshal(m)
	if e != nil || !bytes.Equal(canonical, manifest) {
		return nil, 0, bad
	}
	for i, ref := range m.Pages {
		var id [32]byte
		if ref.Index != i || ref.Bytes != min(folderPriorObservationMax, m.Bytes-i*folderPriorObservationMax) || len(ref.ID) != 64 {
			return nil, 0, bad
		}
		if _, e := hex.Decode(id[:], []byte(ref.ID)); e != nil || hex.EncodeToString(id[:]) != ref.ID {
			return nil, 0, bad
		}
	}
	out := make([]byte, 0, m.Bytes)
	for _, ref := range m.Pages {
		if e := ctx.Err(); e != nil {
			return nil, 0, e
		}
		p, e := load(ref.ID, ref.Bytes)
		if e != nil {
			return nil, 0, e
		}
		if len(p) != ref.Bytes || observationPageID(p) != ref.ID {
			return nil, 0, bad
		}
		out = append(out, p...)
	}
	if ctx.Err() != nil || sha256.Sum256(out) != expected {
		return nil, 0, bad
	}
	return out, uint64(len(out) + len(manifest)), nil
}
