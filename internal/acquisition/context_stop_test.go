package acquisition

import (
	"context"
	"errors"
	"testing"
)

func TestContextStopCauses(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		outcome string
		cause   ContextStopCause
	}{
		{"caller-canceled", context.Canceled, "CANCELED", ContextCanceled},
		{"context-deadline", errors.Join(errors.New("operation"), context.DeadlineExceeded), "TIMED_OUT", ContextDeadline},
		{"same-text-is-not-context", errors.New("context canceled"), "", ""},
		{"resource-refusal", errors.New("EVIDENCE_BYTES"), "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outcome, cause := ContextStop(tc.err)
			if outcome != tc.outcome || cause != tc.cause {
				t.Fatalf("context cause %s/%s", outcome, cause)
			}
		})
	}
}
