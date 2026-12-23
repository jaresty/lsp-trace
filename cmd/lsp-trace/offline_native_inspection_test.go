package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

func TestOfflineSavedFailureCategories(t *testing.T) {
	marker := errors.New("HARMLESS_PROVIDER_DETAIL_4634")
	for _, tc := range []struct {
		name, code string
		cause      error
	}{
		{"opaque", "NATIVE_ADMISSION_FAILED", marker},
		{"size", "SIZE_LIMIT", publication.ErrBoundFileLimit},
		{"source-size", "SIZE_LIMIT", &sourceobject.Error{Code: sourceobject.CodeLimit}},
		{"mixed-corrupt-size", "NATIVE_ADMISSION_FAILED", errors.Join(&sourceobject.Error{Code: sourceobject.CodeCorrupt}, publication.ErrBoundFileLimit)},
		{"legacy-policy-size", "UNSUPPORTED_ACCOUNTING_STORE", errors.Join(&publication.StoragePolicyError{}, publication.ErrBoundFileLimit)},
		{"cancel", "CANCELED", errors.Join(marker, context.Canceled)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := savedFailure("NATIVE_ADMISSION_FAILED", "restore exact evidence", tc.cause)
			var typed *savedResultError
			if !errors.As(err, &typed) || typed.Code != tc.code || !errors.Is(err, tc.cause) || bytes.Contains([]byte(err.Error()), []byte(marker.Error())) {
				t.Fatalf("typed category/cause/disclosure: %v", err)
			}
		})
	}
}

func TestOfflineSavedHelp(t *testing.T) {
	for _, command := range []string{"render", "inspect"} {
		t.Run(command, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := runRender([]string{"--help"}, &out, &stderr)
			if command == "inspect" {
				out.Reset()
				stderr.Reset()
				code = runInspect([]string{"--help"}, &out, &stderr)
			}
			if code != 0 || !bytes.Contains(stderr.Bytes(), []byte("--artifact-store ROOT")) || !bytes.Contains(stderr.Bytes(), []byte("saved native")) {
				t.Fatalf("saved native help missing: code=%d stderr=%s", code, &stderr)
			}
		})
	}
}
