//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
)

type finalPacketStore struct {
	*semanticIOFake
	observations int
	change       func(*ai.DurableTask)
	finalError   error
	cancel       context.CancelFunc
}

func (s *finalPacketStore) Task(ctx context.Context, run, id string) (ai.DurableTask, error) {
	s.observations++
	t, err := s.semanticIOFake.Task(ctx, run, id)
	if s.observations > 1 {
		if s.cancel != nil {
			s.cancel()
		}
		if s.finalError != nil {
			return ai.DurableTask{}, s.finalError
		}
		if s.change != nil {
			s.change(&t)
		}
	}
	return t, err
}

func TestSemanticPacketFinalBinding(t *testing.T) {
	for _, phase := range []string{"Describe", "GroupDecision", "Reviewer"} {
		t.Run(phase, func(t *testing.T) {
			changes := map[string]func(*ai.DurableTask){
				"run":    func(t *ai.DurableTask) { t.RunID = "other" },
				"task":   func(t *ai.DurableTask) { t.TaskID = "successor" },
				"status": func(t *ai.DurableTask) { t.Status = "UNCERTAIN_SPENT" },
				"phase":  func(t *ai.DurableTask) { t.Phase = "Published" },
				"digest": func(t *ai.DurableTask) { t.InputSHA256 = "sha256:other" },
				"length": func(t *ai.DurableTask) {
					t.Artifacts = append(t.Artifacts[:0:0], t.Artifacts...)
					t.Artifacts[0].Bytes++
				},
				"missing-input": func(t *ai.DurableTask) { t.Artifacts = nil },
			}
			for name, change := range changes {
				t.Run(name, func(t *testing.T) {
					s := &finalPacketStore{semanticIOFake: semanticFixture(), change: change}
					s.t.Phase = phase
					b, err := censusSemanticPacket(context.Background(), s, "run", "exact")
					if err == nil || b != nil {
						t.Fatal("P1: delivered packet after binding change")
					}
					if s.calls != 3 || s.submits != 0 {
						t.Fatal("P2: changed read or submission behavior")
					}
				})
			}
		})
	}
}

func TestSemanticPacketFinalObservation(t *testing.T) {
	for _, mode := range []string{"unchanged", "error", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := &finalPacketStore{semanticIOFake: semanticFixture()}
			sentinel := errors.New("final task observation failed")
			if mode == "error" {
				s.finalError = sentinel
			}
			if mode == "cancel" {
				s.cancel = cancel
			}
			b, err := censusSemanticPacket(ctx, s, "run", "exact")
			switch mode {
			case "unchanged":
				if err != nil || string(b) != string(s.raw) {
					t.Fatal("P1: rejected unchanged packet", err)
				}
			case "error":
				if !errors.Is(err, sentinel) || b != nil {
					t.Fatal("P1: lost observation failure", err)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) || b != nil {
					t.Fatal("P3: delivered canceled packet", err)
				}
			}
			if s.calls != 3 || s.submits != 0 || s.observations != 2 {
				t.Fatal("P2: unexpected operations", s.calls, s.submits, s.observations)
			}
		})
	}
}
