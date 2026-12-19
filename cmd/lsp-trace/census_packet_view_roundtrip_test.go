//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	dr "lsp-trace/internal/describerequest"
)

func TestPacketViewPresentation(t *testing.T) {
	nested := dr.VariantEPromptPrefix + "Instructions exactly.\n" + ` { "Body": "first\n\tsecond\n", "same": null, "same": [true,false,1e+09,-0,{},[]] } `
	raw, _ := json.Marshal(struct{ Source, Prompt, Repeat string }{"func f() {\n\treturn 42\n}\n", nested, nested})
	cases := [][]byte{raw, []byte(` {"x": "\u0061", "x":"\/", "s":"\ud800", "big":123456789012345678901234567890, "empty":""} `), []byte(`[null,true,false,{},[],"\\u001b","\u001b","雪😀"]`)}
	for _, input := range cases {
		view, err := censusPacketPresentation(context.Background(), input)
		if err != nil {
			t.Fatal(err, string(input))
		}
		again, err := censusPacketPresentation(context.Background(), input)
		if err != nil || !bytes.Equal(view, again) {
			t.Fatal("nondeterministic", err)
		}
		restored, err := censusRestorePacketPresentation(view)
		if err != nil || !bytes.Equal(restored, input) {
			t.Fatalf("loss: %v\n%s", err, view)
		}
		if bytes.Contains(view, []byte{27}) {
			t.Fatal("unsafe control")
		}
		if bytes.Equal(input, raw) {
			if !strings.Contains(string(view), "func f() {\n\treturn 42\n}\n") || strings.Count(string(view), "first\n\tsecond\n") != 2 {
				t.Fatalf("source or repeated prompt not readable: %s", view)
			}
			if !strings.Contains(string(view), `"Prompt": ~prompt `) || !strings.Contains(string(view), `"Repeat": ~prompt `) || strings.Count(string(view), `"same"`) != 4 {
				t.Fatal("lost inline field identity or duplicate occurrence", string(view))
			}
		}
	}
	// Not JSON suffix: retain the original visible string rather than guessing.
	badPrompt, _ := json.Marshal("prefix { not JSON\nsecond line")
	view, err := censusPacketPresentation(context.Background(), badPrompt)
	if err != nil || !strings.Contains(string(view), "prefix { not JSON\nsecond line") || bytes.Contains(view[len(packetReadableGrammar):], []byte("~prompt ")) {
		t.Fatal("guessed nested JSON", err)
	}
}

func decodePacketViewTest(t *testing.T, raw []byte, format string) packetViewPage {
	t.Helper()
	if len(raw) > packetViewLimit || !utf8.Valid(raw) || len(raw) == 0 || raw[len(raw)-1] != '\n' {
		t.Fatalf("wire bound/UTF8/LF: %d", len(raw))
	}
	var p packetViewPage
	if format == "json" {
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	split := bytes.IndexByte(raw, '\n')
	if split < 0 || json.Unmarshal(raw[:split], &p) != nil {
		t.Fatal("text metadata")
	}
	rest := raw[split+1:]
	headerEnd := bytes.IndexByte(rest, '\n')
	if headerEnd < 0 {
		t.Fatal("text frame")
	}
	var n int
	if _, err := fmt.Sscanf(string(rest[:headerEnd]), "--- Content: %d presentation bytes ---", &n); err != nil {
		t.Fatal(err)
	}
	body := rest[headerEnd+1:]
	if len(body) != n+1 {
		t.Fatal("text framing", len(body), n)
	}
	p.Content = string(body[:n])
	return p
}

func TestPacketViewPages(t *testing.T) {
	source := strings.Repeat("雪😀\n\t\\\"<&>\x00\x1b\u202e\u2028", 1600)
	input, _ := json.Marshal(map[string]any{"body": source, "copy": source, "empty": []any{}, "zero": 0})
	full, err := censusPacketPresentation(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			f := packetViewFixture(input)
			store := "/private/" + strings.Repeat("<&>雪\"\\\u202e\U000e0001", 60)
			argv := []string{"packet-view", "run", "exact", "-", "-", "0", format}
			var joined []byte
			count := 0
			for {
				before := f.calls
				raw, err := censusPacketViewOperation(context.Background(), f, argv, store)
				if err != nil {
					t.Fatal(err)
				}
				p := decodePacketViewTest(t, raw, format)
				if p.Offset != len(joined) || p.Next != p.Offset+len(p.Content) || p.Total != len(full) || p.RunID != "run" || p.TaskID != "exact" || p.InputBytes != len(input) || p.InputSHA256 != fmt.Sprintf("sha256:%x", sha256.Sum256(input)) || p.RepresentationSHA256 != fmt.Sprintf("sha256:%x", sha256.Sum256(full)) {
					t.Fatal("pagination identity", p.Offset, p.Next)
				}
				if f.calls-before != (len(input)+32767)/32768 || f.submits != 0 {
					t.Fatal("accounting/submit", f.calls-before, f.submits)
				}
				joined = append(joined, p.Content...)
				count++
				if len(p.NextOperation) == 0 {
					if p.Next != p.Total {
						t.Fatal("truncated")
					}
					break
				}
				expected := []string{"lsp-trace", "census", "durable", "packet-view", "run", "exact", p.InputSHA256, p.RepresentationSHA256, strconv.Itoa(p.Next), format, "--store", store}
				if !reflect.DeepEqual(p.NextOperation, expected) || p.Next <= p.Offset {
					t.Fatal("unpinned continuation", p.NextOperation)
				}
				argv = append([]string(nil), p.NextOperation[3:10]...)
				if count > 1000 {
					t.Fatal("no progress")
				}
			}
			if count < 2 || !bytes.Equal(joined, full) {
				t.Fatal("gap or omission", count)
			}
			restored, err := censusRestorePacketPresentation(joined)
			if err != nil || !bytes.Equal(restored, input) {
				t.Fatal("roundtrip", err)
			}
		})
	}
}

func TestPacketViewRefusals(t *testing.T) {
	raw := []byte(`{"source":"line1\nline2","unicode":"雪"}`)
	view, _ := censusPacketPresentation(context.Background(), raw)
	inputHash := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	viewHash := fmt.Sprintf("sha256:%x", sha256.Sum256(view))
	for _, tc := range []struct {
		name, input, view, format, id string
		offset                        int
	}{
		{"wrong-input", "sha256:bad", "-", "text", "exact", 0},
		{"wrong-view", "-", "sha256:bad", "json", "exact", 0},
		{"empty-input", "", "-", "text", "exact", 0},
		{"empty-view", "-", "", "text", "exact", 0},
		{"placeholder-later", "-", viewHash, "text", "exact", 1},
		{"view-placeholder-later", inputHash, "-", "text", "exact", 1},
		{"negative", "-", "-", "text", "exact", -1},
		{"past-end", inputHash, viewHash, "text", "exact", len(view) + 1},
		{"mid-rune", inputHash, viewHash, "text", "exact", bytes.Index(view, []byte("雪")) + 1},
		{"format", "-", "-", "yaml", "exact", 0},
		{"stale", "-", "-", "text", "other", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := packetViewFixture(raw)
			b, err := censusPacketView(context.Background(), f, "run", tc.id, tc.input, tc.view, tc.offset, tc.format, "/store")
			if err == nil || b != nil || f.submits != 0 {
				t.Fatal("did not fail closed", err)
			}
		})
	}
	for _, phase := range []string{"Reviewer", "GroupDecision", "Published", "PrepareFolder"} {
		f := packetViewFixture(raw)
		f.t.Phase = phase
		if b, e := censusPacketView(context.Background(), f, "run", "exact", "-", "-", 0, "text", "/store"); e == nil || b != nil || f.calls != 0 {
			t.Fatal("wrong phase", phase)
		}
	}
	for _, status := range []string{"PUBLISHED", "COMPLETE", "FAILED"} {
		f := packetViewFixture(raw)
		f.t.Status = status
		if b, e := censusPacketView(context.Background(), f, "run", "exact", "-", "-", 0, "text", "/store"); e == nil || b != nil || f.calls != 0 {
			t.Fatal("terminal", status)
		}
	}
	f := packetViewFixture(raw)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if b, e := censusPacketView(ctx, f, "run", "exact", "-", "-", 0, "text", "/store"); e == nil || b != nil || f.calls != 0 {
		t.Fatal("canceled")
	}
	f.t.RunID = strings.Repeat("<", packetViewLimit)
	if b, e := censusPacketView(context.Background(), f, f.t.RunID, "exact", "-", "-", 0, "text", "/store"); e == nil || b != nil {
		t.Fatal("oversized metadata")
	}
}

type packetViewChangingStore struct {
	*semanticIOFake
	tasks    int
	changeAt int
	change   func(*ai.DurableTask)
}

func (s *packetViewChangingStore) Task(ctx context.Context, run, id string) (ai.DurableTask, error) {
	s.tasks++
	if s.tasks == s.changeAt {
		s.change(&s.t)
	}
	return s.semanticIOFake.Task(ctx, run, id)
}
func TestPacketViewFinalChecks(t *testing.T) {
	for _, at := range []int{2, 3, 4} {
		for _, change := range []string{"status", "phase", "hash", "size", "sequence", "cancel"} {
			t.Run(fmt.Sprintf("%d/%s", at, change), func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				s := &packetViewChangingStore{semanticIOFake: packetViewFixture([]byte(`{"x":1}`)), changeAt: at, change: func(task *ai.DurableTask) {
					switch change {
					case "status":
						task.Status = "COMPLETE"
					case "phase":
						task.Phase = "Reviewer"
					case "hash":
						task.InputSHA256 = "sha256:bad"
					case "size":
						task.Artifacts[0].Bytes++
					case "sequence":
						task.Sequence++
					case "cancel":
						cancel()
					}
				}}
				b, err := censusPacketView(ctx, s, "run", "exact", "-", "-", 0, "text", "/store")
				if err == nil || b != nil || s.submits != 0 {
					t.Fatal("task changed but delivered", change, at)
				}
			})
		}
	}
}

func TestPacketViewAdvertisedHashAndChangedInput(t *testing.T) {
	f := semanticFixture()
	b, e := censusPacketView(context.Background(), f, "run", "exact", f.t.InputSHA256, "-", 0, "json", "/store")
	if e != nil {
		t.Fatal(e)
	}
	p := decodePacketViewTest(t, b, "json")
	if p.InputSHA256 != f.t.InputSHA256 {
		t.Fatal("advertised hash ignored")
	}
	// A legacy task can keep the same identity and byte count: actual hash pins
	// still prevent substituting different same-length bytes between pages.
	f.t.InputSHA256 = ""
	f.raw[15] = 'y'
	b, e = censusPacketView(context.Background(), f, "run", "exact", p.InputSHA256, p.RepresentationSHA256, p.Next, "json", "/store")
	if e == nil || b != nil {
		t.Fatal("silently rebased legacy input")
	}
	for _, mode := range []string{"task", "offset", "total", "empty", "digest"} {
		f := semanticFixture()
		f.corrupt = mode
		if b, e := censusPacketView(context.Background(), f, "run", "exact", "-", "-", 0, "json", "/store"); e == nil || b != nil {
			t.Fatal("corrupt packet accepted", mode)
		}
	}
}

func TestPacketViewAdvertisementBoundaries(t *testing.T) {
	for _, phase := range []string{"Describe", "GroupDecision", "Reviewer", "Published"} {
		for _, status := range []string{"PENDING", "PUBLISHED"} {
			f := packetViewFixture([]byte(`{}`))
			f.t.Phase = phase
			f.t.Status = status
			f.t.Contract.Operations = map[string][]string{"read": {"lsp-trace", "census", "durable", "read", "run", "exact", "input", "0", "32768", "--publication-root", "/parent"}, "submit": {"lsp-trace", "census", "durable", "submit", "run", "exact", "interpreter", "--publication-root", "/parent"}}
			task := censusTaskStoreContext(f.t, "/parent pinned")
			op := task.Contract.Operations["packet_view"]
			if (len(op) > 0) != (phase == "Describe" && status == "PENDING") {
				t.Fatal("advertisement", phase, status)
			}
			if len(op) > 0 && (op[len(op)-2] != "--publication-root" || op[len(op)-1] != "/parent pinned") {
				t.Fatal("parent semantics lost", op)
			}
			if status == "PENDING" {
				for _, key := range []string{"read", "submit", "packet", "answer"} {
					if len(task.Contract.Operations[key]) == 0 {
						t.Fatal("old operation removed", key)
					}
				}
			}
		}
	}
}
