package inventorysuccessor

import (
	"context"
	"errors"
	"testing"
)

type retainedHelperCancelDecode struct{ cancel context.CancelFunc }

func (v *retainedHelperCancelDecode) UnmarshalJSON([]byte) error {
	v.cancel()
	return nil
}

// These helpers parse bytes and calculate quotes, not runtime admission. Keeping
// this test platform-neutral also checks their availability during Windows test
// compilation without enabling a platform-specific retained inspector.
func TestRetainedPortableHelpers(t *testing.T) {
	t.Run("nil-context", func(t *testing.T) {
		var v any
		if !errors.Is(retainedDecodeContextV1(nil, []byte(`{}`), &v, true), ErrPrivateDiscoveryOperationV2) {
			t.Fatal("nil context admitted")
		}
	})
	t.Run("cancelled-before", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var v any
		if !errors.Is(retainedDecodeContextV1(ctx, []byte(`{}`), &v, true), ErrPrivateDiscoveryOperationV2) {
			t.Fatal("cancelled context admitted")
		}
	})
	t.Run("cancelled-during", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		v := retainedHelperCancelDecode{cancel: cancel}
		if !errors.Is(retainedDecodeContextV1(ctx, []byte(`{}`), &v, false), context.Canceled) {
			t.Fatal("post-decode cancellation lost")
		}
	})
	for _, tc := range []struct {
		name, raw string
		strict    bool
		value     int
		refuse    bool
	}{
		{"strict-valid", `{"Value":1}`, true, 1, false},
		{"strict-unknown", `{"Unknown":1}`, true, 0, true},
		{"strict-duplicate", `{"Value":1,"Value":2}`, true, 0, true},
		{"legacy-duplicate", `{"Value":1,"Value":2}`, false, 2, false},
		{"strict-malformed", `{"Value":`, true, 0, true},
		{"legacy-malformed", `{"Value":`, false, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v struct{ Value int }
			err := retainedDecodeContextV1(context.Background(), []byte(tc.raw), &v, tc.strict)
			if (err != nil) != tc.refuse || !tc.refuse && v.Value != tc.value {
				t.Fatalf("decode value=%d err=%v", v.Value, err)
			}
		})
	}
	for _, tc := range []struct {
		name    string
		r, b, o uint64
		ok      bool
	}{
		{"one", 1, 1024, 1, true},
		{"repeated", 2, 4096, 3, true},
		{"zero", 0, 0, 0, false},
		{"no-bytes", 1, 0, 1, false},
		{"too-few-objects", 2, 1024, 1, false},
		{"record-overflow", ^uint64(0), 1024, ^uint64(0), false},
		{"byte-overflow", 1, ^uint64(0), 1, false},
	} {
		t.Run("quote-"+tc.name, func(t *testing.T) {
			h, v, ok := InventoryRetainedInspectionQuoteV1(tc.r, tc.b, tc.o)
			h2, v2, ok2 := InventoryRetainedInspectionQuoteV2(tc.r, tc.b, tc.o, false)
			h3, v3, ok3 := InventoryRetainedInspectionQuoteForPolicyV3(tc.r, tc.b, tc.o, nil)
			if ok != tc.ok || h != h2 || h != h3 || v != v2 || v != v3 || ok != ok2 || ok != ok3 {
				t.Fatal("legacy quote changed", h, v, ok)
			}
			if ok && (h == 0 || v[0] != h || v[7] != 32*h || v[5] != 0 || v[6] != 0) {
				t.Fatal("quote conservation", h, v)
			}
			_, _, acceptedV2 := InventoryRetainedInspectionQuoteForPolicyV3(tc.r, tc.b, tc.o, &InventoryLinuxConfigV1{OriginalRetention: InventoryOriginalRetentionPolicyV2})
			if acceptedV2 {
				t.Fatal("quarantined policy admitted")
			}
			t.Logf("COMPAT07_QUOTE %s %d %v %t", tc.name, h, v, ok)
		})
	}
}
