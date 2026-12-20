package acquisition

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReferencesObservationFirstRejected(t *testing.T) {
	c := runner{ctx: context.Background()}
	c.result.Request.Limits = Limits{MaxRequests: new(3), MaxEvidenceBytes: 65536, MaxResponseBytes: 8192, RequestTimeout: time.Second}
	c.result.Request.folderGroupWidth = 16
	c.result.Request.RequiredTargets = make([]Target, 16)
	invoke := func(v ReferencesObservation, e error) *RequestRecord {
		_, r := c.invoke("", "textDocument/references", "", nil, func(ctx context.Context) (any, error) { ObserveReferencesPrivate(ctx, v); return nil, e })
		return r
	}
	if r := invoke(ReferencesUnknown, nil); r.Outcome != "SUCCESS" || r.ReferencesObservation != "" {
		t.Fatal(r)
	}
	if _, e := c.result.FolderDeliveryCheckPrivate(); e != nil {
		t.Fatal(e)
	}
	if r := invoke(ReferencesProvider, errors.New("failure")); r.ReferencesObservation != ReferencesProvider {
		t.Fatal(r)
	}
	if r := invoke("privacy-canary", errors.New("failure")); r.ReferencesObservation != ReferencesUnknown {
		t.Fatal(r)
	}
	if r := invoke(ReferencesDecode, nil); r.Attempted || r.ReferencesObservation != ReferencesLocal {
		t.Fatal(r)
	}
	check, e := c.result.FolderDeliveryCheckPrivate()
	x, ok := RejectedFolderExchangePrivate(e)
	if !ok || check != "exchange_outcome" || x.ReferencesObservation != ReferencesProvider {
		t.Fatal(check, x, e)
	}
	x.ReferencesObservation = "privacy-canary"
	if x.Valid() {
		t.Fatal("accepted arbitrary classification")
	}
	x.ReferencesObservation = ReferencesDecode
	x.Method = "textDocument/definition"
	if x.Valid() {
		t.Fatal("accepted wrong method")
	}
}
