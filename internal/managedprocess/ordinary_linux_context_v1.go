package managedprocess

import (
	"context"
	"runtime"
	"time"
)

// Construction alone grants no launch. Start still requires the exact prepaid
// owner context supplied by the independently funded discovery operation.
func OrdinaryLinuxSupportedV1() bool { return runtime.GOOS == "linux" && runtime.GOARCH == "amd64" }
func NewOrdinaryLinuxSupervisorV1(options Options) (*Manager, error) {
	if !OrdinaryLinuxSupportedV1() || options.StderrLimit < 0 || options.StderrLimit > PrivateProviderStderrReadLimit {
		return nil, ErrPrivateProviderWindow
	}
	return &Manager{available: true, linuxCandidate: true, ordinaryLinux: true, options: normalizedOptions(options), factory: commandFromSpec}, nil
}

// Prepublication only: exclusive startup owns this Process, before pipes or
// goroutines. A reserved cell cannot be renewed by a second call.
func (p *Process) prepareOrdinaryCleanupV1() bool {
	if p == nil || p.privateWindow == nil {
		return false
	}
	b := p.privateWindow
	if b.ordinaryCleanup.cell != nil || b.manager == nil || !b.manager.ordinaryLinux {
		return false
	}
	binding := p.linuxExportBindingV1(linuxExportCoordinatedV1, 1)
	grant, e := b.reserveLinuxExportV1(binding, time.Time{})
	if e != nil || !grant.consume(binding, linuxExportCoordinationV1) {
		return false
	}
	b.ordinaryCleanup = grant
	return true
}

// Called only after runtime subaccount prepayment, before command construction.
// Original deadline, policy, backend and owner are immutable; a repeated bind
// returns the same owner rather than replenishing export cells or census.
func (m *Manager) OrdinaryLinuxPrepaidContextV1(ctx context.Context, p PrivateProviderWindowProfile, deadline time.Time, q OrdinaryLinuxQuoteV1) (context.Context, error) {
	expected, ok := QuoteOrdinaryLinuxV1(q.Request)
	if m == nil || ctx == nil || ctx.Err() != nil || !ok || expected != q || !m.ordinaryLinux || !m.linuxCandidate || m.localDarwin || p != m.PrivateProviderWindowProfile() || !p.Available || !p.OrdinaryLinux || uint64(p.StderrRetention) != q.Request.Input.StderrRetention {
		return nil, ErrPrivateProviderWindow
	}
	d, ok := ctx.Deadline()
	if !ok || !d.Equal(deadline) || !time.Now().Before(deadline) {
		return nil, ErrPrivateProviderWindow
	}
	m.ordinaryMu.Lock()
	defer m.ordinaryMu.Unlock()
	if b := privateProviderWindowFrom(ctx); b != nil {
		if b != m.ordinaryWindow || !b.valid(m) || !b.deadline.Equal(deadline) || b.ordinaryQuote != q || !b.exports.configured {
			return nil, ErrPrivateProviderWindow
		}
		return ctx, nil
	}
	if m.ordinaryWindow != nil {
		return nil, ErrPrivateProviderWindow
	}
	b := &privateProviderWindow{ctx: ctx, manager: m, profile: p, deadline: deadline, stderr: PrivateProviderStderrReadLimit, ordinaryQuote: q}
	if e := b.configureLinuxExportsV1(linuxExportFixtureV1{Version: linuxExportVersionV1, Attempts: q.Request.ExportAttempts, StorageBytes: q.CellStorage, Operations: linuxExportOperationsV1{Captures: q.ExportCaptures, JoinCalls: q.ExportJoins, JoinOperands: q.ExportOperands, StderrCopies: q.Request.ExportAttempts, PhaseCopies: q.Request.ExportAttempts, Coordinations: q.Request.ExportAttempts}, Generation: 1, Policy: 2}); e != nil {
		return nil, e
	}
	m.ordinaryWindow = b
	return context.WithValue(ctx, privateProviderWindowKey{}, b), nil
}
