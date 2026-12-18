package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type checkedWindow struct{ max, n int }

func (w *checkedWindow) Write(b []byte) (int, error) {
	if len(b) > portableWindow {
		return 0, ErrDurableInventory
	}
	w.max = max(w.max, len(b))
	w.n += len(b)
	return len(b), nil
}
func TestPrivateStreamWitness(t *testing.T) {
	ctx := context.Background()
	model := struct {
		Role   string
		Traces map[string]json.RawMessage
	}{strings.Repeat("a<π界\u2028", 17000), map[string]json.RawMessage{"unmatched": json.RawMessage(`{"target":"unmatched"}`)}}
	want, e := json.Marshal(model)
	if e != nil {
		t.Fatal(e)
	}
	s := &portableStream{ctx: ctx, model: model, upper: len(want)}
	var w checkedWindow
	s.bytes, s.digest, e = s.pass(ctx, &w)
	if e != nil || s.bytes != len(want) || w.n != len(want) || w.max != portableWindow {
		t.Fatal("invalid bounded write", w, s.bytes, e)
	}
	t.Logf("file bytes %d, largest encoder write %d", w.n, w.max)
	short := *s
	short.upper--
	if _, _, e = short.pass(ctx, io.Discard); e == nil {
		t.Fatal("ignored stream funding")
	}
	other := []ArtifactV3{{"report.json", []byte("{}")}}
	// This uses the explicitly limited legacy budget, not semantic observations.
	// The publication reserves final payload lengths plus the manifest allowance
	// once before effects; copying/verification is not a second byte reservation.
	quote := uint64(16384 + len(other[0].Bytes) + len(want))
	for _, arm := range []string{"exact", "one-short", "tamper-before-install", "cancel-before-install"} {
		t.Run(arm, func(t *testing.T) {
			parent, e := filepath.EvalSymlinks(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			dest := filepath.Join(parent, "out")
			limit := quote
			if arm == "one-short" {
				limit--
			}
			b, e := sc.NewCallerBudgetV3(time.Now().Add(time.Minute), limit)
			if e != nil {
				t.Fatal(e)
			}
			live, cancel := context.WithCancel(ctx)
			defer cancel()
			entered := false
			m, e := publishWithStream(live, dest, other, b, func(p string) error {
				entered = true
				if p == "readback:inventory.json" {
					if _, e := os.Stat(filepath.Join(dest, "inventory.json")); !os.IsNotExist(e) {
						t.Fatal("prefix visible")
					}
					if arm == "tamper-before-install" {
						f, e := os.OpenFile(filepath.Join(dest, ".inventory-staging"), os.O_WRONLY, 0)
						if e != nil {
							return e
						}
						if _, e = f.WriteAt([]byte("!"), 65536); e != nil {
							t.Fatal(e)
						}
						return f.Close()
					}
					if arm == "cancel-before-install" {
						cancel()
					}
				}
				return nil
			}, s)
			if arm != "exact" {
				if e == nil || len(m.Artifacts) != 0 || entered != (arm != "one-short") {
					t.Fatal("wrong refusal custody", entered, e)
				}
				if _, e = os.Stat(dest); !os.IsNotExist(e) {
					t.Fatal("partial output")
				}
				return
			}
			if used, _ := b.Usage(); used != quote || m.CallerBytes != quote {
				t.Fatal("publication reservation arithmetic", used, m.CallerBytes, quote)
			}
			got, re := os.ReadFile(filepath.Join(dest, "inventory.json"))
			if e != nil || re != nil || !bytes.Equal(got, want) || len(m.Artifacts) != 2 || m.Artifacts[1].SHA256 != s.digest {
				t.Fatal("stream changed JSON", e, re)
			}
		})
	}
}
