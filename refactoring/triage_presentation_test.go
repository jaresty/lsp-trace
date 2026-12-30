package refactoring

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
)

func TestTriageTaskFirstPresentation(t *testing.T) {
	ctx := context.Background()
	source, dir := triageFixture(t)
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	if err = json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	report.Limitations = []string{strings.Repeat("large retained header provenance\n", 3000)}
	for i := range report.Candidates {
		report.Candidates[i].Limitations = []string{"endpoint evidence"}
	}
	sealReport(&report)
	raw, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(source, raw, 0600); err != nil {
		t.Fatal(err)
	}
	job, err := StartTriage(ctx, source, dir, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	work, err := job.Claim(ctx, "worker", "request")
	if err != nil {
		t.Fatal(err)
	}
	first, err := job.Read(ctx, work.Assignment.Task.ID, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("task-first", func(t *testing.T) {
		text := first.Parts[0].Text
		if !strings.Contains(text, "/Pairs/0") || !strings.Contains(text, "/Candidates/0") {
			t.Fatal("selected pair and first endpoint hidden behind Header")
		}
	})
	t.Run("lossless-and-cursors", func(t *testing.T) {
		if first.Next == "" || first.Qualification != TriageCeiling {
			t.Fatal("qualification or continuation lost")
		}
		replay, err := job.Read(ctx, work.Assignment.Task.ID, first.Replay, 1)
		if err != nil || !reflect.DeepEqual(first, replay) {
			t.Fatal("replay changed", err)
		}
		page := first
		var content []byte
		for {
			for _, part := range page.Parts {
				content = append(content, part.Text...)
			}
			if page.End {
				break
			}
			page, err = job.Read(ctx, work.Assignment.Task.ID, page.Next, 1)
			if err != nil {
				t.Fatal(err)
			}
		}
		restored, err := readablejson.Restore(ctx, content)
		if err != nil {
			t.Fatal(err)
		}
		pairAt := strings.Index(string(restored), `"Pair":`)
		endpointsAt := strings.Index(string(restored), `"Candidates":`)
		headerAt := strings.Index(string(restored), `"Header":`)
		if pairAt < 0 || endpointsAt <= pairAt || headerAt <= endpointsAt {
			t.Fatal("projection is not pair then endpoints then Header")
		}
		var selected struct {
			Qualification string
			Report        publication.StoredObject
			Pair          struct {
				Path  string
				Value json.RawMessage
			}
			Candidates []struct {
				Path  string
				Value json.RawMessage
			}
			Header             map[string]json.RawMessage
			OmittedCollections []string
		}
		if err = json.Unmarshal(restored, &selected); err != nil {
			t.Fatal(err)
		}
		_, pairs, candidates, header, err := triageSelection(ctx, raw, []int{0})
		if err != nil {
			t.Fatal(err)
		}
		equalJSON := func(a, b []byte) bool {
			var x, y any
			return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
		}
		if selected.Qualification != TriageCeiling || selected.Pair.Path != "/Pairs/0" || !equalJSON(selected.Pair.Value, pairs[0]) || len(selected.Candidates) != 2 || len(selected.OmittedCollections) != 7 {
			t.Fatal("selected content or omissions changed")
		}
		for i, c := range selected.Candidates {
			if c.Path != []string{"/Candidates/0", "/Candidates/1"}[i] || !equalJSON(c.Value, candidates[i]) {
				t.Fatal("endpoint raw values changed")
			}
		}
		wantHeader, _ := json.Marshal(header)
		gotHeader, _ := json.Marshal(selected.Header)
		wantReport, _ := json.Marshal(job.state.Report)
		gotReport, _ := json.Marshal(selected.Report)
		if !equalJSON(wantHeader, gotHeader) || !equalJSON(wantReport, gotReport) {
			t.Fatal("header or report provenance changed")
		}
		// Reconstruct the original Header-first content and its genuine revision.
		old := struct {
			Qualification      string
			Report             publication.StoredObject
			Header             map[string]json.RawMessage
			Pair               any
			Candidates         any
			OmittedCollections []string
		}{selected.Qualification, selected.Report, selected.Header, selected.Pair, selected.Candidates, selected.OmittedCollections}
		oldJSON, _ := json.Marshal(old)
		formatted, err := readablejson.Build(ctx, oldJSON)
		if err != nil {
			t.Fatal(err)
		}
		oldContent, _, err := readablejson.Reading(ctx, formatted)
		if err != nil {
			t.Fatal(err)
		}
		oldRevision := triageIdentity(struct {
			Task                    TriageTask
			Format, Grammar, Digest string
			Bytes                   int
		}{work.Assignment.Task, readablejson.ReadingFormat, readablejson.Grammar, triageDigest(oldContent), len(oldContent)})
		stale := triageToken(triageCursor{TriageVersion, job.state.Run, work.Assignment.Task.ID, oldRevision, 0})
		if _, err = job.Read(ctx, work.Assignment.Task.ID, stale, 1); err == nil {
			t.Fatal("old Header-first revision silently rebound")
		}
	})
}
