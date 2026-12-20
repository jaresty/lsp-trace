package provisionalfeaturecatalog

import (
	"context"
	"errors"
	"sync"
	"time"
)

var ErrCallerBudgetV3 = errors.New("caller inventory v3 limit or deadline")
var ErrObservationOverflowV3 = errors.New("inventory work observation arithmetic overflow")

// CallerBudgetV3 is a cumulative logical payload/copy/work allowance, not native
// credit, an OS heap bound or physical containment of callbacks. Failed attempts
// spend their reservations. Exhaustion is sticky and there are no refunds.
type CallerBudgetV3 struct {
	deniedRecordedBytes uint64
	mu                  sync.Mutex
	deadline            time.Time
	limit, spent        uint64
	semantic            time.Duration
	exhausted           bool
	dataOnly            bool
	observational       bool
	observationFailure  error
	record              func(context.Context, uint64, uint64) error
	recordCost          uint64
}

func NewCallerBudgetV3(deadline time.Time, bytes uint64) (*CallerBudgetV3, error) {
	if bytes == 0 || bytes > 64<<20 || !time.Now().Before(deadline) || time.Until(deadline) > 180*time.Second {
		return nil, ErrCallerBudgetV3
	}
	return &CallerBudgetV3{deadline: deadline, limit: bytes}, nil
}

// NewReservedCallerBudgetV3 spends only a slice already reserved by the durable
// run's CAS ledger. Previously spent bytes and semantic windows are not reset.
// This is logical accounting, never a native grant or imported capability.
func NewReservedCallerBudgetV3(deadline time.Time, allowance, previouslySpent uint64, semantic time.Duration) (*CallerBudgetV3, error) {
	if allowance == 0 || previouslySpent > 64<<20 || allowance > (64<<20)-previouslySpent || semantic < 0 || semantic > 120*time.Second {
		return nil, ErrCallerBudgetV3
	}
	b, err := NewCallerBudgetV3(deadline, previouslySpent+allowance)
	if err != nil {
		return nil, err
	}
	b.spent, b.semantic = previouslySpent, semantic
	return b, nil
}

// NewReservedCompletionStep accounts within an already CAS-paid operation. Prior
// usage is carried for reports, never made available to spend again.
func NewReservedCompletionStep(deadline time.Time, amount, prior uint64, semantic time.Duration) (*CallerBudgetV3, error) {
	// The caller already reserved amount. Do not apply the unreserved
	// constructor's default ceiling a second time to that reservation.
	const maxTotal = ^uint64(0) / 32
	window := time.Until(deadline)
	if amount == 0 || prior > maxTotal || amount > maxTotal-prior || !deadline.IsZero() && (window <= 0 || window > 180*time.Second) || semantic < 0 || semantic > 120*time.Second {
		return nil, ErrCallerBudgetV3
	}
	return &CallerBudgetV3{deadline: deadline, limit: prior + amount, spent: prior, semantic: semantic}, nil
}

// NewRecordedCompletionStep records each cumulative debit before releasing it
// to a data-only consumer. The writer has a fixed, included control cost and
// cannot grant any credit by returning success.
func NewRecordedCompletionStep(deadline time.Time, amount, prior, cost uint64, record func(context.Context, uint64, uint64) error) (*CallerBudgetV3, error) {
	b, e := NewReservedCompletionStep(deadline, amount, prior, 0)
	if e != nil || record == nil || cost == 0 || cost > amount {
		return nil, ErrCallerBudgetV3
	}
	b.record, b.recordCost, b.dataOnly = record, cost, true
	return b, nil
}

// NewRecordedUntimedDataStep accounts only prepaid bytes; it cannot open semantic exchanges.
func NewRecordedUntimedDataStep(amount, prior, cost uint64, record func(context.Context, uint64, uint64) error) (*CallerBudgetV3, error) {
	if amount == 0 || amount > 64<<20 || prior > ^uint64(0)/32-amount || record == nil || cost == 0 || cost > amount {
		return nil, ErrCallerBudgetV3
	}
	return &CallerBudgetV3{limit: amount + prior, spent: prior, record: record, recordCost: cost, dataOnly: true}, nil
}

// NewObservationalCallerBudgetV3 records logical work without issuing credits.
// Existing limited constructors remain explicit caller contracts. The integer
// bound protects the durable 32x work counter; it is not a spending allowance.
func NewObservationalCallerBudgetV3(deadline time.Time, prior uint64) (*CallerBudgetV3, error) {
	if prior > ^uint64(0)/32 {
		return nil, ErrObservationOverflowV3
	}
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return nil, ErrCallerBudgetV3
	}
	return &CallerBudgetV3{deadline: deadline, spent: prior, observational: true}, nil
}

func (b *CallerBudgetV3) Reserve(ctx context.Context, bytes uint64) error {
	if b == nil || ctx == nil {
		return ErrCallerBudgetV3
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.exhausted || ctx.Err() != nil || !b.deadline.IsZero() && !time.Now().Before(b.deadline) || bytes == 0 {
		b.exhausted = true
		if b.observational && b.observationFailure == nil {
			b.observationFailure = ctx.Err()
			if b.observationFailure == nil {
				b.observationFailure = ErrCallerBudgetV3
			}
		}
		return ErrCallerBudgetV3
	}
	if b.observational {
		if b.observationFailure != nil {
			return b.observationFailure
		}
		if bytes > ^uint64(0)/32-b.spent {
			b.observationFailure = ErrObservationOverflowV3
			return ErrObservationOverflowV3
		}
		b.spent += bytes
		return nil
	}
	remaining := b.limit - b.spent
	if bytes > remaining || b.recordCost > remaining-bytes {
		if b.record != nil && bytes <= ^uint64(0)-b.recordCost {
			b.deniedRecordedBytes = bytes + b.recordCost
		}
		b.exhausted = true
		return ErrCallerBudgetV3
	}
	if b.record != nil {
		bytes += b.recordCost
		if e := b.record(ctx, b.spent, b.spent+bytes); e != nil {
			b.exhausted = true
			return e
		}
	}
	b.spent += bytes
	return nil
}
func (b *CallerBudgetV3) Exchange(ctx context.Context, window time.Duration) (context.Context, context.CancelFunc, error) {
	if b == nil || ctx == nil {
		return nil, nil, ErrCallerBudgetV3
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.dataOnly || b.exhausted || ctx.Err() != nil || window <= 0 || window > 30*time.Second || window > time.Duration(1<<63-1)-b.semantic || !b.observational && window > 120*time.Second-b.semantic || !b.deadline.IsZero() && !time.Now().Before(b.deadline) {
		b.exhausted = true
		return nil, nil, ErrCallerBudgetV3
	}
	b.semantic += window
	end := time.Now().Add(window)
	if !b.deadline.IsZero() && b.deadline.Before(end) {
		end = b.deadline
	}
	c, cancel := context.WithDeadline(ctx, end)
	return c, cancel, nil
}

// ObservationFailure preserves a causal error through legacy validators that
// collapse Reserve errors. It changes no limited constructor's contract.
func (b *CallerBudgetV3) ObservationFailure() error {
	if b == nil {
		return ErrCallerBudgetV3
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.observationFailure
}

func (b *CallerBudgetV3) Usage() (uint64, time.Duration) {
	if b == nil {
		return 0, 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.spent, b.semantic
}
func (b *CallerBudgetV3) Exhausted() bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.exhausted
}

// DeniedRecordedDebit reports only an actual pre-effect size refusal on a
// recorded ledger. A deadline, malformed request, or uncertain storage error
// does not establish a byte deficit.
func (b *CallerBudgetV3) DeniedRecordedDebit() (spent, need, limit uint64, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.spent, b.deniedRecordedBytes, b.limit, b.deniedRecordedBytes != 0
}

// FixtureReservedSealData spends only the budget already charged by the caller.
func FixtureReservedSealData(amount uint64) (*CallerBudgetV3, error) {
	if amount == 0 || amount > 64<<20 {
		return nil, ErrCallerBudgetV3
	}
	return &CallerBudgetV3{limit: amount, dataOnly: true}, nil
}

// FixtureReservationSnapshot reads existing ledger state without charging it.
func (b *CallerBudgetV3) FixtureReservationSnapshot() (deadline time.Time, remaining, recordCost, denied uint64) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.deadline, b.limit - b.spent, b.recordCost, b.deniedRecordedBytes
}
