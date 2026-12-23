//go:build darwin || linux

package publication

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPublicationNamespaceMetadataRecognition(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := PublishBoundFile(root, "record.json", []byte("record"), func([]byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	const lock = ".lsp-trace-candidate-publication.lock"
	if ok, err := root.RecognizePublicationMetadata(lock); !ok || err != nil {
		t.Fatalf("real lock recognition: %v %v", ok, err)
	}
	var names []string
	if err := root.VisitApplicationNamesBounded(1, func(name string) error { names = append(names, name); return nil }); err != nil || !reflect.DeepEqual(names, []string{"record.json"}) {
		t.Fatalf("application coverage/limit: %v %v", names, err)
	}
	if err := root.VisitNamesBounded(1, func(string) error { return nil }); err == nil {
		t.Fatal("raw enumeration silently filtered metadata")
	}
	for _, name := range []string{"unknown.json", ".unknown"} {
		if ok, err := root.RecognizePublicationMetadata(name); ok || err != nil {
			t.Fatal("unknown name recognized", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".unknown"), []byte("ordinary unknown entry"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.VisitApplicationNamesBounded(1, func(string) error { return nil }); err == nil {
		t.Fatal("unknown entry escaped elected application limit")
	}
	if err := os.WriteFile(filepath.Join(dir, lock), []byte("not an empty lock"), 0600); err != nil {
		t.Fatal(err)
	}
	if ok, err := root.RecognizePublicationMetadata(lock); !ok || err == nil {
		t.Fatal("metadata contract not validated")
	}
}

func TestBoundFileEarlyNamespaceAdmissionTrace(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed-root", true: "cancellation-precedes-root"}[canceled], func(t *testing.T) {
			dir := t.TempDir()
			root, err := OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := root.Close(); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if canceled {
				cancel()
			}
			var events []BoundFileTraceEvent
			receipt, err := publishBoundFileWithContext(ctx, root, "target.json", []byte("record"), func([]byte) error { t.Fatal("verifier reached after admission refusal"); return nil }, func(e BoundFileTraceEvent) { events = append(events, e) })
			if receipt != nil || err == nil {
				t.Fatal("early refusal returned success")
			}
			if canceled && !errors.Is(err, context.Canceled) {
				t.Fatal("context error ordering/cause lost", err)
			}
			if len(events) != 2 || events[0].Stage != "OPEN_VALIDATE" || events[0].Result != "NAMESPACE_ADMISSION_STARTED" || !events[0].OK || events[1].Stage != "OPEN_VALIDATE" || events[1].Result != "NAMESPACE_ADMISSION_FAILED" || events[1].OK {
				t.Fatalf("untruthful early trace: %+v", events)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatal("early refusal had filesystem effects", entries, err)
			}
		})
	}
}
