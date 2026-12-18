//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"lsp-trace/internal/aggregateview"
	ai "lsp-trace/internal/applicationinventory"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
)

func TestAggregateView(t *testing.T) {
	for _, phase := range []string{"GroupDecision", "Reviewer"} {
		t.Run(phase, func(t *testing.T) {
			f := semanticFixture()
			f.t.Phase = phase
			offset := 0
			pin := "-"
			var combined []byte
			pages := 0
			for {
				raw, e := censusAggregateView(context.Background(), f, "run", "exact", f.t.InputSHA256, pin, offset, "/private/store")
				if e != nil {
					t.Fatal(e)
				}
				if len(raw)+1 > aggregatePageLimit {
					t.Fatal("oversized page")
				}
				var p aggregatePage
				if json.Unmarshal(raw, &p) != nil {
					t.Fatal("invalid page")
				}
				if p.Offset != offset || p.Next <= offset || p.InputBytes != len(f.raw) || !strings.Contains(p.Qualification, "NO_READING_CLAIM") {
					t.Fatal("metadata")
				}
				combined = append(combined, p.Content...)
				pages++
				pin = p.RepresentationSHA256
				offset = p.Next
				if p.Next == p.Total {
					if p.NextOperation != nil {
						t.Fatal("terminal continuation")
					}
					break
				}
				if strings.Join(p.NextOperation, " ") != fmt.Sprintf("lsp-trace census durable aggregate-view run exact %s %s %d --store /private/store", f.t.InputSHA256, pin, offset) {
					t.Fatal("continuation", p.NextOperation)
				}
			}
			restored, e := aggregateview.Restore(context.Background(), combined)
			if e != nil || !bytes.Equal(restored, f.raw) {
				t.Fatal("reconstruction", e)
			}
			if fmt.Sprintf("sha256:%x", sha256.Sum256(combined)) != pin || f.calls != pages*3 || f.submits != 0 {
				t.Fatal("identity or accounting path")
			}
		})
	}
}

func TestAggregateViewRefusals(t *testing.T) {
	for _, mode := range []string{"stale", "phase", "input", "view", "offset", "continuation-pin", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			f := semanticFixture()
			f.t.Phase = "Reviewer"
			id := "exact"
			input := f.t.InputSHA256
			view := "-"
			offset := 0
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch mode {
			case "stale":
				id = "old"
			case "phase":
				f.t.Phase = "Describe"
			case "input":
				input = "wrong"
			case "view":
				view = "wrong"
			case "offset":
				offset = -1
			case "continuation-pin":
				offset = 1
			case "cancel":
				cancel()
			}
			b, e := censusAggregateView(ctx, f, "run", id, input, view, offset, "/private/store")
			if e == nil || b != nil {
				t.Fatal("refusal missing")
			}
			if f.submits != 0 {
				t.Fatal("submitted")
			}
		})
	}
}

func TestAggregateViewUnicodeAndEscapedBound(t *testing.T) {
	f := semanticFixture()
	f.raw, _ = json.Marshal(map[string]string{"body": strings.Repeat("日本語\\\"\n\t\u001b", 6000)})
	f.t.Phase = "Reviewer"
	f.t.InputSHA256 = fmt.Sprintf("sha256:%x", sha256.Sum256(f.raw))
	f.t.Artifacts = []sc.DurableDescribeArtifactV1{{ID: "input", Bytes: len(f.raw)}}
	var assembled []byte
	pin := "-"
	for i := 0; ; i++ {
		if i >= 100 {
			t.Fatal("nonterminating pages")
		}
		raw, err := censusAggregateView(context.Background(), f, "run", "exact", f.t.InputSHA256, pin, len(assembled), "/private/日本/store")
		if err != nil || len(raw)+1 > aggregatePageLimit || !utf8.Valid(raw) {
			t.Fatal("escaped page bound", err, len(raw))
		}
		var page aggregatePage
		if json.Unmarshal(raw, &page) != nil || !utf8.ValidString(page.Content) {
			t.Fatal("unicode page")
		}
		assembled = append(assembled, page.Content...)
		pin = page.RepresentationSHA256
		if page.Next == page.Total {
			break
		}
	}
	restored, err := aggregateview.Restore(context.Background(), assembled)
	if err != nil || !bytes.Equal(restored, f.raw) {
		t.Fatal("unicode reconstruction", err)
	}
}

type aggregateChangingStore struct {
	*semanticIOFake
	observations, changeAt int
	cancel                 context.CancelFunc
}

func (s *aggregateChangingStore) Task(ctx context.Context, run, id string) (ai.DurableTask, error) {
	s.observations++
	t, err := s.semanticIOFake.Task(ctx, run, id)
	if s.observations == s.changeAt {
		if s.cancel != nil {
			s.cancel()
		} else {
			t.Status = "UNCERTAIN_SPENT"
		}
	}
	return t, err
}
func TestAggregateViewFinalObservation(t *testing.T) {
	for _, at := range []int{3, 4} {
		for _, cancellation := range []bool{false, true} {
			ctx, cancel := context.WithCancel(context.Background())
			s := &aggregateChangingStore{semanticIOFake: semanticFixture(), changeAt: at}
			s.t.Phase = "Reviewer"
			if cancellation {
				s.cancel = cancel
			}
			b, err := censusAggregateView(ctx, s, "run", "exact", s.t.InputSHA256, "-", 0, "/private/store")
			cancel()
			if err == nil || b != nil || s.submits != 0 {
				t.Fatal("late observation accepted", at, cancellation, err)
			}
		}
	}
}
func TestAggregateViewOffsetBoundaries(t *testing.T) {
	f := semanticFixture()
	f.t.Phase = "Reviewer"
	f.raw = []byte(`{"unicode":"日本語"}`)
	f.t.InputSHA256 = fmt.Sprintf("sha256:%x", sha256.Sum256(f.raw))
	f.t.Artifacts = []sc.DurableDescribeArtifactV1{{ID: "input", Bytes: len(f.raw)}}
	representation, err := aggregateview.Build(context.Background(), f.raw)
	if err != nil {
		t.Fatal(err)
	}
	pin := fmt.Sprintf("sha256:%x", sha256.Sum256(representation))
	inside := bytes.Index(representation, []byte("日")) + 1
	for _, offset := range []int{inside, len(representation) + 1, len(representation)} {
		b, err := censusAggregateView(context.Background(), f, "run", "exact", f.t.InputSHA256, pin, offset, "/private/store")
		if offset != len(representation) {
			if err == nil || b != nil {
				t.Fatal("invalid boundary accepted", offset)
			}
			continue
		}
		var page aggregatePage
		if err != nil || json.Unmarshal(b, &page) != nil || page.Content != "" || page.Next != page.Total || page.NextOperation != nil {
			t.Fatal("terminal offset", err)
		}
	}
}

func TestAggregateViewPublicationRootAndTerminal(t *testing.T) {
	f := semanticFixture()
	f.t.Phase = "Reviewer"
	f.t.Contract.Operations = map[string][]string{"read": {"lsp-trace", "census", "durable", "read", "run", "exact", "input", "0", "32768", "--publication-root", "/private/parent"}}
	got := censusAdvertiseSemanticIO(f.t).Contract.Operations["aggregate_view"]
	if !strings.HasSuffix(strings.Join(got, " "), "--publication-root /private/parent") {
		t.Fatal("lost public root", got)
	}
	delete(f.t.Contract.Operations, "aggregate_view")
	f.t.Status = "PUBLISHED"
	if censusAdvertiseSemanticIO(f.t).Contract.Operations["aggregate_view"] != nil {
		t.Fatal("advertised terminal task")
	}
}

func TestAggregateViewAdvertisement(t *testing.T) {
	for _, phase := range []string{"GroupDecision", "Reviewer", "Describe"} {
		f := semanticFixture()
		f.t.Phase = phase
		f.t.Contract.Operations = map[string][]string{"read": {"lsp-trace", "census", "durable", "read", "run", "exact", "input", "0", "32768", "--store", "/private/store"}}
		got := censusAdvertiseSemanticIO(f.t).Contract.Operations["aggregate_view"]
		if phase == "Describe" {
			if got != nil {
				t.Fatal("record task advertised aggregate")
			}
			continue
		}
		want := "lsp-trace census durable aggregate-view run exact " + f.t.InputSHA256 + " - 0 --store /private/store"
		if strings.Join(got, " ") != want {
			t.Fatal("advertisement", got)
		}
	}
}
