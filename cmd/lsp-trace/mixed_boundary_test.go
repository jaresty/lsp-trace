package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMixedBoundaryCLIPublicationCancellation(t *testing.T) {
	for _, stage := range []string{"START", "VALIDATED", "STAGED", "BEFORE_INSTALL", "INSTALLED", "COMPLETE", "NONE"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "result.json")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reached := false
			err := publishValidatedBundleObserved(ctx, path, []byte("{}\n"), func([]byte) error { return nil }, func(s string) {
				if s == stage {
					reached = true
					cancel()
				}
			})
			if stage == "NONE" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				if !reached || !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation boundary: reached=%v err=%v", reached, err)
				}
			}
			_, err = os.Stat(path)
			installed := stage == "INSTALLED" || stage == "COMPLETE" || stage == "NONE"
			if installed && err != nil || !installed && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("immutable selector: %v", err)
			}
		})
	}
}
