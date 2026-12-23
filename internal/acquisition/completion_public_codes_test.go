package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRequestCompletionProviderCauseIsNotPublicCode(t *testing.T) {
	const marker = "HARMLESS_PROVIDER_DETAIL_4634"
	a := item("a", 0)
	f := fixture()
	f.add(a)
	f.hook = func(_ context.Context, key string) error {
		if key == "out:a" {
			return errors.New(marker)
		}
		return nil
	}
	r := completionAcquire(t, f, completionRequest(a)) // also checks native/records/semantic replay equality
	if r.RequestCompletion.Status != CompletionPartial {
		t.Fatal("required provider failure completed")
	}
	public, e := json.Marshal(r.RequestCompletion)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(public), marker) {
		t.Fatal("provider detail leaked into public completion")
	}
	original, e := json.Marshal(r.Requests)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(original), marker) {
		t.Fatal("original retained cause lost")
	}
}
