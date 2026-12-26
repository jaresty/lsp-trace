package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

func questionJSON(t *testing.T, args ...string) relationshipAnswer {
	t.Helper()
	var out, diagnostic bytes.Buffer
	args = append(args, "--json")
	if code := runInspect(args, &out, &diagnostic); code != 0 {
		t.Fatalf("code=%d diagnostic=%s", code, &diagnostic)
	}
	var a relationshipAnswer
	if err := json.Unmarshal(out.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	return a
}
func TestInspectRelationshipSelectionAndJSON(t *testing.T) {
	f := offlineRelationshipFixture(t)
	directory := filepath.Dir(f.path)
	a := questionJSON(t, directory, "callers", "B")
	if a.Discovery.Run != f.run || len(a.Discovery.Discovery.Candidates) != 1 || a.Graph == nil || a.Observations == nil || a.Warning != questionWarning {
		t.Fatal("P1/P4 missing question context")
	}
	selected := a.Discovery.Discovery.Candidates[0]
	b := questionJSON(t, directory, "callers", "B", "--file", selected.URI, "--at", fmt.Sprintf("%d:%d", selected.SelectionRange.Start.Line+1, selected.SelectionRange.Start.Character+1))
	if !reflect.DeepEqual(a.Graph, b.Graph) {
		t.Fatal("P1 location refinement changed selected result")
	}
	for _, v := range []*inv.View{a.Graph, a.Observations} {
		if len(v.ReferenceGlobalDependencies) == 0 || v.ReferenceValidation == "" || len(v.ReferenceContentVerified) != 0 || v.Structure != nil {
			t.Fatal("P4/P6 provenance or content boundary", v)
		}
	}
	obs := a.Observations.Relations.Rows[0].Observation
	if !json.Valid(obs.RawEntry) || len(obs.Consumers) == 0 || obs.ExecutionID == "" || obs.RelationBinding != "UNKNOWN" {
		t.Fatal("P4 observation provenance missing")
	}
	outgoing := questionJSON(t, directory, "callees", "A")
	if outgoing.Graph.Relations.Direction != "outgoing" || outgoing.Graph.Relations.Rows[0].Graph.Callee.Name != "B" {
		t.Fatal("P1 wrong direction")
	}
	for _, extra := range [][]string{nil, {"--details"}, {"--raw"}, {"--details", "--raw"}} {
		var out, diagnostic bytes.Buffer
		args := append([]string{directory, "callers", "B"}, extra...)
		if code := runInspect(args, &out, &diagnostic); code != 0 {
			t.Fatal(code, &diagnostic)
		}
		text := out.String()
		details, raw := false, false
		for _, s := range extra {
			details = details || s == "--details"
			raw = raw || s == "--raw"
		}
		if strings.Contains(text, "ReferenceGlobalDependencies") != details {
			t.Fatal("P4 detail identity switch", extra)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, obs.RawEntry); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, compact.String()) != raw {
			t.Fatal("P4 raw switch", extra)
		}
		if !strings.Contains(text, questionWarning) {
			t.Fatal("P2 missing warning")
		}
	}
	for _, extra := range [][]string{nil, {"--file", "not-captured.go"}} {
		var out, diagnostic bytes.Buffer
		name := "MissingName"
		if extra != nil {
			name = "B"
		}
		code := runInspect(append([]string{directory, "callers", name}, extra...), &out, &diagnostic)
		if code == 0 || !strings.Contains(out.String(), "Not found in retained capture") || !strings.Contains(out.String(), questionWarning) || out.Len() > 2200 {
			t.Fatal("P1 compact not-found", code, &out, &diagnostic)
		}
	}
}
func TestInspectRelationshipClosedArguments(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "must-not-exist")
	for _, tail := range [][]string{
		{}, {"B", "--unknown"}, {"B", "--artifact-store", "x"}, {"B", "--size"}, {"B", "--size", "-1"}, {"B", "--size", "99999999999999999999999"},
		{"B", "--size", "1", "--size", "2"}, {"B", "--json", "--json"}, {"B", "--json=true"}, {"B", "--file", "--json"}, {"B", "--file", ""},
		{"B", "--at", "1:1"}, {"B", "--file", "a", "--at", "0:1"}, {"B", "--file", "a", "--at", "1:-1"}, {"B", "--file", "a", "--at", "4294967296:1"},
		{"B", "--observations-after"}, {"B", "--graph-after", ""}, {"B", "extra"}, {"", "--json"},
	} {
		var out, diagnostic bytes.Buffer
		args := append([]string{directory, "callers"}, tail...)
		if _, err := parseRelationshipQuestion(args); err == nil {
			t.Errorf("P5 parser accepted invalid arguments: %v", tail)
		}
		if code := runInspect(args, &out, &diagnostic); code == 0 || out.Len() != 0 || strings.Contains(diagnostic.String(), "configuration") {
			t.Errorf("P5 invalid arguments reached admission: %v %s", tail, &diagnostic)
		}
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatal("P5 invalid invocation touched directory", err)
	}
	for _, args := range [][]string{{directory, "callers", "B", "--size", "0"}, {directory, "callees", "B", "--size", "1000000"}} {
		if _, err := parseRelationshipQuestion(args); err != nil {
			t.Fatal("P5 navigation size rejected", err)
		}
	}
}

func questionCommandArgs(t *testing.T, command string) []string {
	t.Helper()
	// Exercise copy/paste quoting through a POSIX shell, not a home-grown splitter.
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("POSIX continuation shell unavailable")
	}
	cmd := exec.Command(shell, "-c", `set -- `+command+`; shift; printf '%s\000' "$@"`)
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
}
func TestInspectRelationshipContinuationQuoting(t *testing.T) {
	q := relationshipQuestion{Directory: "/tmp/space ' quote $(false); inventory", Verb: "callers", Name: "name ' $(false)", File: "path ' ; file.go", At: "2:3", Size: 2, GraphAfter: "graph/'x", ObservationsAfter: "obs/$y", JSON: true, Details: true, Raw: true}
	args := questionCommandArgs(t, relationshipQuestionCommand(q))
	got, err := parseRelationshipQuestion(args[1:])
	if err != nil {
		t.Fatal(err)
	}
	q.Position = got.Position
	if !reflect.DeepEqual(got, q) {
		t.Fatalf("P3 shell quoting changed arguments: %#v != %#v", got, q)
	}
}

func TestInspectRelationshipBoundEndCursors(t *testing.T) {
	f := offlineRelationshipFixture(t)
	directory := filepath.Dir(f.path)
	a := questionJSON(t, directory, "callers", "B", "--size", "1")
	graphEnd, obsEnd := relationshipContinuation(a.Graph.Page), relationshipContinuation(a.Observations.Page)
	b := questionJSON(t, directory, "callers", "B", "--graph-after", graphEnd, "--size", "1")
	if len(b.Graph.Relations.Rows) != 0 || len(b.Observations.Relations.Rows) != len(a.Observations.Relations.Rows) {
		t.Fatal("P3 finished graph reset")
	}
	c := questionJSON(t, directory, "callers", "B", "--graph-after", graphEnd, "--observations-after", obsEnd)
	if len(c.Graph.Relations.Rows) != 0 || len(c.Observations.Relations.Rows) != 0 || c.Next != "" {
		t.Fatal("P3 end cursors repeated results")
	}
	for _, args := range [][]string{
		{directory, "callers", "B", "--graph-after", obsEnd},
		{directory, "callees", "B", "--graph-after", graphEnd},
		{directory, "callers", "A", "--graph-after", graphEnd},
		{directory, "callers", "B", "--graph-after", "bad"},
	} {
		var out, diagnostic bytes.Buffer
		if runInspect(args, &out, &diagnostic) == 0 || out.Len() != 0 {
			t.Fatal("P3 unbound cursor accepted", args)
		}
	}
	if err := f.owner.Cancel(f.run); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if runInspect([]string{directory, "callers", "B", "--graph-after", graphEnd}, &out, &diagnostic) == 0 || out.Len() != 0 {
		t.Fatal("P3 stale end cursor accepted")
	}
}

type questionReadFunc func(context.Context, inv.RunID, inv.Selection) (inv.View, error)

func (f questionReadFunc) ReadContext(c context.Context, r inv.RunID, s inv.Selection) (inv.View, error) {
	return f(c, r, s)
}

func TestInspectRelationshipAmbiguity(t *testing.T) {
	calls := 0
	reader := questionReadFunc(func(_ context.Context, _ inv.RunID, s inv.Selection) (inv.View, error) {
		if s.Discovery == nil {
			t.Fatal("P1 ambiguous discovery selected relationships")
		}
		calls++
		symbol := inv.RelationshipSymbol{Name: "Same", URI: fmt.Sprintf("file:///work/%d.go", calls), SourceBinding: "UNKNOWN"}
		next := ""
		if calls == 1 {
			next = "candidate-next"
		} else if s.Discovery.Page.After != "candidate-next" {
			t.Fatal("P1 missing candidate continuation")
		}
		return inv.View{Discovery: &inv.DiscoveryView{Availability: "AVAILABLE", Matches: 2, Ambiguous: true, Candidates: []inv.RelationshipSymbol{symbol}}, Page: &inv.PageInfo{Total: 2, Next: next}}, nil
	})
	var out bytes.Buffer
	err := answerRelationshipQuestion(t.Context(), reader, "run", relationshipQuestion{Name: "Same", Verb: "callers", Size: 1}, &out)
	if err == nil || calls != 2 || !strings.Contains(out.String(), "Ambiguous") || !strings.Contains(out.String(), "/work/1.go") || !strings.Contains(out.String(), "/work/2.go") || !strings.Contains(out.String(), "--at") {
		t.Fatal("P1 ambiguity candidates", err, &out)
	}
}

func TestInspectRelationshipCompletePagination(t *testing.T) {
	// Controlled projection transport: unequal section lengths and identical display
	// labels prove orchestration/multiplicity. Canonical cursor validation is separately
	// exercised above against the actual reference owner, not this test double.
	for _, totals := range [][2]int{{5, 2}, {2, 5}, {0, 5}, {5, 0}} {
		reader := questionReadFunc(func(_ context.Context, _ inv.RunID, s inv.Selection) (inv.View, error) {
			if s.Discovery != nil {
				return inv.View{Discovery: &inv.DiscoveryView{Availability: "AVAILABLE", Matches: 1, Candidates: []inv.RelationshipSymbol{{NodeID: "node", Name: "Same"}}}, Page: &inv.PageInfo{Total: 1}}, nil
			}
			q := s.Relations
			idx := 0
			if q.Kind == "observations" {
				idx = 1
			}
			total := totals[idx]
			start := 0
			if q.Page.After != "" {
				parts := strings.Split(q.Page.After, "/")
				if len(parts) != 3 || parts[1] != q.Kind {
					t.Fatal("P3 wrong section binding")
				}
				start, _ = strconv.Atoi(parts[2])
			}
			end := min(start+q.Page.Size, total)
			page := &inv.PageInfo{Revision: q.Kind, Total: total}
			if end < total {
				page.Next = "relationships/" + q.Kind + "/" + strconv.Itoa(end)
			}
			view := inv.View{Page: page, Relations: &inv.RelationsView{Kind: q.Kind, Availability: "AVAILABLE"}}
			for i := start; i < end; i++ {
				r := inv.RelationshipRow{Kind: q.Kind}
				if idx == 0 {
					r.Graph = &inv.RetainedCallRelation{RelationID: strconv.Itoa(i), Caller: inv.RelationshipSymbol{Name: "Same"}, Callee: inv.RelationshipSymbol{Name: "Same"}}
				} else {
					r.Observation = &inv.ProviderCallObservation{ExecutionID: "execution", EntryOrdinal: i, Query: inv.RelationshipSymbol{Name: "Same"}, Endpoint: inv.RelationshipSymbol{Name: "Same"}}
				}
				view.Relations.Rows = append(view.Relations.Rows, r)
			}
			return view, nil
		})
		q := relationshipQuestion{Directory: "/inventory space ' quote", Verb: "callers", Name: "Same", File: "dir/file space.go", Size: 2, JSON: true}
		counts := [2]int{}
		seen := [2]map[string]bool{{}, {}}
		for page := 0; ; page++ {
			if page > 5 {
				t.Fatal("P3 continuation did not finish")
			}
			var out bytes.Buffer
			if err := answerRelationshipQuestion(t.Context(), reader, "run", q, &out); err != nil {
				t.Fatal(err)
			}
			var a relationshipAnswer
			if err := json.Unmarshal(out.Bytes(), &a); err != nil {
				t.Fatal(err)
			}
			for idx, v := range []*inv.View{a.Graph, a.Observations} {
				for _, r := range v.Relations.Rows {
					id := ""
					if r.Graph != nil {
						id = r.Graph.RelationID
					} else {
						id = strconv.Itoa(r.Observation.EntryOrdinal)
					}
					if seen[idx][id] {
						t.Fatal("P3 repeated finished/duplicate-looking row", totals, idx, id)
					}
					seen[idx][id] = true
					counts[idx]++
				}
			}
			if a.Next == "" {
				break
			}
			args := questionCommandArgs(t, a.Next)
			var err error
			q, err = parseRelationshipQuestion(args[1:])
			if err != nil {
				t.Fatal(err)
			}
		}
		if counts != totals {
			t.Fatal("P3 lost rows", counts, totals)
		}
	}
}

func TestInspectRelationshipDirectionRendering(t *testing.T) {
	for _, state := range []string{"FRONTIER", "UNKNOWN", "UNAVAILABLE", "PARTIAL", "SUCCESSFUL_EMPTY", "OBSERVED_NONEMPTY"} {
		v := inv.View{Relations: &inv.RelationsView{Availability: "AVAILABLE", Summary: inv.RelationshipSummary{Directions: []inv.RelationshipDirectionSummary{{State: state, Direction: "incoming"}}}}, Page: &inv.PageInfo{}}
		a := relationshipAnswer{Warning: questionWarning, Discovery: inv.View{Discovery: &inv.DiscoveryView{}}, Graph: &v, Observations: &v}
		var out bytes.Buffer
		if err := writeRelationshipAnswer(&out, relationshipQuestion{Verb: "callers"}, a); err != nil {
			t.Fatal(err)
		}
		for _, term := range []string{state, "No recorded provider query", questionWarning, "Retained graph relations", "Provider-reported observations", "UNKNOWN"} {
			if !strings.Contains(out.String(), term) {
				t.Fatal("P2 qualification missing", state, term)
			}
		}
	}
}
func TestInspectRelationshipCancellationAndWriter(t *testing.T) {
	f := offlineRelationshipFixture(t)
	before, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	q := relationshipQuestion{Directory: filepath.Dir(f.path), Name: "B", Verb: "callers", Size: 1}
	var out bytes.Buffer
	if err := answerRelationshipQuestion(ctx, f.owner, f.run, q, &out); !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatal("P6 cancellation returned content", err)
	}
	if err := answerRelationshipQuestion(t.Context(), f.owner, f.run, q, inventoryBrowseWriteFunc(func([]byte) (int, error) { return 0, io.ErrClosedPipe })); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("P6 writer error hidden", err)
	}
	var diagnostic bytes.Buffer
	if runInventoryWithQuestion(ctx, []string{"read", q.Directory}, nil, &out, &diagnostic, &q) == 0 {
		t.Fatal("P6 canceled admission succeeded")
	}
	after, err := os.ReadFile(f.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("P6 snapshot changed", err)
	}
}
