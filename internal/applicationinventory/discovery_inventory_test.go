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
	review := uint64(2*upper + localInventoryBytes)
	result := uint64(8 * localInventoryBytes)
	for _, tc := range []struct {
		name string
		a, b uint64
		pass bool
	}{{"review equality", durableRunLimit - review, 1, true}, {"review overflow", durableRunLimit - review + 1, 1, false}, {"result equality", 1, durableRunLimit - result, true}, {"result overflow", 1, durableRunLimit - result + 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			p := durableCompletionPlan{Stages: []uint64{1, tc.a, tc.b}, ProposedUpper: upper}
			err := p.fundDiscoveryProjection(false)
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

func TestDiscoveryReviewerStoredViewFunding(t *testing.T) {
	const view, reviewed = 4096, 8192
	read := decisionViewRead(view)
	need := read + reviewed + localInventoryBytes
	for _, short := range []uint64{0, 1} {
		stage := durableRunLimit - need + short
		p := durableCompletionPlan{Stages: []uint64{1, stage, 1}, ProposedUpper: reviewed}
		err := p.fundDiscoveryView(false, view, read)
		if short == 0 && (err != nil || p.Stages[1] != durableRunLimit) {
			t.Fatal("exact stored read not admitted", p.Stages, err)
		}
		if short != 0 && (err == nil || p.PortableDiscovery || p.Stages[1] != stage || p.Stages[2] != 1) {
			t.Fatal("short stored read mutated plan", p.Stages, err)
		}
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
				limit = 16384 + uint64(len("private fixture")) - 1 // one byte below the publication reservation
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

func TestIncrementalForecastIsNotAuthority(t *testing.T) {
	h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, StepByteLimit: durableRunLimit, Completion: durableCompletionPlan{Version: durableQuoteVersion, StateUpper: 1, Stages: []uint64{1, overStepQuote, 1}}}
	if n, _, ok := h.protectedCapacity(); !ok || n != 1 {
		t.Fatal("future forecast blocked paid task", n, ok)
	}
	h.CompletionCursor = 1
	if _, _, ok := h.protectedCapacity(); ok {
		t.Fatal("forecast admitted as current task")
	}
	h.CompletionCursor = 2
	if _, _, ok := h.protectedCapacity(); ok {
		t.Fatal("unpayable stage represented as spent")
	}
	h.CompletionCursor = 0
	h.StepByteLimit = 0
	if _, _, ok := h.protectedCapacity(); ok {
		t.Fatal("fixed-plan grant admitted forecast")
	}
}
