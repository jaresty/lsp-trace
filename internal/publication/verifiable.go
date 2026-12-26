package publication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"

	"lsp-trace/internal/verification"
)

const VerifiedGenerationMechanism = "atomic_no_replace_with_verified_generation"

// PublishVerifiedGeneration publishes a verifier-compatible immutable generation
// and exposes it only after artifact and receipt bytes have been installed. The
// caller-owned flat publication remains a separate operation.
func (p *Publisher) PublishVerifiedGeneration(root *Root, artifact []byte, artifactSchemaID string) Result {
	return p.PublishVerifiedGenerationContext(context.Background(), root, artifact, artifactSchemaID)
}

func (p *Publisher) PublishVerifiedGenerationContext(ctx context.Context, root *Root, artifact []byte, artifactSchemaID string) Result {
	return p.publishVerifiedGenerationContext(ctx, root, artifact, artifactSchemaID, immutablePublicationOps{})
}

func (p *Publisher) publishVerifiedGenerationContext(ctx context.Context, root *Root, artifact []byte, artifactSchemaID string, ops immutablePublicationOps) (result Result) {
	if p == nil || root == nil || artifact == nil || artifactSchemaID == "" || ctx == nil {
		return failure("generation", CodePublicationFailed, true, false, errors.New("invalid verified generation input"))
	}
	sum := sha256.Sum256(artifact)
	generation := "g-" + hex.EncodeToString(sum[:])
	partial := &PartialVerifiedGeneration{Generation: generation}
	defer func() {
		if err := ctx.Err(); err != nil {
			if result.Failure == nil {
				result = failure("generation-context", CodePublicationFailed, true, partial.ArtifactCommitted || partial.ReceiptCommitted || partial.SelectorCommitted, err)
			} else {
				result.Failure.cause = errors.Join(result.Failure.cause, err)
			}
			result.Receipt = nil
		}
		result.Partial = partial
	}()
	if err := ctx.Err(); err != nil {
		return Result{Failure: &Failure{Stage: "generation-context", Code: CodePublicationFailed, Cleanup: true, cause: err}, Partial: partial}
	}
	artifactSelector := generation + "/artifact.json"
	receiptSelector := generation + "/receipt.json"
	selectorPath := generation + ".selector.json"

	publishedArtifact := p.publishContext(ctx, Request{Root: root, Selector: artifactSelector, Bytes: artifact, ArtifactSchemaID: artifactSchemaID}, ops)
	partial.ArtifactCommitted = immutableInstalled(publishedArtifact)
	if publishedArtifact.Failure != nil {
		if publishedArtifact.Failure.Code == CodeTargetExists && publishedArtifact.Failure.Cleanup && ctx.Err() == nil {
			if reuseErr := existingVerifiedGenerationContext(ctx, root, generation, selectorPath, artifact, ops); reuseErr == nil {
				partial.ArtifactCommitted, partial.ReceiptCommitted, partial.SelectorCommitted = true, true, true
				return Result{Receipt: &Receipt{Digest: "sha256:" + hex.EncodeToString(sum[:]), ByteLength: uint64(len(artifact)), ArtifactSchemaID: artifactSchemaID, PublicationMechanism: VerifiedGenerationMechanism, Generation: generation, VerificationSelector: selectorPath}}
			} else {
				publishedArtifact.Failure.cause = errors.Join(publishedArtifact.Failure.cause, reuseErr)
				var closeFailure *immutableCloseError
				publishedArtifact.Failure.Cleanup = !errors.As(reuseErr, &closeFailure)
			}
		}
		publishedArtifact.Partial = partial
		return publishedArtifact
	}
	partial.ArtifactCommitted = true
	if err := ctx.Err(); err != nil {
		return Result{Failure: &Failure{Stage: "generation-context-after-artifact", Code: CodePublicationFailed, Cleanup: false, AtomicRename: true, cause: err}, Partial: partial}
	}
	checked, err := syncGeneration(root, generation)
	if err != nil || !checked {
		return Result{Failure: failure("generation-sync", CodePublicationFailed, false, true, errors.Join(err, errors.New("generation directory sync unverified"))).Failure, Partial: partial}
	}
	if err := ctx.Err(); err != nil {
		return Result{Failure: &Failure{Stage: "generation-context-before-root-sync", Code: CodePublicationFailed, Cleanup: false, AtomicRename: true, cause: err}, Partial: partial}
	}
	if rootChecked, syncErr := root.SyncDirectory(); syncErr != nil || !rootChecked {
		return Result{Failure: failure("root-sync", CodePublicationFailed, false, true, errors.Join(syncErr, errors.New("root directory sync unverified"))).Failure, Partial: partial}
	}
	receiptBytes, err := verification.ReceiptBytes(artifact, verification.DirectoryDurabilityChecked)
	if err != nil {
		return Result{Failure: failure("receipt", CodePublicationFailed, false, true, err).Failure, Partial: partial}
	}
	if err := ctx.Err(); err != nil {
		return Result{Failure: &Failure{Stage: "generation-context-before-receipt", Code: CodePublicationFailed, Cleanup: false, AtomicRename: true, cause: err}, Partial: partial}
	}
	publishedReceipt := p.publishContext(ctx, Request{Root: root, Selector: receiptSelector, Bytes: receiptBytes, ArtifactSchemaID: "lsp-trace.byte-custody-receipt.v1"}, ops)
	partial.ReceiptCommitted = immutableInstalled(publishedReceipt)
	if publishedReceipt.Failure != nil {
		publishedReceipt.Partial = partial
		return publishedReceipt
	}
	partial.ReceiptCommitted = true
	if err := ctx.Err(); err != nil {
		return Result{Failure: &Failure{Stage: "generation-context-after-receipt", Code: CodePublicationFailed, Cleanup: false, AtomicRename: true, cause: err}, Partial: partial}
	}
	if checked, err := syncGeneration(root, generation); err != nil || !checked {
		return Result{Failure: failure("generation-sync", CodePublicationFailed, false, true, errors.Join(err, errors.New("generation directory sync unverified"))).Failure, Partial: partial}
	}
	selectorBytes, err := json.Marshal(verification.Selector{Generation: generation})
	if err != nil {
		return Result{Failure: failure("selector", CodePublicationFailed, false, true, err).Failure, Partial: partial}
	}
	selectorBytes = append(selectorBytes, '\n')
	if err := ctx.Err(); err != nil {
		return Result{Failure: &Failure{Stage: "generation-context-before-selector", Code: CodePublicationFailed, Cleanup: false, AtomicRename: true, cause: err}, Partial: partial}
	}
	publishedSelector := p.publishContext(ctx, Request{Root: root, Selector: selectorPath, Bytes: selectorBytes, ArtifactSchemaID: "lsp-trace.generation-selector.v1"}, ops)
	partial.SelectorCommitted = immutableInstalled(publishedSelector)
	if publishedSelector.Failure != nil {
		publishedSelector.Partial = partial
		return publishedSelector
	}
	partial.SelectorCommitted = true
	if err := ctx.Err(); err != nil {
		return Result{Failure: &Failure{Stage: "generation-context-after-selector", Code: CodePublicationFailed, Cleanup: false, AtomicRename: true, cause: err}, Partial: partial}
	}
	if checked, err := root.SyncDirectory(); err != nil || !checked {
		return Result{Failure: failure("root-sync", CodePublicationFailed, false, true, errors.Join(err, errors.New("root directory sync unverified"))).Failure, Partial: partial}
	}
	publishedArtifact.Receipt.Generation = generation
	publishedArtifact.Receipt.VerificationSelector = selectorPath
	publishedArtifact.Receipt.PublicationMechanism = VerifiedGenerationMechanism
	publishedArtifact.Partial = partial
	return publishedArtifact
}

func immutableInstalled(result Result) bool {
	return result.Receipt != nil || result.Failure != nil && result.Failure.AtomicRename
}

func existingVerifiedGeneration(root *Root, generation, selectorPath string, artifact []byte) error {
	return existingVerifiedGenerationContext(context.Background(), root, generation, selectorPath, artifact, immutablePublicationOps{})
}

func existingVerifiedGenerationContext(ctx context.Context, root *Root, generation, selectorPath string, artifact []byte, ops immutablePublicationOps) error {
	retained, err := readGenerationSelector(ctx, root, generation+"/artifact.json", int64(len(artifact))+1, ops)
	if err != nil || !bytes.Equal(retained, artifact) {
		return errors.Join(errors.New("existing verified generation artifact mismatch"), err)
	}
	receipt, err := readGenerationSelector(ctx, root, generation+"/receipt.json", 1<<20, ops)
	if err != nil {
		return errors.Join(errors.New("existing verified generation receipt mismatch"), err)
	}
	if err := verification.VerifyReceipt(retained, receipt); err != nil {
		return errors.Join(errors.New("existing verified generation receipt mismatch"), err)
	}
	selector, err := readGenerationSelector(ctx, root, selectorPath, 4096, ops)
	if err != nil {
		return err
	}
	decoded, err := verification.DecodeSelector(selector)
	if err != nil || decoded.Generation != generation {
		return errors.Join(errors.New("existing verified generation selector mismatch"), err)
	}
	return ctx.Err()
}

func readGenerationSelector(ctx context.Context, root *Root, selector string, limit int64, ops immutablePublicationOps) (raw []byte, err error) {
	if err = storageContextError(ctx); err != nil {
		return nil, err
	}
	if limit < 1 {
		return nil, errors.New("positive selector byte limit required")
	}
	t, err := existingTarget(root, selector, false, ops.closeParent)
	if err != nil {
		return nil, err
	}
	defer func() {
		if t.owned {
			err = errors.Join(err, ops.closeParent(t.parent))
		}
		err = errors.Join(err, ctx.Err())
		if err != nil {
			raw = nil
		}
	}()
	raw, err = readPublishedContext(ctx, t.parent, t.name, uint64(limit), ops)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("selector byte limit invalid")
	}
	return raw, nil
}

func syncGeneration(root *Root, generation string) (checked bool, err error) {
	if root == nil || root.handle == nil {
		return false, errors.New("publication root is closed")
	}
	before, err := root.handle.Lstat(generation)
	if err != nil || before.Mode()&os.ModeSymlink != 0 || !before.IsDir() {
		return false, errors.Join(errors.New("verified generation is not a no-follow directory"), err)
	}
	file, err := root.handle.Open(generation)
	if err != nil {
		return false, err
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			checked = false
		}
	}()
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) {
		return false, errors.Join(errors.New("verified generation identity changed"), err)
	}
	return syncDirectory(file)
}
