//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"lsp-trace/internal/publication"
	"testing"
	"time"
)

func TestRetainedVerificationDeadline(t *testing.T) {
	parent, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	end := time.Now().Add(15 * time.Second)
	ctx, close := retainedVerificationContextV1(parent, end)
	defer close()
	if d, ok := ctx.Deadline(); !ok || !d.Equal(end) {
		t.Fatal("walk inherited outer deadline", d, end)
	}
	now := end.Add(-time.Second)
	calls := 0
	m := retainedHistoryMeterV1{bytes: 2, objects: 2, parser: 16, now: func() time.Time { return now }, readObject: func(c context.Context, _ *publication.Root, _ string, _ publication.StoredObject) ([]byte, error) {
		calls++
		if d, _ := c.Deadline(); !d.Equal(end) {
			t.Fatal("read lost grant deadline")
		}
		now = end
		return []byte("x"), nil
	}}
	ref := publication.StoredObject{ID: "0000000000000000000000000000000000000000000000000000000000000000", Bytes: 1}
	if _, e := m.read(ctx, nil, "test-", ref, 1); e != nil {
		t.Fatal(e)
	}
	if _, e := m.read(ctx, nil, "test-", ref, 1); e == nil || calls != 1 {
		t.Fatal("expired grant started new read", calls, e)
	}
}
func TestRetainedBlockingReadCancellation(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	end := time.Now().Add(15 * time.Second)
	ctx, cancelGrant := retainedVerificationContextV1(parent, end)
	defer cancelGrant()
	entered := make(chan struct{})
	done := make(chan error, 1)
	calls := 0
	m := retainedHistoryMeterV1{bytes: 2, objects: 2, parser: 16, readObject: func(c context.Context, _ *publication.Root, _ string, _ publication.StoredObject) ([]byte, error) {
		calls++
		if d, _ := c.Deadline(); !d.Equal(end) {
			return nil, ErrPrivateDiscoveryOperationV2
		}
		close(entered)
		<-c.Done()
		return nil, c.Err()
	}}
	ref := publication.StoredObject{ID: "0000000000000000000000000000000000000000000000000000000000000000", Bytes: 1}
	go func() { _, e := m.read(ctx, nil, "test-", ref, 1); done <- e }()
	<-entered
	cancel()
	if e := <-done; e == nil {
		t.Fatal("blocking read ignored cancellation")
	}
	if _, e := m.read(ctx, nil, "test-", ref, 1); e == nil || calls != 1 || m.bytes != 1 || m.objects != 1 || m.parser != 8 {
		t.Fatal("cancelled work retried or refunded", calls, e)
	}
}
func TestRetainedParserQuoteAndBundles(t *testing.T) {
	for _, r := range []uint64{1, 65, 10000} {
		b := r * 4096
		_, v, ok := InventoryRetainedHistoryQuoteV1(r, b, r)
		if !ok {
			t.Fatal("new cardinality ceiling", r)
		}
		m := retainedHistoryMeterV1{parser: v[4]}
		ctx := context.Background()
		if m.parseEffect(ctx, 32*16384, func() error { return nil }) != nil {
			t.Fatal("control quote")
		}
		for i := uint64(0); i < r; i++ {
			if m.parseEffect(ctx, 12*4096+100*16384, func() error { return nil }) != nil {
				t.Fatal("quote does not dominate bundles", r, i)
			}
		}
		if m.parser != 0 {
			t.Fatal("ledger mismatch", m.parser)
		}
	}
}

func TestRetainedParserPrecharge(t *testing.T) {
	m := retainedHistoryMeterV1{parser: 0}
	called := false
	if e := m.parseEffect(context.Background(), 1, func() error { called = true; return nil }); e == nil || called {
		t.Fatal("unfunded parser effect executed")
	}
	m.parser = 7
	if e := m.parseEffect(context.Background(), 8, func() error { called = true; return nil }); e == nil || called || m.parser != 7 {
		t.Fatal("partial parser charge executed")
	}
	m.parser = 8
	if e := m.parseEffect(context.Background(), 8, func() error { called = true; return ErrPrivateDiscoveryOperationV2 }); e == nil || !called || m.parser != 0 {
		t.Fatal("failed parser effect was refunded")
	}
}
