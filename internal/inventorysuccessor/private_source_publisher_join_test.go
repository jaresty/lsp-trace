//go:build darwin || linux

package inventorysuccessor_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// finishSuppliedPublisher owns final cancellation, not a new lifetime. wait must
// use the original publisher-parent context and report whether Wait completed.
func finishSuppliedPublisher(parent context.Context, operatorErr error, cancel context.CancelFunc, wait func(context.Context) (error, bool)) (error, bool) {
	stop := sync.OnceFunc(cancel)
	defer stop()
	if operatorErr != nil {
		stop() // no response/completion is owed after operator failure
	}
	return wait(parent)
}

// awaitSuppliedPublisher never turns an exhausted lifetime into successful
// cleanup. An unavailable completion is explicitly not joined. Buffered genuine
// errors remain observable even when the original deadline is already exhausted.
func awaitSuppliedPublisher(parent context.Context, done <-chan error) (error, bool) {
	select {
	case err := <-done:
		return errors.Join(parent.Err(), err), true
	default:
	}
	select {
	case err := <-done:
		return errors.Join(parent.Err(), err), true
	case <-parent.Done():
		select {
		case err := <-done:
			return errors.Join(parent.Err(), err), true
		default:
			return parent.Err(), false
		}
	}
}

// Pure completion adapter: no exec, SELF, provider, PID, signal or OS Wait.
// The wait-entry barrier holds modeled exit after response visibility. A cancel
// winning that barrier queues a modeled killed result; release first queues exit0.
func TestSuppliedPublisherJoinOrderingPure(t *testing.T) {
	for _, name := range []string{"response-before-exit", "exit-before-return", "genuine-killed", "operator-error", "deadline-exhausted", "parent-cancelled", "deadline-during-wait", "killed-at-deadline"} {
		t.Run(name, func(t *testing.T) {
			deadline := time.Now().Add(time.Second)
			if name == "deadline-exhausted" || name == "killed-at-deadline" {
				deadline = time.Now().Add(-time.Second)
			}
			if name == "deadline-during-wait" {
				deadline = time.Now().Add(10 * time.Millisecond)
			}
			parent, parentStop := context.WithDeadline(context.Background(), deadline)
			defer parentStop()
			if name == "parent-cancelled" {
				parentStop()
			}
			publisher, publisherStop := context.WithCancel(parent)
			defer publisherStop()
			publisherDeadline, _ := publisher.Deadline()
			if !publisherDeadline.Equal(deadline) {
				t.Fatal("changed publisher deadline")
			}
			killed := errors.New("modeled publisher signal: killed (not an OS result)")
			operatorFailure := errors.New("modeled operator failure")
			var operatorErr error
			if name == "operator-error" {
				operatorErr = operatorFailure
			}
			done := make(chan error, 1)
			completed, waitEntered := false, false
			withhold := name == "deadline-exhausted" || name == "parent-cancelled" || name == "deadline-during-wait"
			events := []string{"response-visible", "operator-return"}
			if name == "exit-before-return" {
				done <- nil
				completed = true
				events = []string{"response-visible", "wait-result-exit0", "operator-return"}
			}
			if name == "genuine-killed" || name == "killed-at-deadline" {
				done <- killed
				completed = true
				events = append(events, "independent-killed-result")
			}
			cancelCalls := 0
			cancel := func() {
				cancelCalls++
				reason := "cleanup-after-wait"
				if !waitEntered {
					reason = "success-before-wait"
					if operatorErr != nil {
						reason = "operator-error"
					}
				}
				events = append(events, "cancel:"+reason)
				publisherStop()
				if !completed && !withhold {
					done <- killed
					completed = true
					events = append(events, "wait-result-own-cancel")
				}
			}
			wait := func(ctx context.Context) (error, bool) {
				if ctx != parent {
					t.Fatal("replacement parent context")
				}
				got, _ := ctx.Deadline()
				if !got.Equal(deadline) {
					t.Fatal("renewed deadline")
				}
				waitEntered = true
				events = append(events, "wait-enter")
				if !completed && !withhold {
					if publisher.Err() != nil {
						done <- killed
						events = append(events, "wait-result-cancelled")
					} else {
						done <- nil
						events = append(events, "release-exit0")
					}
					completed = true
				}
				err, joined := awaitSuppliedPublisher(ctx, done)
				events = append(events, "wait-return")
				return err, joined
			}
			err, joined := finishSuppliedPublisher(parent, operatorErr, cancel, wait)
			t.Logf("events=%v operator_error=%t parent_error=%v publisher_error=%v completed_wait=%t cleanup_calls=%d", events, operatorErr != nil, parent.Err(), publisher.Err(), joined, cancelCalls)
			if cancelCalls != 1 || publisher.Err() != context.Canceled && publisher.Err() != context.DeadlineExceeded {
				t.Fatal("cleanup missing or repeated")
			}
			if name == "response-before-exit" || name == "exit-before-return" {
				if err != nil || !joined {
					t.Fatalf("success falsely failed: error_class=%T joined=%t", err, joined)
				}
			} else if name == "genuine-killed" || name == "operator-error" || name == "killed-at-deadline" {
				if !errors.Is(err, killed) || !joined {
					t.Fatal("genuine completion failure lost")
				}
				if name == "operator-error" && operatorErr != operatorFailure {
					t.Fatal("operator error lost")
				}
				if name == "killed-at-deadline" && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal("deadline lost")
				}
			} else {
				want := error(context.DeadlineExceeded)
				if name == "parent-cancelled" {
					want = context.Canceled
				}
				if !errors.Is(err, want) || joined {
					t.Fatal("incomplete wait promoted to success")
				}
			}
		})
	}
}
