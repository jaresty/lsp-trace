package publication

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMixedBoundaryNilContextRefused(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	p := NewPublisher()
	for _, result := range []Result{
		p.PublishContext(nil, Request{Root: root, Selector: "out", Bytes: []byte("exact")}),
		p.PublishVerifiedGenerationContext(nil, root, []byte("exact"), "fixture"),
	} {
		if result.Err() == nil || result.Receipt != nil {
			t.Fatalf("nil context accepted: %+v", result)
		}
	}
	entries, err := os.ReadDir(root.Path())
	if err != nil || len(entries) != 0 {
		t.Fatalf("nil context effects: %v %v", entries, err)
	}
}

func TestMixedBoundaryPublicationCancellation(t *testing.T) {
	for _, stage := range []string{"PRE", "ENTER", "TARGET", "TEMP_CREATE", "TEMP_SYNC_CLOSE", "NO_REPLACE", "REREAD_EQUAL", "EXIT", "NONE"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			root, err := OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if stage == "PRE" {
				cancel()
			}
			reached := false
			op := NewOperation(NewPublisher(), Request{Root: root, Selector: "result.json", Bytes: []byte("{}"), ArtifactSchemaID: "fixture", Trace: func(e TraceEvent) {
				if e.Stage == stage {
					reached = true
					cancel()
				}
			}})
			result := op.PublishContext(ctx)
			if stage == "NONE" {
				if result.Err() != nil || result.Receipt == nil {
					t.Fatalf("normal publication: %+v", result)
				}
			} else {
				if result.Receipt != nil || !errors.Is(result.Err(), context.Canceled) {
					t.Fatalf("cancellation receipt leaked at %s: %+v", stage, result)
				}
				if stage != "PRE" && !reached {
					t.Fatal("barrier not reached")
				}
			}
			_, err = os.Stat(filepath.Join(dir, "result.json"))
			installed := stage == "NO_REPLACE" || stage == "REREAD_EQUAL" || stage == "EXIT" || stage == "NONE"
			if installed && err != nil || !installed && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("install boundary: %v", err)
			}
			if err := root.ValidatePrivate(); err != nil {
				t.Fatalf("borrowed root closed: %v", err)
			}
			if !errors.Is(op.Publish().Err(), ErrOperationTerminal) {
				t.Fatal("terminal wrapper contract changed")
			}
		})
	}
}
