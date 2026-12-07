package provisionalfeaturecatalog

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRecordedDebitRefusalCustody(t *testing.T) {
	for _, tc := range []struct {
		name         string
		second       uint64
		wantCapacity bool
		failWrite    bool
	}{{"journal-one-short", 3, true, false}, {"payload-over-limit", 12, true, false}, {"write-unconfirmed", 1, false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			b, e := NewRecordedCompletionStep(time.Now().Add(time.Minute), 20, 100, 8, func(ctx context.Context, old, next uint64) error {
				calls++
				if calls == 2 && tc.failWrite {
					return errors.New("CAS unconfirmed")
				}
				return nil
			})
			if e != nil {
				t.Fatal(e)
			}
			if e = b.Reserve(context.Background(), 2); e != nil {
				t.Fatal(e)
			}
			if e = b.Reserve(context.Background(), tc.second); e == nil {
				t.Fatal("unexpected admission")
			}
			spent, need, limit, ok := b.DeniedRecordedDebit()
			if ok != tc.wantCapacity || spent != 110 || limit != 120 {
				t.Fatal(spent, need, limit, ok)
			}
			if ok && (calls != 1 || need != tc.second+8) {
				t.Fatal("not the actual pre-effect reservation", calls, need)
			}
			if !ok && calls != 2 {
				t.Fatal("missing attempted journal write")
			}
		})
	}
}
