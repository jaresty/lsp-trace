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
	first     censusFailure
	readCost  uint64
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
	stage := "capture_supply"
	defer func() {
		if err != nil {
			d.fail(ctx, stage)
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
	stage = "capture_reference"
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
	paid := w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, uint64(20*n+3*objects) + censusReferenceReadCost(b.Bytes) + censusOriginalReadCost(ref.Size)}, privateDiscoveryCharge{&w.remaining.RetainedBytes, uint64(2*n + 64)})
	w.mu.Unlock()
	stage = "capture_accounting"
	if !paid {
		return acquisition.Supply{}, ErrPrivateDiscovery
	}
	if fresh {
		stage = "capture_page_publish"
		raw := d.originals[ref.Original]
		for i := 0; len(raw) > 0; i++ {
			k := min(len(raw), censusPageBytes)
			if err = publishCensusRecord(ctx, d.root, censusPageName(ref.Original, i), raw[:k]); err != nil {
				return acquisition.Supply{}, err
			}
			raw = raw[k:]
		}
	}
	stage = "capture_reference_publish"
	if err = publishCensusRecord(ctx, d.root, censusReferenceName(b.Digest), out.Observation); err != nil {
		return acquisition.Supply{}, err
	}
	d.readCost += censusReferenceReadCost(b.Bytes) + censusOriginalReadCost(ref.Size)
	d.bindings = append(d.bindings, b)
	return out, nil
}

// checkDelivery joins the actual coordinator's ordered supply records to the
// installed references. A failed or incomplete writer may not transfer a mixed
// result, even if the coordinator classified its supplier error as a gap.
func (d *censusDocumentWriter) checkDelivery(r *acquisition.Result) error {
	if d.delivery(r).Reason != "" {
		return ErrPrivateDiscovery
	}
	return nil
}
func (d *censusDocumentWriter) delivery(r *acquisition.Result) censusDelivery {
	if d.failed {
		f := d.first
		if f.Stage == "" {
			f.Stage = "unknown"
		}
		return censusDelivery{Reason: "already_failed", First: f}
	}
	if len(r.Supplies) == 0 {
		return censusDelivery{Reason: "empty_supply"}
	}
	if len(r.Supplies) != len(d.bindings) {
		return censusDelivery{Reason: "count_mismatch"}
	}
	for i, supply := range r.Supplies {
		b := d.bindings[i]
		if len(supply.Observation) != b.Bytes {
			return censusDelivery{Reason: "ordinal_length", Index: i + 1}
		}
		if sha256.Sum256(supply.Observation) != b.Digest {
			return censusDelivery{Reason: "ordinal_digest", Index: i + 1}
		}
	}
	return censusDelivery{}
}

type censusProbeKey struct{}
type censusProbeScope struct {
	writer        *censusDocumentWriter
	request       acquisition.AcquisitionContext
	uri, language string
	expected      censusDiskBinding
}

// These costs cover the bounded file read (including its sentinel), copy,
// digest and decoding. Capture and detached replay must use the same quote.
func censusReferenceReadCost(n int) uint64 { return uint64(8*n + 1) }
func censusOriginalReadCost(n int) uint64  { return uint64(8*n + (n+censusPageBytes-1)/censusPageBytes) }

// FrozenLocationBinding resolves evidence only within a scheduled frozen probe.
// The middle result selects the compact lane even on failure: never downgrade a
// bad reference to inline evidence. This method cannot issue a wire operation.
func (s *PrivateDiscoverySession) FrozenLocationBinding(ctx context.Context, ac acquisition.AcquisitionContext, supply acquisition.Supply) (binding OwnedDocumentBinding, compact bool, err error) {
	if ctx == nil {
		return binding, false, nil
	}
	scope, ok := ctx.Value(censusProbeKey{}).(censusProbeScope)
	if !ok {
		return binding, false, nil
	}
	d := scope.writer
	if d.failed || len(supply.Observation) == 0 || len(supply.Observation) > censusPageBytes || ac != scope.request || scope.uri != supply.URI || scope.language != supply.LanguageID || scope.expected.Bytes != len(supply.Observation) {
		d.fail(ctx, "compact_scope")
		return binding, true, ErrPrivateDiscovery
	}
	l := acquisition.Locator{URI: supply.URI, LanguageID: supply.LanguageID}
	stage := "compact_live_supply"
	_, err = s.withFolderSupply(ctx, ac, l, func(w *privateDiscoveryWindow, live *DocumentSupply, _ acquisition.Locator) (acquisition.Supply, error) {
		bad := acquisition.Supply{}
		stage = "compact_accounting"
		if !w.frozenCensusTraffic || !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, uint64(8*len(supply.Observation)) + uint64(len(d.bindings))*64}) {
			return bad, ErrPrivateDiscovery
		}
		key := scope.expected
		stage = "compact_digest"
		if sha256.Sum256(supply.Observation) != key.Digest {
			return bad, ErrPrivateDiscovery
		}
		installed := false
		for _, b := range d.bindings {
			if b == key {
				installed = true
				break
			}
		}
		var ref censusRequestV1
		stage = "compact_reference"
		if !installed || json.Unmarshal(supply.Observation, &ref) != nil || ref.Request != ac || ref.Locator.URI != l.URI || ref.Locator.LanguageID != l.LanguageID || ref.Size < 1 || ref.Size > censusOriginalMax {
			return bad, ErrPrivateDiscovery
		}
		cost := censusReferenceReadCost(key.Bytes) + censusOriginalReadCost(ref.Size)
		stage = "compact_replay_accounting"
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, cost + uint64(ref.Size)*3}) {
			return bad, ErrPrivateDiscovery
		}
		stage = "compact_replay"
		doc, e := replayCensusRecord(ctx, d.root, key, ac, ref.Locator, &cost)
		if e != nil {
			return bad, e
		}
		stage = "compact_live_comparison"
		if doc.Classification != "LSP_SUPPLIED" || doc.Classification != live.Classification || doc.Method != live.Method || doc.DocumentVersion <= 0 || doc.DocumentVersion != live.DocumentVersion || !bytes.Equal(doc.Params, live.Params) || !bytes.Equal(doc.Content, live.Content) {
			return bad, ErrPrivateDiscovery
		}
		binding = OwnedDocumentBinding{URI: doc.URI, Version: doc.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(doc.Content))}
		return bad, nil
	})
	if err != nil {
		d.fail(ctx, stage)
	}
	return binding, true, err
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
	if b.Bytes <= 0 || b.Bytes > censusPageBytes || !pay(censusReferenceReadCost(b.Bytes)) {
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
	if !pay(censusOriginalReadCost(x.Size)) {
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
