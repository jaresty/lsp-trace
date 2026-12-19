package captureset

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"os"
	"strings"

	"lsp-trace/internal/publication"
)

type PublisherV2 struct {
	root  *publication.Root
	trace publication.BoundFileTrace
}

func NewPublisherV2(root *publication.Root) *PublisherV2 { return &PublisherV2{root: root} }
func NewPublisherV2WithTrace(root *publication.Root, trace publication.BoundFileTrace) *PublisherV2 {
	return &PublisherV2{root: root, trace: trace}
}

type PublicationResultV2 struct {
	// Receipt describes the atomically committed small root record, NOT the
	// aggregate bundle bytes. The next two fields identify the exact stream.
	Receipt          *publication.BoundFileReceipt
	BundleSHA256     string
	BundleByteLength uint64
	StagedPages      uint64 // verified staged pages; not an upper bound on orphan storage after an I/O failure
	Verification     VerificationV2
	Code             string
	Committed        bool
	Err              error
}

func CaptureSetPublicationSelectorV2(m ManifestV2) string {
	return CaptureSetSelectorPrefixV2 + strings.TrimPrefix(m.LogicalDigest, "sha256:") + ".bundle"
}
func ValidatePublicationSelectorV2(selector string) error {
	if !strings.HasPrefix(selector, CaptureSetSelectorPrefixV2) || !strings.HasSuffix(selector, ".bundle") {
		return errors.New("noncanonical V2 capture-set selector")
	}
	d := strings.TrimSuffix(strings.TrimPrefix(selector, CaptureSetSelectorPrefixV2), ".bundle")
	if !lowerHexV2(d) {
		return errors.New("noncanonical V2 capture-set digest")
	}
	return nil
}
func (p *PublisherV2) Publish(ctx context.Context, m ManifestV2, exact [][]byte) PublicationResultV2 {
	if ctx == nil || p == nil || p.root == nil {
		return PublicationResultV2{Code: "INVALID_INPUT", Err: errors.New("V2 context and pinned root required")}
	}
	if err := ctx.Err(); err != nil {
		return PublicationResultV2{Code: "CANCELLED", Err: err}
	}
	source, err := sourceBytesV2(m, exact)
	if err != nil {
		return PublicationResultV2{Code: "VALIDATION_FAILED", Err: err}
	}
	return p.PublishFrom(ctx, m, source)
}

// PublishFrom streams admission into bounded immutable pages, verifies the
// reconstructed stream, then atomically installs one small root record through
// the existing pinned-root no-replace primitive. There is no total-size/count
// admission limit. Pages staged before an error remain non-resolvable orphans;
// concurrent content-addressed reuse makes local deletion unsafe.
func (p *PublisherV2) PublishFrom(ctx context.Context, m ManifestV2, source ConstituentSourceV2) PublicationResultV2 {
	fail := func(code string, err error) PublicationResultV2 { return PublicationResultV2{Code: code, Err: err} }
	if ctx == nil || p == nil || p.root == nil {
		return fail("INVALID_INPUT", errors.New("V2 context and pinned root required"))
	}
	if err := ctx.Err(); err != nil {
		return fail("CANCELLED", err)
	}
	if err := p.root.ValidatePrivate(); err != nil {
		return fail(publication.CodePublicationFailed, err)
	}
	pages := &pageWriterV2{ctx: ctx, root: p.root, trace: p.trace}
	size, digest, err := WriteBundleV2(ctx, pages, m, source)
	if err == nil {
		err = pages.flush()
	}
	if err != nil {
		code := "STAGING_FAILED"
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			code = "CANCELLED"
		}
		result := fail(code, err)
		result.StagedPages = pages.count
		return result
	}
	if pages.bytes != size {
		return fail("STAGING_FAILED", errors.New("V2 stream byte accounting mismatch"))
	}
	selector := CaptureSetPublicationSelectorV2(m)
	index := publicationIndexV2{publicationVersionV2, m.LogicalDigest, digest, size, pages.count, hex.EncodeToString(pages.previous[:])}
	raw := indexBytesV2(index)
	// Full closed verification before the final namespace commit. This second
	// pass rereads bounded pages, never all carriers into one allocation.
	if _, _, err = p.readIndexV2(ctx, selector, raw, nil); err != nil {
		code := "STAGING_FAILED"
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			code = "CANCELLED"
		}
		result := fail(code, err)
		result.StagedPages = pages.count
		return result
	}
	committed := false
	trace := func(e publication.BoundFileTraceEvent) {
		if e.Stage == "HARDLINK" && e.Result == "INSTALLED" && e.OK {
			committed = true
		}
		if p.trace != nil {
			p.trace(e)
		}
	}
	receipt, err := publication.PublishBoundFileWithTrace(p.root, selector, raw, func(got []byte) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if !bytes.Equal(got, raw) {
			return errors.New("V2 committed index identity mismatch")
		}
		// After commit, revalidate the anchored pages as well as the small record.
		// Before commit the completed full pass above remains the admission record.
		if committed {
			_, _, e := p.readIndexV2(ctx, selector, got, nil)
			return e
		}
		return ctx.Err()
	}, trace)
	result := PublicationResultV2{Receipt: receipt, Committed: committed, Err: err, BundleSHA256: digest, BundleByteLength: size, StagedPages: pages.count}
	if receipt != nil {
		result.Committed = receipt.NamespaceAtomic
	}
	if result.Committed {
		if err != nil {
			result.Code = "COMMITTED_STORAGE_FAILED"
			return result
		}
		if e := ctx.Err(); e != nil {
			result.Code = "COMMITTED_CANCELLED"
			result.Err = e
			return result
		}
		if receipt == nil || receipt.VerificationStatus != "VERIFIED" {
			result.Code = "COMMITTED_VERIFICATION_FAILED"
			result.Err = errors.New("V2 committed publication requires verification review")
			return result
		}
		if receipt.CloseStatus != publication.CloseComplete || receipt.DirectorySyncStatus != publication.DirectorySyncComplete {
			result.Code = "COMMITTED_STORAGE_FAILED"
			result.Err = errors.New("V2 committed publication requires storage review")
			return result
		}
		result.Code = "PUBLISHED"
		result.Verification = verifiedV2()
		return result
	}
	switch {
	case errors.Is(err, os.ErrExist):
		result.Code = publication.CodeTargetExists
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		result.Code = "CANCELLED"
	default:
		result.Code = publication.CodePublicationFailed
	}
	return result
}
func (p *PublisherV2) read(ctx context.Context, selector string, visit func(ConstituentV2, []byte) error) (ManifestV2, VerificationV2, error) {
	empty := ManifestV2{}
	no := VerificationV2{}
	if ctx == nil || p == nil || p.root == nil {
		return empty, no, errors.New("V2 context and pinned root required")
	}
	if err := ctx.Err(); err != nil {
		return empty, no, err
	}
	if err := ValidatePublicationSelectorV2(selector); err != nil {
		return empty, no, err
	}
	raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, p.root, selector, indexByteExtentV2())
	if err != nil {
		return empty, no, err
	}
	return p.readIndexV2(ctx, selector, raw, visit)
}
func (p *PublisherV2) Verify(ctx context.Context, selector string) (ManifestV2, VerificationV2, error) {
	return p.read(ctx, selector, nil)
}
func (p *PublisherV2) ResolveConstituent(ctx context.Context, selector, constituent string) ([]byte, error) {
	var found []byte
	_, _, err := p.read(ctx, selector, func(c ConstituentV2, raw []byte) error {
		if c.ImmutableSelector == constituent {
			found = raw
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, errors.New("V2 constituent is not associated with capture set")
	}
	return found, nil
}
