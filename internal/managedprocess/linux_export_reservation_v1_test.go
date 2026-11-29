package managedprocess

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Explicit closed fixture funding; no constructor defaults or production weights.
func exportFixtureConfigV1(attempts uint64) linuxExportFixtureV1 {
	storage, ok := linuxExportStorageV1(attempts)
	if !ok {
		panic("invalid fixture capacity")
	}
	q := linuxExportQuoteV1(linuxExportCoordinatedV1).values()
	h := linuxExportHistoryQuoteV1().values()
	for i := range q {
		h[i] += attempts * q[i]
	}
	return linuxExportFixtureV1{Version: linuxExportVersionV1, Attempts: attempts, StorageBytes: storage, Operations: linuxExportOperationsFromV1(h), Generation: 1, Policy: 1}
}
func exportFixtureV1(t *testing.T, n uint64) (*privateProviderWindow, *Process) {
	t.Helper()
	m := &Manager{available: true, linuxCandidate: true}
	b := &privateProviderWindow{ctx: context.Background(), manager: m, profile: m.PrivateProviderWindowProfile(), deadline: time.Now().Add(time.Hour)}
	if err := b.configureLinuxExportsV1(exportFixtureConfigV1(n)); err != nil {
		t.Fatal(err)
	}
	p := &Process{privateWindow: b}
	if !b.bindLinuxExportProcessV1(p) {
		t.Fatal("bind")
	}
	return b, p
}

type exportContextSpyV1 struct {
	context.Context
	done  chan struct{}
	calls int
}

func (c *exportContextSpyV1) Done() <-chan struct{} { c.calls++; return c.done }
func (*exportContextSpyV1) Err() error              { panic("RESERVATION_CONTEXT_CALLBACK") }
func TestLinuxExportV1CancellationChannel(t *testing.T) {
	m := &Manager{available: true, linuxCandidate: true}
	ctx := &exportContextSpyV1{Context: context.Background(), done: make(chan struct{})}
	b := &privateProviderWindow{ctx: ctx, manager: m, profile: m.PrivateProviderWindowProfile(), deadline: time.Now().Add(time.Hour)}
	if err := b.configureLinuxExportsV1(exportFixtureConfigV1(2)); err != nil {
		t.Fatal(err)
	}
	p := &Process{privateWindow: b}
	if !b.bindLinuxExportProcessV1(p) {
		t.Fatal("bind")
	}
	binding := p.linuxExportBindingV1(linuxExportWaitV1, 1)
	g, err := b.reserveLinuxExportV1(binding, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	close(ctx.done)
	if _, err := b.reserveLinuxExportV1(binding, time.Time{}); err != errLinuxExportV1 {
		t.Fatal("CANCELLED_NEW_RESERVATION")
	}
	if !g.consume(binding, linuxExportChildV1) || ctx.calls != 1 {
		t.Fatal("CANCELLED_RESERVED_WORK_OR_CALLBACK")
	}
}

func TestLinuxExportV1CopiedHandle(t *testing.T) {
	b, p := exportFixtureV1(t, 1)
	binding := p.linuxExportBindingV1(linuxExportWaitV1, 1)
	g, e := b.reserveLinuxExportV1(binding, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	copy := g
	if !g.consume(binding, linuxExportChildV1) {
		t.Fatal("first consume")
	}
	if copy.consume(binding, linuxExportChildV1) {
		t.Fatal("COPY_REPLAY_ACCEPTED")
	}
}
func TestLinuxExportV1IdentityBeforeConsume(t *testing.T) {
	for _, which := range []string{"issuer", "process", "generation", "policy", "profile", "kind", "quote"} {
		t.Run(which, func(t *testing.T) {
			b, p := exportFixtureV1(t, 1)
			other, _ := exportFixtureV1(t, 1)
			binding := p.linuxExportBindingV1(linuxExportWaitV1, 1)
			g, e := b.reserveLinuxExportV1(binding, time.Now())
			if e != nil {
				t.Fatal(e)
			}
			bad := binding
			switch which {
			case "issuer":
				bad.issuer = other
			case "process":
				bad.process = &Process{}
			case "generation":
				bad.generation++
			case "policy":
				bad.policy++
			case "profile":
				bad.profile.StderrRetention++
			case "kind":
				bad.kind = linuxExportReconcileV1
			case "quote":
				bad.quote.JoinCalls++
			}
			if g.consume(bad, linuxExportChildV1) {
				t.Fatal("WRONG_IDENTITY_ACCEPTED")
			}
			if !g.consume(binding, linuxExportChildV1) {
				t.Fatal("WRONG_IDENTITY_BURNED_GRANT")
			}
		})
	}
}
func TestLinuxExportV1DeadlineAndCancellation(t *testing.T) {
	b, p := exportFixtureV1(t, 2)
	binding := p.linuxExportBindingV1(linuxExportWaitV1, 1)
	g, e := b.reserveLinuxExportV1(binding, b.deadline.Add(-time.Nanosecond))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.reserveLinuxExportV1(binding, b.deadline); e != errLinuxExportV1 {
		t.Fatal("EXPIRED_NEW_RESERVATION")
	}
	b.deadline = time.Now().Add(-time.Second)
	if !g.consume(binding, linuxExportChildV1) {
		t.Fatal("RESERVED_EXPIRED_CONSUMPTION")
	}
	b.deadline = time.Now().Add(time.Hour)
	g, e = b.reserveLinuxExportV1(binding, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	remaining := b.exports.remaining
	if !g.consume(binding, linuxExportCancelledV1) || g.consume(binding, linuxExportChildV1) {
		t.Fatal("CANCELLED_CONSUMPTION")
	}
	if b.exports.remaining != remaining || b.exports.next != 2 {
		t.Fatal("CANCEL_REFUNDED")
	}
	if _, e = b.reserveLinuxExportV1(binding, time.Now()); e != errLinuxExportV1 {
		t.Fatal("EXHAUSTION")
	}
}
func TestLinuxExportV1ConcurrentDistinct(t *testing.T) {
	const n = 24
	b, p := exportFixtureV1(t, n)
	binding := p.linuxExportBindingV1(linuxExportWaitV1, 1)
	cells := make(chan *linuxExportCellV1, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g, e := b.reserveLinuxExportV1(binding, time.Now())
			if e != nil {
				t.Error(e)
				return
			}
			cells <- g.cell
			if !g.consume(binding, linuxExportChildV1) {
				t.Error("DISTINCT_CONSUMPTION")
			}
		}()
	}
	wg.Wait()
	close(cells)
	seen := map[*linuxExportCellV1]bool{}
	for c := range cells {
		if seen[c] {
			t.Fatal("CELL_REUSED")
		}
		seen[c] = true
	}
	if len(seen) != n {
		t.Fatal("MISSING_DISTINCT_CELL")
	}
}
func TestLinuxExportV1FiniteLimits(t *testing.T) {
	for _, which := range []string{"attempts", "storage", "operations", "overflow"} {
		t.Run(which, func(t *testing.T) {
			m := &Manager{available: true, linuxCandidate: true}
			b := &privateProviderWindow{ctx: context.Background(), manager: m, profile: m.PrivateProviderWindowProfile(), deadline: time.Now().Add(time.Hour)}
			c := exportFixtureConfigV1(1)
			switch which {
			case "attempts":
				c.Attempts = 0
			case "storage":
				c.StorageBytes--
			case "operations":
				c.Operations = linuxExportHistoryQuoteV1()
				c.Operations.Captures--
			case "overflow":
				c.Attempts = ^uint64(0)
			}
			if b.configureLinuxExportsV1(c) != errLinuxExportV1 || b.exports.cells != nil {
				t.Fatal("INVALID_CONSTRUCTION_ALLOCATED")
			}
		})
	}
	for coordinate := 0; coordinate < 6; coordinate++ {
		t.Run(string(rune('a'+coordinate)), func(t *testing.T) {
			b, p := exportFixtureV1(t, 2)
			binding := p.linuxExportBindingV1(linuxExportCoordinatedV1, 1)
			exact := binding.quote.values()
			below := exact
			below[coordinate]--
			b.exports.remaining = linuxExportOperationsFromV1(below)
			if _, e := b.reserveLinuxExportV1(binding, time.Now()); e != errLinuxExportV1 || b.exports.next != 0 {
				t.Fatal("ONE_BELOW_ACCEPTED")
			}
			b.exports.remaining = binding.quote
			if _, e := b.reserveLinuxExportV1(binding, time.Now()); e != nil {
				t.Fatal("EXACT_REJECTED")
			}
		})
	}
}
func TestLinuxExportV1ParentDebitOnce(t *testing.T) {
	b, p := exportFixtureV1(t, 1)
	binding := p.linuxExportBindingV1(linuxExportCoordinatedV1, 1)
	g, e := b.reserveLinuxExportV1(binding, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	remaining := b.exports.remaining
	if g.consume(binding, linuxExportChildV1) {
		t.Fatal("CHILD_BEFORE_COORDINATION")
	}
	if !g.consume(binding, linuxExportCoordinationV1) || !g.consume(binding, linuxExportChildV1) {
		t.Fatal("STAGES_REFUSED")
	}
	if g.consume(binding, linuxExportCoordinationV1) || g.consume(binding, linuxExportChildV1) {
		t.Fatal("STAGE_REPLAY")
	}
	if b.exports.next != 1 || b.exports.remaining != remaining {
		t.Fatal("CHILD_EXTRA_DEBIT")
	}
}
