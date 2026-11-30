package sessionruntime

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// Synthetic states establish mechanics, never actual provider origin.
func TestPrivateDirectionalOriginalV3OneShotPure(t *testing.T) {
	for _, body := range []string{`{}`, `{"state":{"frames":{}}}`} {
		var token PrivateRetainedDirectionalOriginalV3
		if json.Unmarshal([]byte(body), &token) != nil {
			t.Fatal("fixture")
		}
		if _, e := token.Take(context.Background()); e == nil {
			t.Fatal("JSON minted authority")
		}
	}
	for _, name := range []string{"copied-token", "expired", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			end := time.Now().Add(time.Second)
			if name == "expired" {
				end = time.Now().Add(-time.Second)
			}
			token := PrivateRetainedDirectionalOriginalV3{&privateRetainedDirectionalOriginalV3{deadline: end}}
			alias := token
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if name == "cancelled" {
				cancel()
			}
			_, err := token.Take(ctx)
			if (err == nil) != (name == "copied-token") || !token.state.used.Load() {
				t.Fatal("one-shot boundary", err)
			}
			if _, err := alias.Take(context.Background()); err == nil {
				t.Fatal("alias reacquired")
			}
		})
	}
	for _, first := range []string{"conversion", "retention-v2", "retention-v3"} {
		t.Run(first+"-failure-is-shared", func(t *testing.T) {
			owner := PrivateDiscoveryOwnedMethods{&privateDiscoveryOwnedMethods{deadline: time.Now().Add(time.Second), pairs: []OwnedMethodPair{{}}, calls: []privateDiscoveryOwnedCall{{}}}}
			var err error
			switch first {
			case "conversion":
				_, err = owner.TakeNativeCalls(context.Background(), 0)
			case "retention-v2":
				_, err = owner.TakeNativeCallsForRetentionV2(context.Background(), 0)
			case "retention-v3":
				_, err = owner.TakeNativeCallsForRetentionV3(context.Background(), 0)
			}
			if err == nil || !owner.state.nativeTaken[0] {
				t.Fatal("fixture did not consume")
			}
			if _, e := owner.TakeNativeCalls(context.Background(), 0); e == nil {
				t.Fatal("conversion rescue")
			}
			if _, e := owner.TakeNativeCallsForRetentionV2(context.Background(), 0); e == nil {
				t.Fatal("V2 rescue")
			}
			if _, e := owner.TakeNativeCallsForRetentionV3(context.Background(), 0); e == nil {
				t.Fatal("V3 rescue")
			}
		})
	}
}
