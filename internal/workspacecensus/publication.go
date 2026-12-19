package workspacecensus

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync"

	"lsp-trace/internal/captureset"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
)

// Assembly is a one-shot capability. Its sole validated snapshot is private.
// Copies share consumption state. Even a failed or cancelled attempt consumes it.
type Assembly struct{ state *assemblyState }

type assemblyState struct {
	mu       sync.Mutex
	consumed bool
	snapshot func() (censusacquisition.WorkspaceProjection, error)
}

func NewAssembly(p censusacquisition.WorkspaceProjection) (*Assembly, error) {
	p, err := censusacquisition.CloneWorkspaceProjection(p)
	if err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	token := sha256.Sum256(canonical)
	return &Assembly{state: &assemblyState{snapshot: func() (censusacquisition.WorkspaceProjection, error) {
		raw, err := json.Marshal(p)
		if err != nil || sha256.Sum256(raw) != token {
			return censusacquisition.WorkspaceProjection{}, errors.New("workspace assembly mutation")
		}
		return censusacquisition.CloneWorkspaceProjection(p)
	}}}, nil
}

// Publisher is a trusted storage seam, not a validation callback. Adapters and
// tests may wrap the production publisher; they cannot replace assembly or
// result validation. Implementations must not retain/mutate arguments after return.
type Publisher interface {
	Publish(context.Context, captureset.ManifestV2, [][]byte) captureset.PublicationResultV2
	Verify(context.Context, string) (captureset.ManifestV2, captureset.VerificationV2, error)
	ResolveConstituent(context.Context, string, string) ([]byte, error)
}

// Publish borrows a pinned root. It never closes it, on success or failure.
// The owner must keep the root open throughout this call.
func Publish(ctx context.Context, a *Assembly, root *publication.Root) Outcome {
	return PublishWithPublisher(ctx, a, captureset.NewPublisherV2(root))
}

// PublishWithPublisher permits trusted storage adapters and failure injection.
// Production adapters must delegate to captureset.NewPublisherV2. All validation,
// capability consumption and exact readback checks remain here.
func PublishWithPublisher(ctx context.Context, a *Assembly, publisher Publisher) Outcome {
	if ctx == nil || a == nil {
		return Failure("INVALID_CAPABILITY", false, "")
	}
	s := a.state
	if s == nil {
		return Failure("CAPABILITY_REPLAY", false, "")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.consumed || s.snapshot == nil {
		return Failure("CAPABILITY_REPLAY", false, "")
	}
	s.consumed = true
	if ctx.Err() != nil {
		return Failure("CANCELLED", false, "")
	}
	p, err := s.snapshot()
	if err != nil {
		return Failure("ASSEMBLY_INVALID", false, "")
	}
	if publisher == nil {
		return Failure("INVALID_PUBLISHER", false, "")
	}
	exact := make([][]byte, len(p.Constituents))
	for i, c := range p.Constituents {
		exact[i] = bytes.Clone(c.Raw)
	}
	result := publisher.Publish(ctx, p.Manifest, exact)
	selector := captureset.CaptureSetPublicationSelectorV2(p.Manifest)
	if result.Err != nil || result.Receipt == nil || !result.Committed || result.Code != "PUBLISHED" {
		code := result.Code
		if code == "" {
			code = "PUBLICATION_FAILED"
		}
		if !result.Committed {
			selector = ""
		}
		return Failure(code, result.Committed, selector)
	}
	committedFailure := func(code string) Outcome { return Failure(code, true, selector) }
	if ctx.Err() != nil {
		return committedFailure("COMMITTED_CANCELLED")
	}
	receipt := *result.Receipt
	if receipt.FinalSelector != selector || !receipt.NamespaceAtomic || receipt.VerificationStatus != "VERIFIED" || receipt.DirectorySyncStatus != publication.DirectorySyncComplete || receipt.CloseStatus != publication.CloseComplete {
		return committedFailure("COMMITTED_VERIFICATION_FAILED")
	}
	verified, proof, err := publisher.Verify(ctx, selector)
	if err != nil || !proof.ManifestValid || !proof.ExactConstituentsVerified || !proof.OrderedSeedCarrierJoinsVerified {
		return committedFailure("COMMITTED_VERIFICATION_FAILED")
	}
	canonical, err := captureset.EncodeCanonicalV2(verified)
	if err != nil || !bytes.Equal(canonical, p.ManifestBytes) {
		return committedFailure("COMMITTED_VERIFICATION_FAILED")
	}
	for i, c := range verified.Constituents {
		raw, err := publisher.ResolveConstituent(ctx, selector, c.ImmutableSelector)
		if err != nil || !bytes.Equal(raw, p.Constituents[i].Raw) {
			return committedFailure("COMMITTED_VERIFICATION_FAILED")
		}
	}
	if ctx.Err() != nil {
		return committedFailure("COMMITTED_CANCELLED")
	}
	out := Result{SchemaVersion: ResultVersion, Status: "PUBLISHED", Completion: "BATCH_ACCOUNTING_COMPLETE_NOT_FACET_COMPLETENESS", CensusID: p.CensusID, Manifest: verified, Publication: PublicationReceipt(receipt), BundleSHA256: result.BundleSHA256, BundleByteLength: result.BundleByteLength}
	if err := ValidateResult(out); err != nil {
		return committedFailure("COMMITTED_RESULT_INVALID")
	}
	return Outcome{Result: &out}
}
