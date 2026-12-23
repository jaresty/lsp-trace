package acquisition

import (
	"context"
	"errors"
	"testing"
)

type noObservationNativeSupply struct{ *fakeClient }

func (f noObservationNativeSupply) PrepareDocument(_ context.Context, _ AcquisitionContext, l Locator) (Supply, error) {
	return Supply{URI: l.URI}, nil
}
func TestNativeReplayNoNotificationRemainsUnknown(t *testing.T) {
	a := item("a", 0)
	f := fixture()
	f.add(a)
	admit := func(rec RequestRecord, s Supply) (SupplyMetadata, error) {
		return SupplyMetadata{OperationID: rec.ID, URI: s.URI, SessionID: rec.Context.SessionID, Generation: rec.Context.Generation, EvidenceBytes: rec.EvidenceBytes, Status: "NO_NOTIFICATION_OBSERVATION"}, nil
	}
	legacy, n, err := AcquireNativeReplay(context.Background(), noObservationNativeSupply{f}, request(a), emptyCountProbe, admit)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.NativeSupplyObservations()) == 0 {
		t.Fatal("supply attempts missing")
	}
	for _, m := range n.NativeSupplyObservations() {
		if m.VersionKnown || m.Content != nil || m.ObservationPresent || m.NotificationMethod != "" {
			t.Fatal("absent notification became known empty content")
		}
	}
	nativeEquivalent(t, legacy, n)
}

type unavailableNativeSupply struct{ *fakeClient }

func (f unavailableNativeSupply) PrepareDocument(context.Context, AcquisitionContext, Locator) (Supply, error) {
	return Supply{}, errors.New("controlled source unavailable")
}
func TestNativeReplayFailedSupplyNoFabricatedIdentity(t *testing.T) {
	a := item("a", 0)
	f := fixture()
	f.add(a)
	admit := func(RequestRecord, Supply) (SupplyMetadata, error) {
		t.Fatal("failed operation is not a successful supply observation")
		return SupplyMetadata{}, nil
	}
	legacy, n, err := AcquireNativeReplay(context.Background(), unavailableNativeSupply{f}, request(a), nil, admit)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.NativeSupplyObservations()) != 0 || len(n.input.Records) != 1 || !n.input.Records[0].Attempted || n.input.Records[0].Outcome != "FAILED" {
		t.Fatal("failed supply lost or synthesized metadata")
	}
	nativeEquivalent(t, legacy, n)
}
