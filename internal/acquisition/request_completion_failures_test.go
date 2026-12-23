package acquisition

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"lsp-trace/internal/lsp"
)

type completionFailedSupply struct{ *fakeClient }

func (f completionFailedSupply) PrepareDocument(context.Context, AcquisitionContext, Locator) (Supply, error) {
	return Supply{}, errors.New("controlled required source unavailable")
}

func TestRequestCompletionBudgetsAndCancellationReplay(t *testing.T) {
	for _, name := range []string{"request-budget", "evidence-budget", "cancel", "timeout", "source", "required-DR"} {
		t.Run(name, func(t *testing.T) {
			a := item("a", 0)
			f := fixture()
			f.add(a)
			q := completionRequest(a)
			q.Root.UpDepth = 1
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var client Client = f
			var probe DefinitionProbePrivate
			switch name {
			case "request-budget":
				q.Limits.MaxRequests = new(1)
			case "evidence-budget":
				q.Limits.MaxEvidenceBytes = 1
			case "cancel":
				f.hook = func(_ context.Context, key string) error {
					if key == "out:a" {
						cancel()
					}
					return nil
				}
			case "timeout":
				f.hook = func(_ context.Context, key string) error {
					if key == "out:a" {
						return context.DeadlineExceeded
					}
					return nil
				}
			case "source":
				client = completionFailedSupply{f}
			case "required-DR":
				probe = func(context.Context, AcquisitionContext, Supply, string, lsp.Position, int, int) (DefinitionObservation, error) {
					return DefinitionObservation{}, errors.New("controlled D/R unavailable")
				}
			}
			r, n, err := AcquireNativeReplay(ctx, client, q, probe, nil)
			if err != nil {
				t.Fatal(err)
			}
			if r.RequestCompletion == nil || r.RequestCompletion.Status != CompletionPartial {
				t.Fatalf("lost required work completed: %+v", r.RequestCompletion)
			}
			native, err := ReplayNative(n)
			if err != nil {
				t.Fatal(err)
			}
			cache, path := n.Interruptions()
			ledger, err := CaptureSemanticLedger(ReplayInput{Request: q, Policy: r.Policy, Records: r.Requests, CacheStops: append([]CacheQueryStop{}, cache...), PathStop: path}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			semantic, err := ReplaySemanticLedger(ledger)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(r.RequestCompletion, native.Result.RequestCompletion) || !reflect.DeepEqual(r.RequestCompletion, semantic.RequestCompletion) {
				t.Fatal("interrupted completion replay differs")
			}
			if name == "required-DR" && r.Targets[0].Outgoing.Expansions[0].Methods[1].Status != SuccessEmpty {
				t.Fatal("D/R failure erased successful empty CALLS")
			}
		})
	}
}

func TestRequestCompletionCacheAndTargetCoordinates(t *testing.T) {
	a, b := item("a", 0), item("b", 2)
	for _, zeroRoot := range []bool{false, true} {
		f := fixtureForEdge(a, b)
		q := completionRequest(a)
		alias := target("alias", a)
		alias.DownDepth = 1
		alias.UpDepth = 0
		q.RequiredTargets = []Target{alias}
		if zeroRoot {
			q.Root.DownDepth = 0
		}
		r := completionAcquire(t, f, q)
		report := r.RequestCompletion
		if report.Status != CompletionComplete {
			t.Fatal("completed alias request is partial")
		}
		if zeroRoot {
			if report.Targets[0].Outgoing.Status != CompletionNotRequested || report.Targets[1].Outgoing.Status != CompletionComplete {
				t.Fatal("target-local intent conflated")
			}
		} else {
			first, second := report.Targets[0].Outgoing.Observations[0], report.Targets[1].Outgoing.Observations[0]
			if first.Reused || !second.Reused || first.RequestID != second.RequestID || !reflect.DeepEqual(first.Candidates, second.Candidates) {
				t.Fatal("cache invented an independent observation")
			}
		}
		calls := 0
		for _, key := range f.calls {
			if key == "out:a" {
				calls++
			}
		}
		if calls != 1 {
			t.Fatal("duplicate query for alias")
		}
	}
}
