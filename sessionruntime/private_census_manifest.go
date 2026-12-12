package sessionruntime

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"lsp-trace/internal/publication"
)

type claimedDocumentKey struct{}
type documentVerifyHookKey struct{}
type documentVerifyHook func(*censusDocumentWriter, uint64, func(uint64) error) (func(uint64) error, error)

func claimedDocumentWriter(ctx context.Context) *censusDocumentWriter {
	if ctx == nil {
		return nil
	}
	root, _ := ctx.Value(claimedDocumentKey{}).(*publication.Root)
	if root == nil {
		return nil
	}
	return &censusDocumentWriter{root: root}
}

// FrozenDocumentManifest identifies the exact ordered reference list, never a path.
type FrozenDocumentManifest struct {
	SHA256   [32]byte
	Bytes    int
	ReadWork uint64
}

const frozenManifestEntry = 36 // 32-byte digest followed by uint32 big endian length
const frozenManifestMax = censusPageBytes

func (o PrivateDiscoveryOwnedMethods) FrozenDocumentManifest() *FrozenDocumentManifest {
	if o.state == nil || o.state.documentManifest == nil {
		return nil
	}
	x := *o.state.documentManifest
	return &x
}

func (d *censusDocumentWriter) seal(ctx context.Context, s *PrivateDiscoverySession) (*FrozenDocumentManifest, error) {
	count := len(d.bindings)
	if d.failed || count == 0 || count > frozenManifestMax/frozenManifestEntry {
		return nil, ErrPrivateDiscovery
	}
	n := count * frozenManifestEntry
	w := s.client.w
	pay := func(cost uint64) error {
		w.mu.Lock()
		defer w.mu.Unlock()
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, cost}) {
			return ErrPrivateDiscovery
		}
		return nil
	}
	w.mu.Lock()
	ok := w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, uint64(20*n + 3)}, privateDiscoveryCharge{&w.remaining.RetainedBytes, uint64(2*n + 64)})
	w.mu.Unlock()
	if !ok {
		return nil, ErrPrivateDiscovery
	}
	raw := make([]byte, 0, n)
	for _, b := range d.bindings {
		if b.Bytes <= 0 || b.Bytes > censusPageBytes {
			return nil, ErrPrivateDiscovery
		}
		raw = append(raw, b.Digest[:]...)
		raw = binary.BigEndian.AppendUint32(raw, uint32(b.Bytes))
	}
	m := FrozenDocumentManifest{sha256.Sum256(raw), len(raw), d.readCost + censusReferenceReadCost(n)}
	// Reserve the document read window recorded for detached receipt inspection.
	if err := pay(m.ReadWork); err != nil {
		return nil, err
	}
	if err := publishCensusRecord(ctx, d.root, "census-document-manifest", raw); err != nil {
		return nil, err
	}
	if hook, ok := ctx.Value(documentVerifyHookKey{}).(documentVerifyHook); ok {
		var err error
		pay, err = hook(d, d.readCost+censusReferenceReadCost(n), pay)
		if err != nil {
			return nil, err
		}
	}
	if err := m.Verify(ctx, d.root, pay); err != nil {
		return nil, err
	}
	return &m, nil
}

// Verify must be called on a descriptor decoded from the authenticated observation.
// Charge each logical reference, including repeated references to a shared original.
func (m FrozenDocumentManifest) Verify(ctx context.Context, r *publication.Root, pay func(uint64) error) error {
	if ctx == nil || r == nil || pay == nil || m.Bytes <= 0 || m.Bytes > frozenManifestMax || m.Bytes%frozenManifestEntry != 0 {
		return ErrPrivateDiscovery
	}
	if err := pay(censusReferenceReadCost(m.Bytes)); err != nil {
		return err
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, "census-document-manifest", int64(m.Bytes))
	if e != nil {
		return e
	}
	if len(raw) != m.Bytes || sha256.Sum256(raw) != m.SHA256 {
		return ErrPrivateDiscovery
	}
	for len(raw) > 0 {
		key := [32]byte(raw[:32])
		n := int(binary.BigEndian.Uint32(raw[32:36]))
		raw = raw[frozenManifestEntry:]
		if n <= 0 || n > censusPageBytes {
			return ErrPrivateDiscovery
		}
		if e = pay(censusReferenceReadCost(n)); e != nil {
			return e
		}
		b, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, censusReferenceName(key), int64(n))
		if e != nil {
			return e
		}
		var ref censusRequestV1
		if len(b) != n || sha256.Sum256(b) != key || json.Unmarshal(b, &ref) != nil || ref.Size < 1 || ref.Size > censusOriginalMax {
			return ErrPrivateDiscovery
		}
		if e = pay(censusOriginalReadCost(ref.Size)); e != nil {
			return e
		}
		h := sha256.New()
		for i, remaining := 0, ref.Size; remaining > 0; i++ {
			k := min(remaining, censusPageBytes)
			p, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, censusPageName(ref.Original, i), int64(k))
			if e != nil {
				return e
			}
			if len(p) != k {
				return ErrPrivateDiscovery
			}
			h.Write(p)
			remaining -= k
		}
		if [32]byte(h.Sum(nil)) != ref.Original {
			return ErrPrivateDiscovery
		}
	}
	return ctx.Err()
}
