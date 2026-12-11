package inventorysuccessor

import (
	"bytes"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"testing"
)

func TestCandidateObservationPayloadDebit(t *testing.T) {
	for _, mode := range []string{"exact", "short-write", "short-verification"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			root, e := publication.OpenRoot(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer root.Close()
			head := filepath.Join(dir, "selected")
			if e = os.WriteFile(head, []byte("already-claimed"), 0600); e != nil {
				t.Fatal(e)
			}
			raw := []byte("0123456789")
			d := candidateObservationDebit{cap: countersV2{WriteBytes: 20, ReadHashBytes: 112}}
			switch mode {
			case "short-write":
				d.cap.WriteBytes--
			case "short-verification":
				d.cap.ReadHashBytes--
			}
			writes, verified := 0, 0
			trace := func(e publication.BoundFileTraceEvent) {
				if e.Stage == "WRITE_FSYNC" && e.OK {
					writes++
				}
				if e.Stage == "TARGET_EQUAL" && e.OK {
					verified++
				}
			}
			e = d.publish(root, raw, trace)
			if mode == "exact" {
				if e != nil || writes != 1 || verified != 1 {
					t.Fatalf("exact: writes=%d verified=%d err=%v", writes, verified, e)
				}
				got, e := os.ReadFile(filepath.Join(dir, "observation.json"))
				if e != nil || !bytes.Equal(got, raw) {
					t.Fatal("wrong publication")
				}
			} else {
				if e == nil || writes != 0 || verified != 0 {
					t.Fatalf("short: writes=%d verified=%d err=%v", writes, verified, e)
				}
				if _, e = os.Stat(filepath.Join(dir, "observation.json")); !os.IsNotExist(e) {
					t.Fatal("short published")
				}
			}
			events := 0
			if d.publish(root, raw, func(publication.BoundFileTraceEvent) { events++ }) == nil || events != 0 {
				t.Fatal("reentered publication")
			}
			got, e := os.ReadFile(head)
			if e != nil || string(got) != "already-claimed" {
				t.Fatal("changed head")
			}
		})
	}
}
