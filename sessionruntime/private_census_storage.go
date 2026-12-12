package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/publication"
)

const censusPageBytes = 64 << 10
const censusOriginalMax = 8 << 20

// A binding is a proposed receipt field, not receipt authority. The fixed page
// layout makes the size and whole-original digest in the reference a manifest:
// a stored record never gets to supply a path or an unbounded list of page IDs.
type censusDiskBinding struct {
	Digest [32]byte
	Bytes  int
}
type censusDocumentWriter struct {
	root      *publication.Root
	originals censusDocuments
	bindings  []censusDiskBinding
	failed    bool
}

func censusPageName(key [32]byte, i int) string {
	return fmt.Sprintf("census-original-%x-%04d", key, i)
}
func censusReferenceName(key [32]byte) string { return fmt.Sprintf("census-reference-%x", key) }
func publishCensusRecord(ctx context.Context, r *publication.Root, name string, b []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	passes := 0
	receipt, e := publication.PublishBoundFile(r, name, b, func(got []byte) error {
		passes++
		if !bytes.Equal(got, b) {
			return ErrPrivateDiscovery
		}
		return nil
	})
	if e != nil {
		return e
	}
	if passes != 2 || receipt == nil || receipt.CloseStatus != publication.CloseComplete || receipt.DirectorySyncStatus != publication.DirectorySyncComplete || receipt.VerificationStatus != "VERIFIED" {
		return ErrPrivateDiscovery
	}
	return ctx.Err()
}

// capture runs on the serial mixed coordinator. A failed publish poisons the
// writer: an installed prefix is never interpreted as completed evidence.
func (d *censusDocumentWriter) capture(ctx context.Context, s *PrivateDiscoverySession, ac acquisition.AcquisitionContext, l acquisition.Locator) (out acquisition.Supply, err error) {
	if d.failed || d.root == nil {
		return out, ErrPrivateDiscovery
	}
	defer func() {
		if err != nil {
			d.failed = true
		}
	}()
	if d.originals == nil {
		d.originals = censusDocuments{}
	}
	count := len(d.originals)
	out, err = s.captureCensusDocument(ctx, ac, l, d.originals)
	if err != nil {
		return acquisition.Supply{}, err
	}
	var ref censusRequestV1
	if json.Unmarshal(out.Observation, &ref) != nil || ref.Size <= 0 || ref.Size > censusOriginalMax {
		return acquisition.Supply{}, ErrPrivateDiscovery
	}
	b := censusDiskBinding{sha256.Sum256(out.Observation), len(out.Observation)}
	fresh := len(d.originals) != count
	n, objects := b.Bytes, 1
	if fresh {
		n += ref.Size
		objects += (ref.Size + censusPageBytes - 1) / censusPageBytes
	}
	w := s.client.w
	w.mu.Lock()
	paid := w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, uint64(20*n + 3*objects)}, privateDiscoveryCharge{&w.remaining.RetainedBytes, uint64(2*n + 64)})
	w.mu.Unlock()
	if !paid {
		return acquisition.Supply{}, ErrPrivateDiscovery
	}
	if fresh {
		raw := d.originals[ref.Original]
		for i := 0; len(raw) > 0; i++ {
			k := min(len(raw), censusPageBytes)
			if err = publishCensusRecord(ctx, d.root, censusPageName(ref.Original, i), raw[:k]); err != nil {
				return acquisition.Supply{}, err
			}
			raw = raw[k:]
		}
	}
	if err = publishCensusRecord(ctx, d.root, censusReferenceName(b.Digest), out.Observation); err != nil {
		return acquisition.Supply{}, err
	}
	d.bindings = append(d.bindings, b)
	return out, nil
}

// checkDelivery joins the actual coordinator's ordered supply records to the
// installed references. A failed or incomplete writer may not transfer a mixed
// result, even if the coordinator classified its supplier error as a gap.
func (d *censusDocumentWriter) checkDelivery(r *acquisition.Result) error {
	if d.failed || len(r.Supplies) == 0 || len(r.Supplies) != len(d.bindings) {
		return ErrPrivateDiscovery
	}
	for i, supply := range r.Supplies {
		b := d.bindings[i]
		if len(supply.Observation) != b.Bytes || sha256.Sum256(supply.Observation) != b.Digest {
			return ErrPrivateDiscovery
		}
	}
	return nil
}

// replayCensusRecord needs only a borrowed, pinned partition root and binding.
// Prepay read, sentinel, copy, digest and decode before each bounded IO stage.
func replayCensusRecord(ctx context.Context, r *publication.Root, b censusDiskBinding, ac acquisition.AcquisitionContext, l acquisition.Locator, work *uint64) (*DocumentSupply, error) {
	pay := func(n uint64) bool {
		if work == nil || *work < n {
			return false
		}
		*work -= n
		return true
	}
	if b.Bytes <= 0 || b.Bytes > censusPageBytes || !pay(uint64(8*b.Bytes+1)) {
		return nil, ErrPrivateDiscovery
	}
	ref, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, censusReferenceName(b.Digest), int64(b.Bytes))
	if e != nil {
		return nil, e
	}
	var x censusRequestV1
	if len(ref) != b.Bytes || sha256.Sum256(ref) != b.Digest || json.Unmarshal(ref, &x) != nil || x.Size <= 0 || x.Size > censusOriginalMax {
		return nil, ErrPrivateDiscovery
	}
	if !pay(uint64(8*x.Size + (x.Size+censusPageBytes-1)/censusPageBytes)) {
		return nil, ErrPrivateDiscovery
	}
	raw := make([]byte, 0, x.Size)
	for i := 0; len(raw) < x.Size; i++ {
		k := min(censusPageBytes, x.Size-len(raw))
		p, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, censusPageName(x.Original, i), int64(k))
		if e != nil {
			return nil, e
		}
		if len(p) != k {
			return nil, ErrPrivateDiscovery
		}
		raw = append(raw, p...)
	}
	prepaid := uint64(x.Size + b.Bytes)
	return (censusDocuments{x.Original: raw}).replay(b.Digest, ref, ac, l, &prepaid)
}
