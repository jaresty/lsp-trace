package sessionruntime

import "sync"

// Copied observations share the same release. This is accounting evidence for
// the runtime currencies only, not authority to reopen a range or start a peer.
// FrameBytes and HeaderBytes are per-frame limits, not consumable balances.
type candidateRuntimeResidual struct {
	mu        sync.Mutex
	remaining PrivateDiscoveryLimits
}

// Called after session shutdown, method snapshot and diagnostic closure. Spend
// the bounded in-memory snapshot before recording it. Lack of snapshot budget
// withholds the optional balance without invalidating legacy observations.
func (w *privateDiscoveryWindow) snapshotCandidateRuntimeResidual() *candidateRuntimeResidual {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Traversal counters are observations, not transferable unused request credit.
	if w.frozenCensusTraffic {
		return nil
	}
	const retained = 256
	const work = 32 * retained
	if w.failed || w.ownedCallFailed || w.capturePreparationUncertain || !w.backendPaid || w.ctx.Err() != nil || w.remaining.RetainedBytes < retained || w.remaining.Work < work {
		return nil
	}
	if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, retained}, privateDiscoveryCharge{&w.remaining.Work, work}) {
		return nil
	}
	return &candidateRuntimeResidual{remaining: w.remaining}
}

// TakeCandidateRuntimeResidual returns the final post-cleanup balance once.
// The caller still needs a paid outer claim, a verified source-bound head and
// separate funding for durable publication. A new window must pay setup again.
func (o PrivateDiscoveryObservation) TakeCandidateRuntimeResidual() (PrivateDiscoveryLimits, bool) {
	r := o.candidateResidual
	if r == nil {
		return PrivateDiscoveryLimits{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.remaining
	r.remaining = PrivateDiscoveryLimits{}
	return v, v.Valid()
}
