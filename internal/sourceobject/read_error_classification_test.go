package sourceobject

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"lsp-trace/internal/publication"
)

func TestStoredReadPureAbsenceAndJoinedCauses(t *testing.T) {
	missing := &os.PathError{Op: "open", Path: "selected-object", Err: os.ErrNotExist}
	cleanupCause := errors.New("controlled close failure")
	cleanup := &os.PathError{Op: "close", Path: "selected-object", Err: cleanupCause}
	for _, tc := range []struct {
		name   string
		input  error
		code   Code
		causes []error
	}{
		{"pure", missing, CodeMissing, []error{os.ErrNotExist}},
		{"wrapped-pure", fmt.Errorf("selected read: %w", missing), CodeMissing, []error{os.ErrNotExist}},
		{"integrity", errors.Join(missing, publication.ErrBoundFileLength), CodeCorrupt, []error{os.ErrNotExist, publication.ErrBoundFileLength}},
		{"policy", errors.Join(missing, publication.ErrBoundFilePolicy), CodePolicy, []error{os.ErrNotExist, publication.ErrBoundFilePolicy}},
		{"cancel", errors.Join(missing, context.Canceled), CodePolicy, []error{os.ErrNotExist, context.Canceled}},
		{"deadline", errors.Join(missing, context.DeadlineExceeded), CodePolicy, []error{os.ErrNotExist, context.DeadlineExceeded}},
		{"cleanup", errors.Join(missing, cleanup), CodePolicy, []error{os.ErrNotExist, cleanupCause}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyStoredRead(tc.input)
			if !IsCode(got, tc.code) {
				t.Fatalf("classification=%v want=%s", got, tc.code)
			}
			for _, cause := range tc.causes {
				if !errors.Is(got, cause) {
					t.Fatalf("lost cause %v: %v", cause, got)
				}
			}
			var pathError *os.PathError
			if !errors.As(got, &pathError) || pathError != missing {
				t.Fatal("first typed cause lost")
			}
		})
	}
}
