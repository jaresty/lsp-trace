//go:build darwin || linux

package applicationinventory

import (
	"context"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDiscoveryFileQuote(t *testing.T) {
	const upper = 4096
	review := discoveryProjectionCost(upper, upper) + 4*localInventoryBytes
	result := uint64(8 * localInventoryBytes)
	for _, tc := range []struct {
		name string
		a, b uint64
		pass bool
	}{{"review equality", durableRunLimit - review, 1, true}, {"review overflow", durableRunLimit - review + 1, 1, false}, {"result equality", 1, durableRunLimit - result, true}, {"result overflow", 1, durableRunLimit - result + 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			p := durableCompletionPlan{Stages: []uint64{1, tc.a, tc.b}, ProposedUpper: upper}
			err := p.fundDiscoveryFile()
			if (err == nil) != tc.pass || p.PortableDiscovery != tc.pass {
				t.Fatal(p, err)
			}
			a, b := tc.a, tc.b
			if tc.pass {
				a += review
				b += result
			}
			if p.Stages[1] != a || p.Stages[2] != b {
				t.Fatal("partial or incorrect reservation", p.Stages)
			}
		})
	}
}

func TestDiscoveryFilePrivatePublicationRefusals(t *testing.T) {
	for _, kind := range []string{"budget", "symlink", "collision"} {
		t.Run(kind, func(t *testing.T) {
			root, e := filepath.EvalSymlinks(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			dest := filepath.Join(root, "publication")
			outside := filepath.Join(root, "outside")
			if e = os.WriteFile(outside, []byte("keep"), 0600); e != nil {
				t.Fatal(e)
			}
			limit := uint64(1 << 20)
			if kind == "budget" {
				limit = 32768
			}
			b, e := sc.NewCallerBudgetV3(time.Now().Add(time.Minute), limit)
			if e != nil {
				t.Fatal(e)
			}
			attempted := false
			_, e = publishV3(context.Background(), dest, []ArtifactV3{{Name: "inventory.json", Bytes: []byte("private fixture")}}, b, func(phase string) error {
				if phase != "write:inventory.json" {
					return nil
				}
				attempted = true
				switch kind {
				case "symlink":
					return os.Symlink(outside, filepath.Join(dest, "inventory.json"))
				case "collision":
					return os.WriteFile(filepath.Join(dest, "inventory.json"), []byte("collision"), 0600)
				}
				return nil
			})
			if e == nil || attempted != (kind != "budget") {
				t.Fatal("wrong refusal", kind, attempted, e)
			}
			if _, e = os.Stat(dest); !os.IsNotExist(e) {
				t.Fatal("partial publication", e)
			}
			raw, e := os.ReadFile(outside)
			if e != nil || string(raw) != "keep" {
				t.Fatal("external target changed", e)
			}
		})
	}
}

func TestDiscoverySelectionDoesNotInventAnExcerpt(t *testing.T) {
	for _, body := range []string{"πrice", "bad\nname", "1 + 2"} {
		o := portableObservation{End: portablePoint{Character: len(body)}, SelectionEnd: portablePoint{Character: len(body)}}
		attributeDiscoverySelection(&o, body)
		if o.Status != "UNKNOWN" || o.Excerpt != "" || o.Identifier != "" {
			t.Fatal(body, o)
		}
	}
}
