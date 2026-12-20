package applicationinventory

import (
	"encoding/json"
	"testing"
)

func TestNativePrepUntimedReadback(t *testing.T) {
	x := nativePrepHead{OperationOnly: true, PreparedDirectCleanup: true, CallerBoundCursorCompletion: true, CallerBoundInlineCapture: true, CallerBoundFinalization: true}
	x.Cursor.RangePricing = true
	if !x.validDeadlines() {
		t.Fatal("UNTIMED_PREP: zero lifetime rejected")
	}
	raw, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	var got nativePrepHead
	if err := json.Unmarshal(raw, &got); err != nil || !got.validDeadlines() {
		t.Fatalf("readback: %v", err)
	}
	for _, mutate := range []func(*nativePrepHead){
		func(x *nativePrepHead) { x.InitialClaimDeadline = 1 },
		func(x *nativePrepHead) { x.OperationWindow = 1 },
		func(x *nativePrepHead) { x.Deadline = 1 },
		func(x *nativePrepHead) { x.Cursor.RangePricing = false },
		func(x *nativePrepHead) { x.PreparedDirectCleanup = false },
	} {
		bad := got
		mutate(&bad)
		if bad.validDeadlines() {
			t.Fatal("mixed authority metadata accepted")
		}
	}
}
