package managedprocess

import (
	"context"
	"errors"
	"reflect"
	"time"
)

// This version is CLOSED: no public constructor, admission receipt, or production
// pricing is supplied. Context/timer and observer pricing remain UNRESOLVED.
const linuxExportVersionV1 = 1

var errLinuxExportV1 = errors.New("managedprocess: closed Linux export reservation unavailable")

type linuxExportKindV1 uint8

const (
	linuxExportWaitV1 linuxExportKindV1 = iota + 1
	linuxExportTeardownV1
	linuxExportReconcileV1
	linuxExportCoordinatedV1
)
const (
	linuxExportCoordinationV1 uint8 = 1 << iota
	linuxExportChildV1
	linuxExportCancelledV1
)

// Coordinates count logical operations and opaque error references, NOT bytes
// allocated by errors.Join. A capture can execute six pipe joins, one aggregate,
// one incomplete join, one delivery/truncation join, and one reap join.
// Pending settlement adds one join. History finish and propagation are prepaid.
type linuxExportOperationsV1 struct {
	Captures, JoinCalls, JoinOperands, StderrCopies, PhaseCopies, Coordinations uint64
}

func linuxExportQuoteV1(k linuxExportKindV1) linuxExportOperationsV1 {
	q := linuxExportOperationsV1{Captures: 1, JoinCalls: 6 + 1 + 1 + 1 + 1, JoinOperands: 6*2 + 2 + 2 + 4 + 2, StderrCopies: 1}
	if k != linuxExportWaitV1 {
		q.JoinCalls++
		q.JoinOperands += 2
		q.PhaseCopies = 1
	}
	if k == linuxExportCoordinatedV1 {
		q.Coordinations = 1
	}
	return q
}
func linuxExportHistoryQuoteV1() linuxExportOperationsV1 {
	// Two captures + two finish joins + one propagation join; one pending Close
	// contingency (capture + pending join). No export ticket pays for this work.
	q := linuxExportQuoteV1(linuxExportWaitV1)
	return linuxExportOperationsV1{Captures: 3, JoinCalls: 3*q.JoinCalls + 2 + 1 + 1, JoinOperands: 3*q.JoinOperands + 2*2 + 2 + 2}
}
func (q linuxExportOperationsV1) values() [6]uint64 {
	return [6]uint64{q.Captures, q.JoinCalls, q.JoinOperands, q.StderrCopies, q.PhaseCopies, q.Coordinations}
}
func linuxExportOperationsFromV1(v [6]uint64) linuxExportOperationsV1 {
	return linuxExportOperationsV1{v[0], v[1], v[2], v[3], v[4], v[5]}
}
func (q linuxExportOperationsV1) subtract(cost linuxExportOperationsV1) (linuxExportOperationsV1, bool) {
	a, b := q.values(), cost.values()
	for i := range a {
		if a[i] < b[i] {
			return q, false
		}
		a[i] -= b[i]
	}
	return linuxExportOperationsFromV1(a), true
}

// Fixture configuration is explicit and finite. StorageBytes funds only the
// actual cell backing array; it makes no all-allocation pricing claim.
type linuxExportFixtureV1 struct {
	Version      uint32
	Attempts     uint64
	StorageBytes uint64
	Operations   linuxExportOperationsV1
	Generation   uint64
	Policy       uint64
}
type linuxExportAllowanceV1 struct {
	configured         bool
	cancelled          <-chan struct{} // sampled at construction, never callback under locks
	process            *Process
	generation, policy uint64
	profile            PrivateProviderWindowProfile
	cells              []linuxExportCellV1
	next               uint64
	remaining          linuxExportOperationsV1
}
type linuxExportBindingV1 struct {
	issuer             *privateProviderWindow
	process            *Process
	generation, policy uint64
	profile            PrivateProviderWindowProfile
	kind               linuxExportKindV1
	quote              linuxExportOperationsV1
}
type linuxExportCellV1 struct {
	binding linuxExportBindingV1 // immutable after reservation publication
	stages  uint8                // protected by binding.issuer.mu; never copied into handles
}

// ReapExportGrantV1 is an opaque handle, not authority to construct a grant.
// Copies always refer to the same issuer-owned, never-reused consumption state.
type ReapExportGrantV1 struct{ cell *linuxExportCellV1 }

func linuxExportStorageV1(n uint64) (uint64, bool) {
	size := uint64(reflect.TypeFor[linuxExportCellV1]().Size())
	maxInt := uint64(^uint(0) >> 1)
	if n == 0 || size == 0 || n > maxInt/size {
		return 0, false
	}
	return n * size, true
}

// configureLinuxExportsV1 is a closed construction seam. It must precede process
// creation/publication; a second configuration cannot replenish the allowance.
func (b *privateProviderWindow) configureLinuxExportsV1(c linuxExportFixtureV1) error {
	if b == nil || b.ctx == nil {
		return errLinuxExportV1
	}
	bytes, ok := linuxExportStorageV1(c.Attempts)
	remaining, funded := c.Operations.subtract(linuxExportHistoryQuoteV1())
	if !ok || !funded || c.Version != linuxExportVersionV1 || c.StorageBytes != bytes || c.Generation == 0 || c.Policy == 0 {
		return errLinuxExportV1
	}
	cancelled := b.ctx.Done()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.exports.configured || b.manager == nil || b.ctx == nil || b.profile != b.manager.PrivateProviderWindowProfile() || !b.profile.LinuxOwnedGroupCandidate {
		return errLinuxExportV1
	}
	b.exports = linuxExportAllowanceV1{configured: true, cancelled: cancelled, generation: c.Generation, policy: c.Policy, profile: b.profile, cells: make([]linuxExportCellV1, int(c.Attempts)), remaining: remaining}
	return nil
}
func (b *privateProviderWindow) bindLinuxExportProcessV1(p *Process) bool {
	if b == nil || p == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.exports.configured || b.exports.process != nil || p.privateWindow != b {
		return false
	}
	b.exports.process = p
	return true
}
func (p *Process) linuxExportBindingV1(k linuxExportKindV1, generation uint64) linuxExportBindingV1 {
	if p == nil || p.privateWindow == nil {
		return linuxExportBindingV1{}
	}
	b := p.privateWindow
	return linuxExportBindingV1{b, p, generation, b.exports.policy, b.profile, k, linuxExportQuoteV1(k)}
}
func (b *privateProviderWindow) reserveLinuxExportV1(binding linuxExportBindingV1, now time.Time) (ReapExportGrantV1, error) {
	if b == nil {
		return ReapExportGrantV1{}, errLinuxExportV1
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Production samples acquisition time under the lock, not before waiting
	// for it. Explicit nonzero time is only the package-private pure clock seam.
	if now.IsZero() {
		now = time.Now()
	}
	a := &b.exports
	select {
	case <-a.cancelled:
		return ReapExportGrantV1{}, errLinuxExportV1
	default:
	}
	if !a.configured || binding.issuer != b || binding.process != a.process || a.process == nil || binding.generation != a.generation || binding.policy != a.policy || binding.profile != a.profile || b.profile != a.profile || b.manager == nil || b.manager.PrivateProviderWindowProfile() != a.profile || binding.kind < linuxExportWaitV1 || binding.kind > linuxExportCoordinatedV1 || binding.quote != linuxExportQuoteV1(binding.kind) || !now.Before(b.deadline) || a.next >= uint64(len(a.cells)) {
		return ReapExportGrantV1{}, errLinuxExportV1
	}
	remaining, ok := a.remaining.subtract(binding.quote)
	if !ok {
		return ReapExportGrantV1{}, errLinuxExportV1
	}
	cell := &a.cells[a.next]
	cell.binding = binding
	a.next++
	a.remaining = remaining
	return ReapExportGrantV1{cell}, nil
}
func (g ReapExportGrantV1) consume(binding linuxExportBindingV1, stage uint8) bool {
	if g.cell == nil || binding.issuer == nil {
		return false
	}
	b := binding.issuer
	b.mu.Lock()
	defer b.mu.Unlock()
	// No expiry check: a successful reservation owns this exact work for life.
	// All identity validation precedes state mutation, including cancellation.
	a := &b.exports
	if g.cell.binding != binding || binding.process != a.process || binding.generation != a.generation || binding.policy != a.policy || binding.profile != a.profile || b.profile != a.profile || b.manager == nil || b.manager.PrivateProviderWindowProfile() != a.profile || g.cell.stages&linuxExportCancelledV1 != 0 {
		return false
	}
	if stage == linuxExportCancelledV1 {
		g.cell.stages |= stage
		return true
	}
	if stage != linuxExportChildV1 && stage != linuxExportCoordinationV1 {
		return false
	}
	if stage == linuxExportCoordinationV1 && binding.kind != linuxExportCoordinatedV1 {
		return false
	}
	if stage == linuxExportChildV1 && binding.kind == linuxExportCoordinatedV1 && g.cell.stages&linuxExportCoordinationV1 == 0 {
		return false
	}
	if g.cell.stages&stage != 0 {
		return false
	}
	g.cell.stages |= stage
	return true
}
func (p *Process) reserveLinuxExportV1(k linuxExportKindV1) (ReapExportGrantV1, linuxExportBindingV1, error) {
	if p == nil || p.privateWindow == nil {
		return ReapExportGrantV1{}, linuxExportBindingV1{}, errLinuxExportV1
	}
	binding := p.linuxExportBindingV1(k, p.privateWindow.exports.generation)
	g, err := p.privateWindow.reserveLinuxExportV1(binding, time.Time{})
	return g, binding, err
}

// LinuxExportReservationBoundV1 is a read-only identity query, not admission or
// reservation. Selection must not mint authority or consume an export cell. The
// manager -> allowance lock order matches ReserveReapExportV1; no callbacks are
// invoked while holding this lock. Expiry/cancellation govern NEW reservations,
// not identity or consumption of already reserved work.
func (p *Process) LinuxExportReservationBoundV1() bool {
	if p == nil || p.linux == nil || p.privateWindow == nil {
		return false
	}
	b := p.privateWindow
	b.mu.Lock()
	defer b.mu.Unlock()
	a := &b.exports
	return a.configured && a.process == p && a.generation != 0 && a.policy != 0 &&
		b.manager != nil && a.profile.LinuxOwnedGroupCandidate &&
		a.profile == b.profile && a.profile == b.manager.PrivateProviderWindowProfile()
}

// Optional runtime interface: false for Darwin preserves its existing path.
func (p *Process) LinuxExportReservationV1() bool { return p != nil && p.linux != nil }
func (p *Process) ReserveReapExportV1(generation uint64) (ReapExportGrantV1, error) {
	if !p.LinuxExportReservationV1() || p.privateWindow == nil {
		return ReapExportGrantV1{}, errLinuxExportV1
	}
	if b := p.privateWindow; b.manager != nil && b.manager.ordinaryLinux {
		b.mu.Lock()
		defer b.mu.Unlock()
		if generation != b.exports.generation || b.exports.process != p || b.profile != b.manager.PrivateProviderWindowProfile() || b.ordinaryCleanup.cell == nil || b.ordinaryCleanupTaken {
			return ReapExportGrantV1{}, errLinuxExportV1
		}
		b.ordinaryCleanupTaken = true
		return b.ordinaryCleanup, nil
	}
	binding := p.linuxExportBindingV1(linuxExportCoordinatedV1, generation)
	g, err := p.privateWindow.reserveLinuxExportV1(binding, time.Time{})
	if err != nil || !g.consume(binding, linuxExportCoordinationV1) {
		return ReapExportGrantV1{}, errLinuxExportV1
	}
	return g, nil
}
func (p *Process) ReconcileReapGrantedV1(ctx context.Context, generation uint64, g ReapExportGrantV1) TeardownObservation {
	if p == nil {
		return deniedLinuxExportV1()
	}
	child, ok := p.linux.(interface {
		reconcileGrantedV1(context.Context, linuxExportBindingV1, ReapExportGrantV1) TeardownObservation
	})
	if !ok {
		return deniedLinuxExportV1()
	}
	return child.reconcileGrantedV1(ctx, p.linuxExportBindingV1(linuxExportCoordinatedV1, generation), g)
}
func deniedLinuxExportV1() TeardownObservation {
	return TeardownObservation{Death: DeathObservation{Kind: DeathUnknown, ExitCode: -1, Reap: ReapObservation{Kind: ReapFailed, Err: errLinuxExportV1, Evidence: "UNADMITTED_LINUX_OWNED_GROUP_CANDIDATE"}, Evidence: "UNADMITTED_LINUX_OWNED_GROUP_CANDIDATE"}}
}
