//go:build darwin || linux

package applicationinventory

import (
	dw "lsp-trace/internal/describeworker"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
)

// The durable publisher emits four historical artifacts and, on opted-in
// discovery runs, inventory.json. Both closed manifests fit 2048 bytes;
// this is not a limit on semantic replies or arbitrary PublishV3 callers.
const durableManifestUpper = 2048

// Immutable, acceptance-bound completion plan. Each entry is an outer slice;
// inner reservations spend that slice, never the outer ledger a second time.
// Cursor movement and Used/Work/Packets movement occur in the same head CAS.
// reviewerFundingFixture is an issuance-bound stage requirement, not an artifact quote.
type reviewerFundingFixture struct{ Reviewer, Result uint64 }

type durableCompletionPlan struct {
	DurableWait            bool                    `json:",omitempty"`
	StagedDescribe         bool                    `json:",omitempty"`
	ReviewerFundingFixture *reviewerFundingFixture `json:",omitempty"`
	PortableDiscovery      bool                    `json:",omitempty"`
	Version                string
	Stages                 []uint64
	OrdinaryV1Review       *fixtureReviewBinding `json:",omitempty"`
	OrdinaryV1Upper        int                   `json:",omitempty"`
	StreamUpper            int                   `json:",omitempty"`
	CommitmentReview       bool                  `json:",omitempty"`
	StateUpper             uint64
	PreparationUsed        uint64
	PreparationPackets     uint64 `json:",omitempty"`
	// Staged admission inputs: only unspent future bounds may tighten.
	Inputs                   []int
	Payloads                 []uint64
	Adapters                 []int
	Manifest                 uint64
	Limits                   dw.SuppliedResponseLimits
	InitialStateBytes        int
	BaseUpper, ProposedUpper int
}

// An unpayable forecast is never an allocation. Only a later length-bound
// quote can replace it before the corresponding task becomes current.
const overStepQuote = durableRunLimit + 1

func (p *durableCompletionPlan) fundDiscoveryProjection(incremental bool) error {
	return p.fundDiscoveryView(incremental, p.ProposedUpper, 0)
}
func (p *durableCompletionPlan) fundDiscoveryView(incremental bool, proposalUpper int, reopen uint64) error {
	return p.fundDiscoveryViewWithin(incremental, proposalUpper, reopen, durableRunLimit)
}

func (p *durableCompletionPlan) fundDiscoveryViewWithin(incremental bool, proposalUpper int, reopen, limit uint64) error {
	n := len(p.Stages)
	if n < 3 || p.ProposedUpper <= 0 || p.ProposedUpper > 8<<20 || proposalUpper < 1 || proposalUpper > 8<<20 || p.PortableDiscovery {
		return ErrDurableInventory
	}
	// Match the projection debit: the funded view read replaces the in-memory proposal.
	proposal := uint64(proposalUpper)
	if reopen != 0 {
		proposal = reopen
	}
	review, ok := sumWithin(limit, p.Stages[n-2], proposal, uint64(p.ProposedUpper), localInventoryBytes)
	if !ok {
		if !incremental || limit != durableRunLimit {
			return ErrDurableInventory
		}
		review = overStepQuote
	}
	result, ok := sumWithin(limit, p.Stages[n-1], 8*localInventoryBytes)
	if !ok {
		if !incremental || limit != durableRunLimit {
			return ErrDurableInventory
		}
		result = overStepQuote
	}
	p.Stages[n-2], p.Stages[n-1], p.PortableDiscovery = review, result, true
	return nil
}

// Only the disposable four-range synthetic route opts in. The measured v1
// fixture was 16298 bytes; 24 KiB is an experiment ceiling, not a catalog
// bound. The first streaming pass checks the actual size before publication.
const ordinaryV1SyntheticUpper = 24 << 10

func ordinaryV1ProjectionQuote(upper int) uint64 {
	return streamProjectionQuote(upper) + 2*uint64(upper) // include the disposable parity oracle
}

func ordinaryV1ResultQuote(upper int) uint64 {
	return 8*uint64(upper) + portableWindow
}

func (p *durableCompletionPlan) fundOrdinaryV1(upper int) error {
	n := len(p.Stages)
	if !p.ordinaryFixtureUpperValid(upper) || !p.PortableDiscovery || p.CommitmentReview || n < 2 ||
		p.Stages[n-2] == overStepQuote || p.Stages[n-2] < localInventoryBytes ||
		p.Stages[n-1] == overStepQuote || p.Stages[n-1] < 8*localInventoryBytes {
		return ErrDurableInventory
	}
	reviewer, ok := capacitySum(p.Stages[n-2]-localInventoryBytes, uint64(upper))
	result, fits := capacitySum(p.Stages[n-1]-8*localInventoryBytes, ordinaryV1ResultQuote(upper))
	if !ok || !fits {
		return ErrDurableInventory
	}
	p.Stages[n-2], p.Stages[n-1], p.OrdinaryV1Upper = reviewer, result, upper
	return nil
}

// CompletionQuoteRefusal is a lower bound on future reservations alone, not a
// debit or the total spent by the caller. No next task has been issued.
type CompletionQuoteRefusal struct{ Required, Limit uint64 }

func (*CompletionQuoteRefusal) Error() string { return "COMPLETION_STAGES_EXCEED_RUN_LIMIT" }
func (*CompletionQuoteRefusal) Unwrap() error { return ErrDurableInventory }

func capacitySum(xs ...uint64) (uint64, bool) { return sumWithin(durableRunLimit, xs...) }

func sumWithin(limit uint64, xs ...uint64) (uint64, bool) {
	var n uint64
	for _, x := range xs {
		if x > limit-n {
			return 0, false
		}
		n += x
	}
	return n, true
}

// quoteDurableCompletion uses only already-owned scalar lengths. The initial
// state contains the whole census, including unprepared dispositions. Additional
// state consists of <=P description references, three catalog references, fixed
// report counters/statuses and bounded disposition text. Per lead, a new
// description reference (<128 bytes) plus closed disposition changes (<128)
// fit256; 4096 covers three catalog refs, fixed counters/stages, publication
// accounting strings and catalog digest. Existing census/policy bytes persist.
func quoteDurableCompletion(refs []publication.StoredObject, stateBytes int, manifest uint64, limits dw.SuppliedResponseLimits, sealPayloads []uint64) (durableCompletionPlan, error) {
	return quoteDurableCompletionBounds(refs, stateBytes, manifest, limits, sealPayloads, nil)
}

func quoteDurableCompletionBounds(refs []publication.StoredObject, stateBytes int, manifest uint64, limits dw.SuppliedResponseLimits, sealPayloads []uint64, adapters []int) (durableCompletionPlan, error) {
	return completionBounds(refs, stateBytes, manifest, limits, sealPayloads, adapters, false)
}

// describeStageWork prices a single Describe operation. Catalog construction,
// when needed, is a separate operation; it is not part of every Describe.
func describeStageWork(stateIO, inputBytes, evidenceBytes uint64, limits dw.SuppliedResponseLimits) uint64 {
	return stateIO + 6*inputBytes + 16384 + uint64(limits.MaxAdapterBytes)*12 + uint64(limits.MaxSemanticBytes)*24 + 32768 + evidenceBytes + 1
}

// firstDescribePlan binds the first active slot, retaining only the measured
// lengths of later inputs. Empty slots are gaps, not zero-length tasks.
func firstDescribePlan(refs []publication.StoredObject, cursor int, input publication.StoredObject, stateBytes int, limits dw.SuppliedResponseLimits) (durableCompletionPlan, error) {
	bad := durableCompletionPlan{}
	if len(refs) > 10000 || cursor < 0 || cursor >= len(refs) || !input.Valid() || refs[cursor] != input || stateBytes <= 0 || stateBytes > 8<<20 || !limits.Valid() {
		return bad, ErrDurableInventory
	}
	state := uint64(stateBytes) + uint64(len(refs))*256 + 4096
	if state > 8<<20 {
		return bad, ErrDurableInventory
	}
	inputs := make([]int, len(refs))
	for i, r := range refs {
		if r == (publication.StoredObject{}) {
			continue
		}
		if i < cursor || !r.Valid() || r.Bytes > 8<<20 {
			return bad, ErrDurableInventory
		}
		inputs[i] = r.Bytes
	}
	evidence := uint64(input.Bytes) + uint64(limits.MaxAdapterBytes) + 2048
	if evidence > 8<<20 {
		return bad, ErrDurableInventory
	}
	stage := describeStageWork(16*state+65536+durablePlanningQuote(len(refs)), uint64(input.Bytes), evidence, limits)
	if stage > durableRunLimit {
		return bad, ErrDurableInventory
	}
	return durableCompletionPlan{StagedDescribe: true, Version: durableQuoteVersion, PortableDiscovery: true, Inputs: inputs, Stages: []uint64{stage}, StateUpper: state, Limits: limits, InitialStateBytes: stateBytes}, nil
}

func completionBounds(refs []publication.StoredObject, stateBytes int, manifest uint64, limits dw.SuppliedResponseLimits, sealPayloads []uint64, adapters []int, incremental bool) (durableCompletionPlan, error) {
	return completionBoundsWithin(refs, stateBytes, manifest, limits, sealPayloads, adapters, incremental, durableRunLimit)
}

func completionBoundsWithin(refs []publication.StoredObject, stateBytes int, manifest uint64, limits dw.SuppliedResponseLimits, sealPayloads []uint64, adapters []int, incremental bool, stageLimit uint64) (durableCompletionPlan, error) {
	bad := func() (durableCompletionPlan, error) { return durableCompletionPlan{}, ErrDurableInventory }
	if adapters != nil && len(adapters) != len(refs) {
		return bad()
	}
	if len(sealPayloads) != len(refs) || len(refs) > 10000 || stateBytes <= 0 || stateBytes > 8<<20 || manifest > durableRunLimit || !limits.Valid() {
		return bad()
	}
	state := uint64(stateBytes) + uint64(len(refs))*256 + 4096
	if state > 8<<20 {
		return bad()
	}
	p := uint64(0)
	sum := uint64(0)
	payloadSum := uint64(0)
	ds := make([]uint64, 0, len(refs))
	ins := make([]uint64, 0, len(refs))
	for i, r := range refs {
		if !r.Valid() {
			if r != (publication.StoredObject{}) || sealPayloads[i] != 0 {
				return bad()
			}
			continue
		}
		if r.Bytes > 8<<20 {
			return bad()
		}
		// Evidence retains the original unit/request/selector. New response JSON is
		// bounded by the canonical outer adapter plus HOST (already in input) and
		// 2048 bytes of closed response/evidence metadata, including all four
		// legal citation handles in each of five categories. Input's accounting
		// and retention-only fields are extra slack, not removed from storage.
		// HOST appears once in retained input and once in the response. The input
		// also already contains selector, unit and request; none is duplicated.
		adapter := limits.MaxAdapterBytes
		if adapters != nil {
			adapter = adapters[i]
		}
		if adapter < 1 || adapter > limits.MaxAdapterBytes {
			return bad()
		}
		d := uint64(r.Bytes) + uint64(adapter) + 2048
		if d > 8<<20 {
			return bad()
		}
		var ok bool
		sum, ok = capacitySum(sum, d)
		if !ok {
			return bad()
		}
		if sealPayloads[i] == 0 || sealPayloads[i] > 8<<20 {
			return bad()
		}
		reduction := uint64(limits.MaxAdapterBytes - adapter)
		if sealPayloads[i] <= reduction {
			return bad()
		}
		payloadSum, ok = capacitySum(payloadSum, sealPayloads[i]-reduction)
		if !ok {
			return bad()
		}
		ds = append(ds, d)
		ins = append(ins, uint64(r.Bytes))
		p++
	}
	// Incremental replanning has actual adapter lengths. The bounded input
	// table, catalog byte limit, and per-operation grant still apply.
	if p > 100 && !(incremental && adapters != nil) {
		return bad()
	}
	// Closed catalog keys/statuses/digests plus maximum escaped256-byte actor
	// fit4096; all evidence JSON is counted separately (no identity copies).
	base := sum + 4096
	// Groups are nonempty and membership is unique, hence group count <=P.
	// All variable decision strings have a six-byte JSON escape upper. Decision
	// raw input remains capped at64KiB; do not reduce parsing reservations.
	groupStrings := min(uint64(65536), p*8448+4352+p*256)
	// Per unique member/group: quoted71-byte member ID plus closed group
	// keys/punctuation fit256. Additional predecessor and collection punctuation
	// fit1024; variable strings retain their full sixfold escape bound.
	grown := base + 6*groupStrings + p*256 + 1024
	if grown > 8<<20 {
		return bad()
	}
	// Match sealNativeV3's operand, not the entire enclosing evidence JSON.
	seal := 24*payloadSum + p*32768 + 16384
	// JSON decoding can replace each invalid UTF-8 byte by a three-byte rune.
	// Sealing charges decoded strings, unlike canonical encoding's6x raw bound
	// above. Keep12x and field limits; do not narrow accepted decision grammar.
	groupSeal := seal + 12*min(uint64(3*65536), p*8448) + p*1024
	// Two bounded census passes and an N-entry map of existing <=256-byte IDs:
	// duplicate hashing/comparison, status/reference checks and fixed run-ID work.
	// Ordinary reopen does not read or compare historical preparations.
	ownerCheck := uint64(len(refs))*1024 + 4096
	reopenDescriptions := 6*sum + p*16384 + ownerCheck
	evidenceCopies := 2*sum + p*4096
	stateIO := 16*state + 65536 + durablePlanningQuote(len(refs)) // state IO plus charged staged quote construction
	baseBuild := reopenDescriptions + p*4096 + 4096 + evidenceCopies + seal + base + 1
	plan := durableCompletionPlan{Version: durableQuoteVersion, StateUpper: state, Stages: []uint64{}, Inputs: make([]int, len(refs)), Payloads: append([]uint64(nil), sealPayloads...), Adapters: make([]int, len(refs)), Manifest: manifest, Limits: limits, InitialStateBytes: stateBytes, BaseUpper: int(base), ProposedUpper: int(grown)}
	for i, r := range refs {
		plan.Inputs[i] = r.Bytes
		plan.Adapters[i] = limits.MaxAdapterBytes
		if adapters != nil {
			plan.Adapters[i] = adapters[i]
		}
	}
	for i, in := range ins {
		q := describeStageWork(stateIO, in, ds[i], limits)
		if i == len(ins)-1 {
			q += baseBuild
		}
		if !incremental && q > durableRunLimit {
			return bad()
		}
		plan.Stages = append(plan.Stages, q)
	}
	group := stateIO + 8*base + 16384 + 16*65536 + 16384 + groupSeal + grown + 1
	// Review: reopen proposal, bounded review/decision decoding, reseal and copy;
	// reopen descriptions and reconcile; publish four artifacts with full readback;
	// retain/read actual publication manifest; save the next state.
	report := state
	outputs := base + 2*grown + report
	review := stateIO + 8*grown + 16384 + 24*65536 + 20480 + groupSeal + grown + 1 +
		reopenDescriptions + uint64(len(refs))*192 + p*1024 + 8192 +
		9*grown + 4097 + evidenceCopies + manifest + 2*grown + 32768 +
		4*(outputs+16384) + 16384 + 8*durableManifestUpper
	result := 8*outputs + 8*durableManifestUpper
	plan.Stages = append(plan.Stages, group, review, result)
	if incremental {
		for i, n := range plan.Stages {
			if n > stageLimit {
				plan.Stages[i] = overStepQuote
			}
		}
		return plan, nil
	}
	if _, ok := capacitySum(plan.Stages...); !ok {
		// The stage count and every operand were bounded above. Report the actual
		// protected-byte deficit, not a malformed-input refusal.
		var protected uint64
		for _, stage := range plan.Stages {
			protected += stage
		}
		return durableCompletionPlan{}, &CompletionQuoteRefusal{Required: protected, Limit: durableRunLimit}
	}
	return plan, nil
}

func (h durableInventoryHead) protectedCapacity() (uint64, uint64, bool) {
	p := h.Completion
	if h.SuccessorReserve > durableRunLimit || h.SuccessorPackets > completionPacketWindow {
		// A large escrow is valid only for the specific bounded successor
		// from which it was computed, not an arbitrary head-supplied amount.
		if h.durableDescribeWait() {
			reserve, packets, err := successorEscrow(h)
			if err != nil || reserve != h.SuccessorReserve || packets != h.SuccessorPackets {
				return 0, 0, false
			}
		} else {
			return 0, 0, false
		}
	}
	if h.SuccessorReserve > h.forecastLimit() {
		return 0, 0, false
	}
	shape := len(p.Stages) >= 3 && len(p.Stages) <= 103
	if p.DurableWait && !p.StagedDescribe && h.durableDescribeWait() {
		active := 0
		for _, n := range p.Inputs {
			if n > 0 {
				active++
			}
		}
		shape = len(p.Inputs) <= 10000 && len(p.Stages) == active+3
	}
	if p.StagedDescribe {
		shape = h.stagedDescribeValid()
	}
	if p.Version != durableQuoteVersion || !shape || p.StateUpper == 0 || p.StateUpper > 8<<20 || h.CompletionCursor < 0 || h.CompletionCursor > len(p.Stages) {
		return 0, 0, false
	}
	for i, q := range p.Stages {
		if h.incremental() && i >= h.CompletionCursor && q == overStepQuote {
			continue
		}
		if q == 0 || q > h.forecastLimit() {
			return 0, 0, false
		}
	}
	stages := p.Stages[h.CompletionCursor:]
	if h.incremental() {
		if h.Status == "CLAIMED" {
			stages = nil
		} else if len(stages) > 0 {
			stages = stages[:1]
		}
	}
	n, ok := sumWithin(h.forecastLimit(), stages...)
	delivery, packets, valid := h.deliveryRemaining()
	n, summed := sumWithin(h.forecastLimit(), n, delivery, h.SuccessorReserve)
	if h.ReviewGate != nil && !h.ReviewGate.Claimed {
		var fits bool
		n, fits = sumWithin(h.forecastLimit(), n, reviewActivationQuote)
		summed = summed && fits
		packets++
	}
	return n, uint64(len(stages)) + packets + h.SuccessorPackets, ok && valid && summed
}

func (h durableInventoryHead) stagedDescribeValid() bool {
	p := h.Completion
	if len(p.Adapters) != len(p.Inputs) || len(p.Payloads) != len(p.Inputs) {
		return false
	}
	if !h.incremental() || h.Schema != discoveryInventoryHeadVersion || !p.PortableDiscovery || !p.Limits.Valid() || h.Phase != "Describe" || h.Role != "interpreter" || !h.Input.Valid() || h.Sequence < 1 || len(p.Inputs) > 10000 {
		return false
	}
	n := len(p.Stages)
	if !(n == h.Sequence || h.Status == "CLAIMED" && n == h.Sequence+1) {
		return false
	}
	ordinal := 0
	matched := false
	for _, size := range p.Inputs {
		if size < 0 || size > 8<<20 {
			return false
		}
		if size != 0 {
			ordinal++
			if ordinal == h.Sequence {
				matched = size == h.Input.Bytes
			}
		}
	}
	return matched && (h.Status == "READY" || h.Status == "CLAIMED")
}

func (h durableInventoryHead) completionValid() bool {
	if upper := h.Completion.OrdinaryV1Upper; upper != 0 && (!h.Completion.ordinaryFixtureUpperValid(upper) || (upper != ordinaryV1SyntheticUpper && h.Completion.OrdinaryV1Review == nil) || !h.incremental() || !h.Completion.PortableDiscovery || h.Completion.CommitmentReview) {
		return false
	}
	if q := h.Completion.OrdinaryV1Review; q != nil && (!q.valid() || h.Completion.OrdinaryV1Upper == 0 || h.Completion.ReviewerFundingFixture == nil || len(h.Completion.Inputs) != 8 || len(h.Completion.Stages) != 11 || (h.Phase != "Reviewer" && h.Phase != "Published")) {
		return false
	}
	if h.Completion.CommitmentReview != (h.Completion.StreamUpper > 0) || h.Completion.StreamUpper < 0 || h.Completion.StreamUpper > h.Completion.BaseUpper || h.Completion.CommitmentReview && (!h.incremental() || !h.Completion.PortableDiscovery) {
		return false
	}
	if !h.validReviewActivation() {
		return false
	}
	if h.FolderPrep != nil {
		return h.preparationValid()
	}
	if h.Completion.PortableDiscovery && h.Schema != discoveryInventoryHeadVersion {
		return false
	}
	if (h.RetainedInput != nil || h.MixedAdmission != nil || h.MixedDescribe != nil) && h.Schema != retainedAcquisitionHeadVersion {
		return false
	}
	if ownedPhase(h) {
		return ownedHeadValid(h)
	}
	n, packets, ok := h.protectedCapacity()
	if !ok {
		return false
	}
	spent, valid := capacitySum(h.Completion.Stages[:h.CompletionCursor]...)
	floor, validFloor := capacitySum(h.Completion.PreparationUsed, spent, h.DeliverySpent)
	if h.incremental() {
		if !h.validLimits() {
			return false
		}
		floor = pastCharges(h)
		valid, validFloor = true, true
	}
	if is.InventoryConnectedHead(h.Schema) {
		validFloor = h.Completion.PreparationUsed <= h.runLimit() && spent <= h.runLimit()-h.Completion.PreparationUsed && h.DeliverySpent <= h.runLimit()-h.Completion.PreparationUsed-spent
		if validFloor {
			floor = h.Completion.PreparationUsed + spent + h.DeliverySpent
		}
		if !connectedSemanticValid(h) {
			return false
		}
	}
	if !valid || !validFloor || h.Used < floor || h.Work != h.Used*32 || h.Packets < h.Completion.PreparationPackets || h.Packets-h.Completion.PreparationPackets < uint64(h.CompletionCursor)+activationPackets(h) {
		return false
	}
	if !ok || !h.validLimits() || n > h.remainingBytes() || h.Work > h.workLimit() || n > (h.workLimit()-h.Work)/32 || !h.packetAdmission(packets) || uint64(h.State.Bytes) > h.Completion.StateUpper {
		return false
	}
	expected := h.Sequence - 1
	if h.Status == "CLAIMED" {
		expected++
	}
	if h.Phase == "Published" {
		return h.Sequence == len(h.Completion.Stages) && (h.CompletionCursor == expected || h.CompletionCursor == expected+1)
	}
	if h.Completion.StagedDescribe {
		return h.CompletionCursor == expected
	}
	if h.CompletionCursor != expected || h.Sequence >= len(h.Completion.Stages) {
		return false
	}
	p := len(h.Completion.Stages) - 3
	switch h.Phase {
	case "Describe":
		return h.Sequence <= p
	case "GroupDecision":
		return h.Sequence == p+1
	case "Reviewer":
		return h.Sequence == p+2
	}
	return false
}
