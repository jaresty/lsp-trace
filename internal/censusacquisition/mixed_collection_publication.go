package censusacquisition

import (
	"context"
	"errors"
	"math"

	"lsp-trace/internal/publication"
)

// PublishMixedSeal borrows the pinned root. A nonnil receipt always describes
// committed bytes, even if cancellation or postcommit verification also fails.
func PublishMixedSeal(ctx context.Context, root *publication.Root, selector string, seal MixedSeal) (*publication.BoundFileReceipt, error) {
	return PublishMixedSealWithTrace(ctx, root, selector, seal, nil)
}
func PublishMixedSealWithTrace(ctx context.Context, root *publication.Root, selector string, seal MixedSeal, trace publication.BoundFileTrace) (*publication.BoundFileReceipt, error) {
	if ctx == nil {
		return nil, errors.New("context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if uint64(len(seal.raw)) >= math.MaxInt64 {
		return nil, errors.New("mixed seal length overflow")
	}
	// Validate even a zero value; never publish unadmitted bytes under a seal label.
	if _, err := OpenMixedSeal(ctx, seal.raw, seal.digest); err != nil {
		return nil, err
	}
	verify := func(raw []byte) error { _, err := OpenMixedSeal(ctx, raw, seal.digest); return err }
	receipt, err := publication.PublishBoundFileWithTrace(root, selector, seal.raw, verify, trace)
	return receipt, errors.Join(err, ctx.Err())
}
func ReopenMixedSeal(ctx context.Context, root *publication.Root, receipt publication.BoundFileReceipt) (MixedSeal, error) {
	if ctx == nil {
		return MixedSeal{}, errors.New("context required")
	}
	if err := ctx.Err(); err != nil {
		return MixedSeal{}, err
	}
	if !receipt.NamespaceAtomic || receipt.Mechanism != publication.BoundFileMechanism || receipt.ByteLength == 0 || receipt.ByteLength >= math.MaxInt64 || !observationDigest(receipt.Digest) {
		return MixedSeal{}, errors.New("invalid mixed publication receipt")
	}
	raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, receipt.FinalSelector, int64(receipt.ByteLength))
	if err != nil {
		return MixedSeal{}, err
	}
	if uint64(len(raw)) != receipt.ByteLength {
		return MixedSeal{}, errors.New("mixed publication size mismatch")
	}
	return OpenMixedSeal(ctx, raw, receipt.Digest)
}
