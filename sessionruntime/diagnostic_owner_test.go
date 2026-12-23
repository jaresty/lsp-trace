package sessionruntime

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"lsp-trace/internal/manageddiagnostic"
)

func ownerFixture(t *testing.T, options *diagnosticCaptureOptions) (*diagnosticOperationOwner, *diagnosticAcquisitionScope, DiagnosticGenerationHandle) {
	t.Helper()
	o := newDiagnosticOperationOwner()
	g, err := o.activate("attempt", "session", 1)
	if err != nil {
		t.Fatal(err)
	}
	s, err := o.scope(g, options)
	if err != nil {
		t.Fatal(err)
	}
	return o, s, g
}
func ownerBegin(t *testing.T, s *diagnosticAcquisitionScope) (diagnosticRecorder, diagnosticOwnedRef) {
	t.Helper()
	r, h, err := s.begin(diagnosticOperationMetadata{Method: "initialize", DocumentURI: "file:///fixture", Initialize: SessionMetadata{ProviderName: "provider"}})
	if err != nil {
		t.Fatal(err)
	}
	return r, h
}
func ownerFinish(t *testing.T, r diagnosticRecorder) {
	t.Helper()
	if err := r.Terminal(diagnosticEventTerminalResponse); err != nil {
		t.Fatal(err)
	}
	if !r.FinishProducer() {
		t.Fatal("producer finish rejected")
	}
}
func ownerRequireCleared(t *testing.T, o *diagnosticOperationOwner, h diagnosticOwnedRef, state diagnosticControlState) {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	c := h.control
	if c.state != state || c.events != nil || c.metadata != (diagnosticOperationMetadata{}) || c.scope != nil {
		t.Fatalf("backing/metadata retained: %+v", c)
	}
	if _, ok := o.owned[c]; ok {
		t.Fatal("released object remains registered")
	}
}
func TestDiagnosticOwnerExplicitAndAbsentLimits(t *testing.T) {
	for _, options := range []*diagnosticCaptureOptions{nil, {}} {
		o, s, g := ownerFixture(t, options)
		r, h := ownerBegin(t, s)
		// A modest functional case across the old observation default, not an
		// allocation-pressure test. No normalized Limits input exists on this API.
		for i := 0; i < 65; i++ {
			if err := r.Record(diagnosticEventReadComplete, int64(i), false); err != nil {
				t.Fatal(err)
			}
		}
		ownerFinish(t, r)
		if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 2); !errors.Is(err, errDiagnosticOutput) {
			t.Fatal("output bound must refuse", err)
		}
		if len(h.control.events) != 66 {
			t.Fatal("output bound truncated capture")
		}
		set, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 67)
		if err != nil || set.Omitted() != 0 || len(set.Operations()[0].Events.Events) != 66 {
			t.Fatal("absent capture quota", err)
		}
		ownerRequireCleared(t, o, h, diagnosticControlReleased)
	}
	for _, limit := range []uint64{0, 1, 2} {
		n := limit
		o, s, g := ownerFixture(t, &diagnosticCaptureOptions{MaxEvents: &n})
		n = 100 // options copied at admission
		r, h := ownerBegin(t, s)
		first := r.Record(diagnosticEventBegin, 0, false)
		terminal := r.Terminal(diagnosticEventTerminalFailure)
		if (first == nil) != (limit >= 1) || (terminal == nil) != (limit >= 2) {
			t.Fatal("explicit presence lost", limit, first, terminal)
		}
		if !r.FinishProducer() {
			t.Fatal("finish")
		}
		set, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 3)
		if err != nil {
			t.Fatal(err)
		}
		events := set.Operations()[0].Events
		if uint64(len(events.Events)) != limit || events.Omitted != 2-limit || !events.Closed {
			t.Fatalf("untruthful limited evidence: %+v", events)
		}
		if limit == 2 && events.Events[1].Code != diagnosticEventTerminalFailure {
			t.Fatal("terminal changed")
		}
		ownerRequireCleared(t, o, h, diagnosticControlReleased)
	}
}
func TestDiagnosticOwnerIdentityCertificationAndCopy(t *testing.T) {
	o, s, g := ownerFixture(t, nil)
	r, h := ownerBegin(t, s)
	cases := [][]diagnosticOwnedRef{nil, {{}}, {h}}
	for _, refs := range cases {
		if _, err := s.snapshotSetFor("attempt", g, refs, 20); err == nil {
			t.Fatal("invalid/open source accepted")
		}
	}
	if err := r.Record(diagnosticEventBegin, 4, true); err != nil {
		t.Fatal(err)
	}
	if err := r.Terminal(diagnosticEventTerminalDeadline); err != nil {
		t.Fatal(err)
	}
	if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 20); err == nil {
		t.Fatal("terminal confused with producer finish")
	}
	before := append([]manageddiagnostic.Event(nil), h.control.events...)
	if r.Record(1, 0, false) == nil || r.Terminal(diagnosticEventTerminalResponse) == nil || !reflect.DeepEqual(before, h.control.events) {
		t.Fatal("late event mutated closed evidence")
	}
	if !r.FinishProducer() || r.FinishProducer() {
		t.Fatal("finish not exactly once")
	}
	if _, err := s.snapshotSetFor("other", g, []diagnosticOwnedRef{h}, 20); err == nil {
		t.Fatal("foreign attempt")
	}
	if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h, h}, 20); err == nil {
		t.Fatal("duplicate")
	}
	set, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 20)
	if err != nil || !set.Certified() {
		t.Fatal(err)
	}
	view := set.Operations()
	view[0].Events.Events[0].Count = 999
	view[0].Initialize.ProviderName = "mutated"
	view[0].Method = "mutated"
	again := set.Operations()
	if again[0].Events.Events[0].Count != 4 || again[0].Initialize.ProviderName != "provider" || again[0].Method != "initialize" {
		t.Fatal("copy alias")
	}
	ownerRequireCleared(t, o, h, diagnosticControlReleased)
	if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 20); err == nil {
		t.Fatal("released source resurrected")
	}
	if ok, err := s.release(h); ok || err == nil {
		t.Fatal("double release accepted")
	}
	r2, h2 := ownerBegin(t, s)
	if h2.sequence <= h.sequence || h2.control == h.control {
		t.Fatal("identity reused")
	}
	ownerFinish(t, r2)
	if _, err := o.activate("attempt2", "session", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h2}, 20); err == nil {
		t.Fatal("stale generation certified")
	}
	if set.Operations()[0].Events.Events[0].Count != 4 {
		t.Fatal("restart changed copied evidence")
	}
	s.abandon()
	ownerRequireCleared(t, o, h2, diagnosticControlReleased)
}
func TestDiagnosticOwnerDiscardAndIdentityExhaustion(t *testing.T) {
	o, s, _ := ownerFixture(t, nil)
	r, h := ownerBegin(t, s)
	if err := r.Record(diagnosticEventBegin, 0, false); err != nil {
		t.Fatal(err)
	}
	if !r.FinishProducer() {
		t.Fatal("finish")
	}
	ownerRequireCleared(t, o, h, diagnosticControlDiscarded)
	if r.Terminal(diagnosticEventTerminalResponse) == nil || r.FinishProducer() {
		t.Fatal("discard resurrected")
	}
	o.next = math.MaxUint64
	if _, _, err := s.begin(diagnosticOperationMetadata{}); !errors.Is(err, errDiagnosticSequence) {
		t.Fatal("sequence wrapped", err)
	}
	if len(o.owned) != 0 {
		t.Fatal("failed admission retained storage")
	}
}
func TestDiagnosticOwnerCancelProducerBarriers(t *testing.T) {
	for _, terminalFirst := range []bool{false, true} {
		o, s, g := ownerFixture(t, nil)
		r, h := ownerBegin(t, s)
		ready, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			_ = r.Record(diagnosticEventBegin, 0, false)
			if terminalFirst {
				_ = r.Terminal(diagnosticEventTerminalDeadline)
			}
			close(ready)
			<-finish
			if !terminalFirst {
				_ = r.Record(diagnosticEventReadComplete, 1, false)
				_ = r.Terminal(diagnosticEventTerminalFailure)
			}
			r.FinishProducer()
		}()
		<-ready
		s.abandon()
		if o.abandonAll() {
			t.Fatal("shutdown reported joined while producer owns storage")
		}
		o.mu.Lock()
		retained := len(h.control.events) > 0 && h.control.metadata.Method == "initialize"
		o.mu.Unlock()
		if !retained {
			t.Fatal("cancel freed active producer storage")
		}
		if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 20); err == nil {
			t.Fatal("abandoned evidence certified")
		}
		close(finish)
		<-done
		ownerRequireCleared(t, o, h, diagnosticControlReleased)
		if !o.abandonAll() {
			t.Fatal("completed producer remains owned")
		}
		if _, _, err := s.begin(diagnosticOperationMetadata{}); err == nil {
			t.Fatal("shutdown admission reopened")
		}
	}
}
func TestDiagnosticOwnerConsumerFinishOrders(t *testing.T) {
	for _, producerFirst := range []bool{false, true} {
		o, s, _ := ownerFixture(t, nil)
		r, h := ownerBegin(t, s)
		if err := r.Terminal(diagnosticEventTerminalResponse); err != nil {
			t.Fatal(err)
		}
		if producerFirst && !r.FinishProducer() {
			t.Fatal("finish")
		}
		released, err := s.release(h)
		if err != nil || released != producerFirst {
			t.Fatal("release barrier", released, err)
		}
		if !producerFirst {
			if h.control.events == nil {
				t.Fatal("premature release")
			}
			if !r.FinishProducer() {
				t.Fatal("finish")
			}
		}
		ownerRequireCleared(t, o, h, diagnosticControlReleased)
		if released, err := s.release(h); released || err == nil {
			t.Fatal("second release")
		}
	}
}
func TestDiagnosticOwnerMetadataAndEventSequence(t *testing.T) {
	o, s, g := ownerFixture(t, nil)
	r, h := ownerBegin(t, s)
	metadata := diagnosticOperationMetadata{Method: "initialize", Initialize: SessionMetadata{ProviderName: "observed"}}
	if err := r.Describe(metadata); err != nil {
		t.Fatal(err)
	}
	metadata.Initialize.ProviderName = "caller-change"
	// Direct bounded state setup exercises the checked boundary, not exhaustion.
	h.control.nextEvent = math.MaxUint64
	if err := r.Record(diagnosticEventBegin, 0, false); !errors.Is(err, errDiagnosticSequence) {
		t.Fatal(err)
	}
	if err := r.Terminal(diagnosticEventTerminalFailure); !errors.Is(err, errDiagnosticSequence) {
		t.Fatal(err)
	}
	if err := r.Describe(metadata); err == nil {
		t.Fatal("closed metadata mutated")
	}
	if !r.FinishProducer() {
		t.Fatal("finish")
	}
	set, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 1)
	if err != nil {
		t.Fatal(err)
	}
	v := set.Operations()[0]
	if len(v.Events.Events) != 0 || v.Events.Omitted != 2 || v.Initialize.ProviderName != "observed" {
		t.Fatalf("fabricated event or metadata alias: %+v", v)
	}
	ownerRequireCleared(t, o, h, diagnosticControlReleased)
	var zero diagnosticRecorder
	if zero.Record(1, 0, false) == nil || zero.Terminal(diagnosticEventTerminalResponse) == nil || zero.Describe(metadata) == nil || zero.FinishProducer() {
		t.Fatal("zero recorder accepted")
	}
}

func TestDiagnosticOwnerSetRefusalIsAtomic(t *testing.T) {
	o, s, g := ownerFixture(t, nil)
	r1, h1 := ownerBegin(t, s)
	r2, h2 := ownerBegin(t, s)
	ownerFinish(t, r1)
	if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h1, h2}, 20); err == nil {
		t.Fatal("partially open set accepted")
	}
	if h1.control.state != diagnosticControlClosed || len(o.owned) != 2 {
		t.Fatal("partial source release")
	}
	ownerFinish(t, r2)
	if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h1, h2}, 3); !errors.Is(err, errDiagnosticOutput) {
		t.Fatal(err)
	}
	if h1.control.state != diagnosticControlClosed || h2.control.state != diagnosticControlClosed {
		t.Fatal("bound refusal released a prefix")
	}
	set, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h2, h1}, 4)
	if err != nil || len(set.Operations()) != 2 || set.Operations()[0].Handle() != h2.sequence {
		t.Fatal("ordered set", err)
	}
	ownerRequireCleared(t, o, h1, diagnosticControlReleased)
	ownerRequireCleared(t, o, h2, diagnosticControlReleased)
}

func TestDiagnosticOwnerClosedIdentityIsolation(t *testing.T) {
	for _, kind := range []string{"foreign-owner", "foreign-scope", "forged-sequence", "foreign-capability"} {
		t.Run(kind, func(t *testing.T) {
			o, s, g := ownerFixture(t, nil)
			legitimate, legitimateGeneration := s, g
			switch kind {
			case "foreign-owner":
				_, legitimate, legitimateGeneration = ownerFixture(t, nil)
			case "foreign-scope":
				var err error
				legitimate, err = o.scope(g, nil)
				if err != nil {
					t.Fatal(err)
				}
			}
			r, h := ownerBegin(t, legitimate)
			if err := r.Record(diagnosticEventBegin, 17, true); err != nil {
				t.Fatal(err)
			}
			ownerFinish(t, r)
			bad, requestedGeneration := h, g
			if kind == "forged-sequence" {
				bad.sequence++
			}
			if kind == "foreign-capability" {
				requestedGeneration.session.capability = new(diagnosticCapability)
			}
			before := *h.control
			events := append([]manageddiagnostic.Event(nil), h.control.events...)
			// Isolate owner/sequence membership directly too: a foreign owner also
			// implies a foreign scope, so set-level refusal alone cannot guard it.
			o.mu.Lock()
			resolved := o.resolve(bad)
			o.mu.Unlock()
			if kind == "foreign-owner" || kind == "forged-sequence" {
				if resolved != nil {
					t.Fatal("invalid owner/sequence resolved")
				}
			} else if resolved != h.control {
				t.Fatal("otherwise valid membership refused")
			}
			if _, err := s.snapshotSetFor("attempt", requestedGeneration, []diagnosticOwnedRef{bad}, 10); !errors.Is(err, errDiagnosticRef) {
				t.Fatal("isolated identity condition admitted", err)
			}
			if !reflect.DeepEqual(*h.control, before) || !reflect.DeepEqual(h.control.events, events) {
				t.Fatal("identity refusal changed source")
			}
			legitimate.owner.mu.Lock()
			stillOwned := legitimate.owner.resolve(h) == h.control
			legitimate.owner.mu.Unlock()
			if !stillOwned {
				t.Fatal("identity refusal unregistered source")
			}
			// Correct identity is a positive control over the exact same source.
			set, err := legitimate.snapshotSetFor("attempt", legitimateGeneration, []diagnosticOwnedRef{h}, 10)
			if err != nil || !set.Certified() || !reflect.DeepEqual(set.Operations()[0].Events.Events, events) {
				t.Fatal("legitimate copy failed", err)
			}
			ownerRequireCleared(t, legitimate.owner, h, diagnosticControlReleased)
		})
	}
}

func TestDiagnosticOwnerRestartCopyLinearization(t *testing.T) {
	t.Run("copy-first", func(t *testing.T) {
		o, s, g := ownerFixture(t, nil)
		r, h := ownerBegin(t, s)
		ownerFinish(t, r)
		// A second valid source isolates stale-generation rejection after restart
		// from the first source's successful release.
		r2, retained := ownerBegin(t, s)
		ownerFinish(t, r2)
		validated, resumeCopy, copied := make(chan struct{}), make(chan struct{}), make(chan struct{})
		o.beforeSnapshotCopy = func() { close(validated); <-resumeCopy }
		var set DiagnosticSnapshotSet
		var copyErr error
		go func() {
			defer close(copied)
			set, copyErr = s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 10)
		}()
		<-validated
		// A failed TryLock proves exclusion at this precise boundary; unlike a
		// select/default on an unscheduled goroutine, it is not a timing claim.
		excluded, restarted := make(chan bool), make(chan error, 1)
		go func() {
			acquired := o.mu.TryLock()
			if acquired {
				o.mu.Unlock()
			}
			excluded <- !acquired
			_, err := o.activate("new-attempt", "session", 2)
			restarted <- err
		}()
		lockHeld := <-excluded
		close(resumeCopy)
		<-copied
		restartErr := <-restarted
		if !lockHeld {
			t.Fatal("restart mutex was available between validation and copy")
		}
		if copyErr != nil || restartErr != nil || !set.Certified() || set.AttemptID() != "attempt" {
			t.Fatal("copy-first order", copyErr, restartErr)
		}
		ownerRequireCleared(t, o, h, diagnosticControlReleased)
		original := set.Operations()
		view := set.Operations()
		view[0].Events.Events[0].Code = 999
		if !reflect.DeepEqual(set.Operations(), original) {
			t.Fatal("copied evidence changed after restart")
		}
		if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{retained}, 10); !errors.Is(err, errDiagnosticRef) {
			t.Fatal("stale generation recertified", err)
		}
		if retained.control.state != diagnosticControlClosed || !retained.control.producerDone {
			t.Fatal("stale refusal changed source")
		}
		s.abandon()
		ownerRequireCleared(t, o, retained, diagnosticControlReleased)
	})
	t.Run("restart-first", func(t *testing.T) {
		o, s, g := ownerFixture(t, nil)
		r, h := ownerBegin(t, s)
		ownerFinish(t, r)
		before := append([]manageddiagnostic.Event(nil), h.control.events...)
		copyReached := false
		o.beforeSnapshotCopy = func() { copyReached = true }
		if _, err := o.activate("new-attempt", "session", 2); err != nil {
			t.Fatal(err)
		}
		if _, err := s.snapshotSetFor("attempt", g, []diagnosticOwnedRef{h}, 10); !errors.Is(err, errDiagnosticRef) {
			t.Fatal("restart-first accepted stale source", err)
		}
		if copyReached || h.control.state != diagnosticControlClosed || !reflect.DeepEqual(h.control.events, before) {
			t.Fatal("restart-first copied or changed source")
		}
		if _, _, err := s.begin(diagnosticOperationMetadata{}); !errors.Is(err, errDiagnosticRef) {
			t.Fatal("stale admission", err)
		}
		s.abandon()
		ownerRequireCleared(t, o, h, diagnosticControlReleased)
	})
}
