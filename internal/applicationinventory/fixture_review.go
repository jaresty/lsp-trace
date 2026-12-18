//go:build darwin || linux

package applicationinventory

import (
	"crypto/sha256"
	"encoding/json"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
)

const fixtureReviewAnswerLimit = 4096

func validOrdinaryFixtureUpper(n int) bool { return n > 0 && n <= localInventoryBytes }

type fixtureReviewBinding struct {
	Bytes           int
	Digest          [sha256.Size]byte
	SizingAllowance int `json:",omitempty"`
	RawMax          int `json:",omitempty"`
}

// A checked sizing allowance belongs to the frozen dense fixture review
// binding, not to the general encoder or the legacy synthetic arms.
func (p durableCompletionPlan) ordinaryFixtureUpperValid(n int) bool {
	q := p.OrdinaryV1Review
	if q == nil || q.SizingAllowance == 0 {
		return validOrdinaryFixtureUpper(n)
	}
	return q.valid() && p.PortableDiscovery && !p.CommitmentReview &&
		len(p.Inputs) == 8 && len(p.Stages) == 11 &&
		p.ProposedUpper > 0 && p.ProposedUpper <= 8<<20 &&
		q.SizingAllowance <= 6*p.ProposedUpper && q.RawMax <= n/6 &&
		validFixtureSizingBytes(n, q.SizingAllowance)
}

func (q fixtureReviewBinding) valid() bool {
	return q.Bytes > 0 && q.Bytes <= fixtureReviewAnswerLimit && q.Digest != [sha256.Size]byte{} && q.RawMax >= 0 && (q.SizingAllowance == 0 || q.RawMax <= q.SizingAllowance/6)
}

// Fixture-only canonical bytes. The reviewed label and fixed text match the
// synthetic singleton fixture; membership is copied from the frozen proposal.
func fixtureReviewAnswer(frozen cat.NativeCatalogWireV3, reviewer string) ([]byte, error) {
	const reason = "synthetic singleton to exercise provisional publication; no feature claim"
	if frozen.Revision == "" || reviewer == "" || len(frozen.Groups) != 1 {
		return nil, ErrDurableInventory
	}
	g := frozen.Groups[0]
	if g.ID != "local" || g.Label != "proposed" || g.Reason != reason || len(g.Members) != 1 || g.Members[0] == "" {
		return nil, ErrDurableInventory
	}
	g.Label = "reviewed"
	raw, err := json.Marshal(cat.NativeDecisionV3{Predecessor: frozen.Revision, Actor: reviewer, Reason: "separate review", Affected: []string{g.ID}, Groups: []cat.NativeGroupV3{g}})
	if err != nil || len(raw) > fixtureReviewAnswerLimit {
		return nil, ErrDurableInventory
	}
	return raw, nil
}

func LauncherFixtureReviewAnswer(frozen cat.NativeCatalogWireV3, reviewer string) ([]byte, error) {
	return fixtureReviewAnswer(frozen, reviewer)
}

func bindFixtureReview(frozen cat.NativeCatalogWireV3, reviewer string) (*fixtureReviewBinding, error) {
	raw, err := fixtureReviewAnswer(frozen, reviewer)
	if err != nil {
		return nil, err
	}
	return &fixtureReviewBinding{Bytes: len(raw), Digest: sha256.Sum256(raw)}, nil
}

// No proposal, catalog, view, state or payload decoding on the unpaid side.
func fixtureReviewPreclaim(h durableInventoryHead, raw []byte) bool {
	q := h.Completion.OrdinaryV1Review
	if h.Phase != "Reviewer" || q == nil {
		return true
	}
	// The binding authenticates exact fixture text; a forecast is not authority
	// to refuse an observational semantic claim. Keep legacy funding separate.
	return q.valid() && len(raw) == q.Bytes && (h.observationalSemantic() || reviewerFundingFits(h)) && sha256.Sum256(raw) == q.Digest
}

// The native evidence carries the exact JSON from the checked admitted object.
// Freeze its maximum from the proposal, not from either projection pass.
func fixtureAdmittedRawMax(frozen cat.NativeCatalogWireV3) (int, error) {
	if len(frozen.Evidence) != 8 {
		return 0, ErrDurableInventory
	}
	maxBytes := 0
	for _, ev := range frozen.Evidence {
		if len(ev.MixedTrace) == 0 || cat.NativeDigestV3(ev.MixedTrace) != ev.Unit.ID {
			return 0, ErrDurableInventory
		}
		maxBytes = max(maxBytes, len(ev.MixedTrace))
	}
	return maxBytes, nil
}
func (p durableCompletionPlan) fixtureRawMax() int {
	if p.OrdinaryV1Review == nil {
		return 0
	}
	return p.OrdinaryV1Review.RawMax
}
