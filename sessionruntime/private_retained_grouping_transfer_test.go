package sessionruntime

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestRetainedTransferOriginalAndAliasedRedemption(t *testing.T) {
	for _, i := range []int{1, 2} {
		o := syntheticRetainedJoin()
		oracle := syntheticRetainedJoin()
		oracle.state.deadline = o.state.deadline
		ctx := context.Background()
		var want []byte
		if e := oracle.ConsumeRetainedMethodV1(ctx, i, func(b []byte, _ OwnedMethodPair) error { want = b; return nil }); e != nil {
			t.Fatal(e)
		}
		x, e := o.TransferRetainedGrouping(ctx, i, func(b []byte, p OwnedMethodPair) error {
			if !bytes.Equal(want, b) {
				t.Fatal("retained bytes changed")
			}
			p.Result[0] = '!'
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = o.ConsumeDiscoveryGroupingOwned(ctx, i, "occ", "rev", "PRIVATE", func(PrivateGroupingOwnedView) error { return nil }); e == nil {
			t.Fatal("original reissued")
		}
		var ok atomic.Int32
		var wg sync.WaitGroup
		for _, alias := range []RetainedGroupingTransfer{x, x} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ev, e := alias.Consume(ctx, "occ", "rev", "PRIVATE", func(v PrivateGroupingOwnedView) error {
					if len(v.Methods) != 1 || v.Methods[0].Result[0] != '[' {
						t.Error("mutable callback changed historical original")
					}
					return nil
				})
				if e == nil && ev.SourceByteLength() > 0 {
					ok.Add(1)
				}
			}()
		}
		wg.Wait()
		if ok.Load() != 1 {
			t.Fatal("redemption count", ok.Load())
		}
	}
}
func TestRetainedTransferFailureStaysSpent(t *testing.T) {
	o := syntheticRetainedJoin()
	ctx := context.Background()
	sentinel := errors.New("store readback refused")
	x, e := o.TransferRetainedGrouping(ctx, 1, func([]byte, OwnedMethodPair) error { return sentinel })
	if !errors.Is(e, sentinel) || x != (RetainedGroupingTransfer{}) {
		t.Fatal("failed retention issued transfer")
	}
	if _, e = o.TransferRetainedGrouping(ctx, 1, func([]byte, OwnedMethodPair) error { return nil }); e == nil {
		t.Fatal("failed retention renewed original")
	}
	x, e = o.TransferRetainedGrouping(ctx, 2, func([]byte, OwnedMethodPair) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	if _, e = x.Consume(ctx, "occ", "rev", "PRIVATE", func(PrivateGroupingOwnedView) error { return sentinel }); !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
	if _, e = x.Consume(ctx, "occ", "rev", "PRIVATE", func(PrivateGroupingOwnedView) error { return nil }); e == nil {
		t.Fatal("failed preparation renewed transfer")
	}
}
