package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceposition"
	"lsp-trace/internal/testgit"
	inv "lsp-trace/inventory"
	st "lsp-trace/structure"
)

// Deliberately separate from the historical mixed-graph oracle. This oracle
// checks fixture facts and joins itself, not by calling product revalidation.
func checkCaptureNativePartition(v inv.View, refs *inv.ReferenceExport, rows []inv.IndexEntry, uri string, source []byte) error {
	fail := func(s string) error { return fmt.Errorf("capture tiny fixture correspondence: %s", s) }
	if v.Structure == nil || refs == nil || v.CaptureEvidence == nil {
		return fail("missing native evidence")
	}
	var d st.CaptureResult
	if err := json.Unmarshal(v.Structure.Proposal, &d); err != nil {
		return err
	}
	if d.Version != "lsp-trace.structure-capture.v2" || d.Policy.ID != "capture-exact-subject-directed-observation-units/v2" || d.Authority != 0 || d.Accepted || d.Completeness != "UNKNOWN" || d.Absence != "PROHIBITED" || d.AnalyzedVersion != "ANALYZED_VERSION_UNVERIFIED" || d.Request.Mode != st.CaptureCommunities || d.CaptureStatus != "completed" || d.CaptureFailure != "" || d.Numerical == nil {
		return fail("qualification")
	}
	for _, text := range []string{"authority=0", "accepted=false", "completeness=UNKNOWN", "absence=PROHIBITED", "ANALYZED_VERSION_UNVERIFIED"} {
		if !strings.Contains(refs.Qualification, text) {
			return fail("export qualification")
		}
	}
	if refs.RevisionKind != "CONTENT_SHA256" || refs.DocumentVersion != "NOT_REPORTED" || !reflect.DeepEqual(refs.Context, d.Scope.Context) {
		return fail(fmt.Sprintf("source qualification: revision=%q document=%q context encoding=%q", refs.RevisionKind, refs.DocumentVersion, refs.Context.PositionEncoding))
	}
	evidence := v.CaptureEvidence
	if evidence.Manifest.Version != census.CaptureVersion || evidence.Manifest.Status != "completed" || evidence.Manifest.Evidence == nil || *evidence.Manifest.Evidence != d.Capture || refs.Acquisition != d.Capture || evidence.Invocation == nil || evidence.State == nil {
		return fail("capture reference join")
	}
	if evidence.SourceVerification != "DEFERRED" || !strings.Contains(evidence.ConsumerReadiness, "NOT_ADMITTED") {
		return fail("capture qualification")
	}
	if evidence.State.Failure != "" || evidence.State.Phase != "queried" || evidence.State.Encoding != "utf-16" || evidence.Invocation.GitBefore.Status != "clean" || evidence.State.GitAfter.Status != "clean" {
		return fail("acquisition completion")
	}
	if !reflect.DeepEqual(d.Plan, evidence.Invocation.Plan) || !reflect.DeepEqual(d.Roots, v.Structure.CaptureRoots) || !reflect.DeepEqual(d.SelectedSources, evidence.Invocation.Sources) || !reflect.DeepEqual(d.Traversals, evidence.State.Traversals) {
		return fail("native evidence projection")
	}
	hash := fmt.Sprintf("sha256:%x", sha256.Sum256(source))
	if d.Plan == nil || d.Plan.Version != provider.CapturePlanVersion || d.Plan.DownDepth != 1 || d.Plan.UpDepth != 0 || len(d.Plan.Queries) != 2 || len(d.Roots) != 2 || len(d.Subjects) != 2 || len(refs.Members) != 2 {
		return fail("two selected seeds/subjects")
	}
	selected := 0
	for _, s := range d.SelectedSources {
		if s.File.URI == uri {
			selected++
			if s.File.Path != "tiny.go" || s.File.LanguageID != "go" || s.Git == nil || s.Object == nil || s.Object.Digest != hash || s.Object.ByteLength != uint64(len(source)) || s.Git.Digest != hash || s.Git.ByteLength != uint64(len(source)) || s.Git.Path != "tiny.go" || s.Git.Blob == "" || len(s.PositionChecks) != 2 || !s.PositionChecks[0] || !s.PositionChecks[1] {
				return fail("selected source digest/length")
			}
		}
	}
	if selected != 1 {
		return fail("selected source identity")
	}
	key := func(ids []string) string {
		x := append([]string(nil), ids...)
		sort.Strings(x)
		return strings.Join(x, "\x00")
	}
	lines := strings.Split(string(source), "\n")
	occurrences := map[string]st.CaptureOccurrence{}
	names := map[string]string{}
	subjects := map[string]st.CaptureSubject{}
	for _, s := range d.Subjects {
		if s.ID == "" || subjects[s.ID].ID != "" || !s.SelectedFile || s.SupportSource || s.ExtentDisposition != "UNIQUE" || len(s.Extents) != 2 || len(s.Occurrences) == 0 || s.DefaultOccurrence == "" {
			return fail("subject identity/extent")
		}
		subjects[s.ID] = s
	}
	// Independently enumerate original wire observations, without product projection.
	type originalSymbol struct {
		Name, URI             string
		Range, SelectionRange sourceposition.Range
	}
	originals := map[string]originalSymbol{}
	originalKey := func(attempt int, path []census.CaptureSymbolStep) string {
		raw, _ := json.Marshal(path)
		return fmt.Sprintf("%d:%s", attempt, raw)
	}
	attempts := map[string]provider.CaptureAttempt{}
	for index, a := range evidence.State.Attempts {
		if a.ID == "" || attempts[a.ID].ID != "" || a.Error != "" || (!a.Attempted && (a.Outcome != "unqueried" || a.Reason != "not-requested")) {
			return fail(fmt.Sprintf("attempt provenance: id=%s method=%s attempted=%t outcome=%s reason=%s error=%s", a.ID, a.Method, a.Attempted, a.Outcome, a.Reason, a.Error))
		}
		attempts[a.ID] = a
		if !a.Attempted {
			continue
		}
		var wire []json.RawMessage
		if err := json.Unmarshal(a.Result, &wire); err != nil {
			return fail("original result array")
		}
		for i, raw := range wire {
			path := []census.CaptureSymbolStep{{Kind: "result", Index: i}}
			switch a.Method {
			case "textDocument/documentSymbol", "textDocument/prepareCallHierarchy":
			case "callHierarchy/outgoingCalls":
				var call struct{ To json.RawMessage }
				if json.Unmarshal(raw, &call) != nil || len(call.To) == 0 {
					return fail("original outgoing item")
				}
				raw = call.To
				path = append(path, census.CaptureSymbolStep{Kind: "to", Index: -1})
			default:
				return fail("unexpected original symbol method")
			}
			var symbol originalSymbol
			if json.Unmarshal(raw, &symbol) != nil {
				return fail("original symbol shape")
			}
			if a.Method == "textDocument/documentSymbol" {
				var params struct{ TextDocument struct{ URI string } }
				if json.Unmarshal(a.Params, &params) != nil {
					return fail("original document params")
				}
				symbol.URI = params.TextDocument.URI
			}
			originals[originalKey(index, path)] = symbol
		}
	}
	seenOriginals := map[string]bool{}
	observed := map[string]map[sourceposition.Range][]string{}
	allTokens := map[string][]string{}
	for _, o := range d.Occurrences {
		s := o.Symbol
		line := 1
		if s.Name == "Callee" {
			line = 2
		} else if s.Name != "Caller" {
			return fail("foreign function")
		}
		outer := sourceposition.Range{Start: sourceposition.Position{Line: uint32(line)}, End: sourceposition.Position{Line: uint32(line), Character: uint32(len(lines[line]))}}
		selection := sourceposition.Range{Start: sourceposition.Position{Line: uint32(line), Character: 5}, End: sourceposition.Position{Line: uint32(line), Character: 11}}
		wantRange := selection
		switch s.Locator.Method {
		case "textDocument/documentSymbol":
			wantRange = outer
		case "textDocument/prepareCallHierarchy", "callHierarchy/outgoingCalls":
		default:
			return fail("unexpected occurrence method")
		}
		if s.Occurrence == "" || occurrences[s.Occurrence].Symbol.Occurrence != "" || subjects[s.Subject].ID == "" || s.URI != uri || s.Encoding != "utf-16" || s.Source == nil || s.Source.Digest != hash || s.Source.ByteLength != uint64(len(source)) || s.Range == nil || *s.Range != wantRange || s.SelectionRange == nil || *s.SelectionRange != selection || !s.Readable || s.SourceResolution != "verified-selected-source" || !o.SelectedFile || o.SupportSource || o.Disposition != "QUALIFIED" || s.Repository == nil || !reflect.DeepEqual(s.Repository, evidence.Invocation.GitBefore.Repository) {
			return fail(fmt.Sprintf("occurrence source/range: %s at %s (%s)", s.Name, s.URI, s.SourceResolution))
		}
		if old := names[s.Name]; old != "" && old != s.Subject {
			return fail("split subject")
		}
		names[s.Name] = s.Subject
		a, ok := attempts[s.Locator.ID]
		if !ok || !a.Attempted || s.Locator.Method != a.Method || s.Locator.Attempt < 0 || s.Locator.Attempt >= len(evidence.State.Attempts) || evidence.State.Attempts[s.Locator.Attempt].ID != a.ID || len(s.Locator.ResultPath) == 0 {
			return fail("occurrence original attempt")
		}
		originalID := originalKey(s.Locator.Attempt, s.Locator.ResultPath)
		original, exists := originals[originalID]
		if !exists || seenOriginals[originalID] || original.Name != s.Name || original.URI != s.URI || original.Range != *s.Range || original.SelectionRange != *s.SelectionRange || s.Locator.Path != a.Path || s.Locator.Query != a.Query || s.Locator.Preparation != a.Preparation || s.Locator.Component != a.Component || s.Locator.Item != a.Item {
			return fail("original observation correspondence")
		}
		seenOriginals[originalID] = true
		occurrences[s.Occurrence] = o
		if observed[s.Subject] == nil {
			observed[s.Subject] = map[sourceposition.Range][]string{}
		}
		observed[s.Subject][*s.Range] = append(observed[s.Subject][*s.Range], s.Occurrence)
		allTokens[s.Subject] = append(allTokens[s.Subject], s.Occurrence)
	}
	if len(seenOriginals) != len(originals) {
		return fail("missing original observation")
	}
	if len(names) != 2 || names["Caller"] == names["Callee"] {
		return fail("missing function")
	}
	for _, s := range d.Subjects {
		seen := map[string]bool{}
		for _, token := range s.Occurrences {
			if seen[token] || occurrences[token].Symbol.Subject != s.ID {
				return fail("subject occurrence join")
			}
			seen[token] = true
		}
		if key(s.Occurrences) != key(allTokens[s.ID]) {
			return fail("complete subject occurrences")
		}
		buckets := observed[s.ID]
		if len(buckets) != 2 || len(s.Extents) != len(buckets) {
			return fail("complete observed extent buckets")
		}
		seenRanges := map[sourceposition.Range]bool{}
		for _, extent := range s.Extents {
			want, exists := buckets[extent.Range]
			if !exists || seenRanges[extent.Range] || key(extent.Occurrences) != key(want) {
				return fail("exact observed extent bucket membership")
			}
			seenRanges[extent.Range] = true
		}
		// Fixture declaration coordinates, not the product's nested-extent selector.
		line := uint32(1)
		if s.ID == names["Callee"] {
			line = 2
		}
		declaration := sourceposition.Range{Start: sourceposition.Position{Line: line}, End: sourceposition.Position{Line: line, Character: uint32(len(lines[line]))}}
		originalDeclarations := append([]string(nil), buckets[declaration]...)
		sort.Strings(originalDeclarations)
		if len(originalDeclarations) == 0 || s.DefaultOccurrence != originalDeclarations[0] || occurrences[s.DefaultOccurrence].Symbol.Locator.Method != "textDocument/documentSymbol" {
			return fail("default must be lexical-first original declaration occurrence")
		}
	}
	for i, r := range d.Roots {
		q := d.Plan.Queries[i]
		name := "Caller"
		if i == 1 {
			name = "Callee"
		}
		if q.Path != "tiny.go" || q.Digest != hash || q.ByteLength != uint64(len(source)) || q.Encoding != "utf-16" || q.Position.Line != uint32(i+1) || q.Position.Character != 5 || !q.Prepare || !q.Outgoing || q.Incoming || q.Definition || q.References || r.Seed != i || !reflect.DeepEqual(r.Query, q) || r.Disposition != "ELIGIBLE" || r.Subject != names[name] || len(r.Subjects) != 1 || r.Subjects[0] != r.Subject || r.ExtentOccurrence != subjects[r.Subject].DefaultOccurrence || len(r.Candidates) == 0 || len(r.Operations) == 0 || len(r.Traversals) == 0 {
			return fail("eligible seed binding")
		}
		prepared := false
		for _, token := range r.Candidates {
			o, ok := occurrences[token]
			if !ok || o.Symbol.Subject != r.Subject {
				return fail("seed occurrence join")
			}
			if o.Symbol.Locator.Method == "textDocument/prepareCallHierarchy" {
				prepared = true
			}
		}
		if !prepared {
			return fail("seed preparation provenance")
		}
		traversalOperations := map[string]bool{}
		for _, index := range r.Traversals {
			if index < 0 || index >= len(d.Traversals) {
				return fail("seed traversal index")
			}
			traversal := d.Traversals[index]
			if traversal.Seed != i || traversal.Depth != 0 || traversal.URI != uri || traversal.Position != q.Position {
				return fail("seed traversal binding")
			}
			for _, id := range traversal.Operations {
				traversalOperations[id] = true
			}
		}
		for _, id := range r.Operations {
			if attempts[id].ID == "" || !traversalOperations[id] {
				return fail("seed operation join")
			}
		}
		if len(subjects[r.Subject].Seeds) != 1 || subjects[r.Subject].Seeds[0] != i {
			return fail("subject seed join")
		}
	}
	members := map[string]bool{}
	for _, m := range refs.Members {
		if members[m.ID] {
			return fail("duplicate member")
		}
		members[m.ID] = true
		s, ok := subjects[m.ID]
		o := occurrences[s.DefaultOccurrence].Symbol
		if !ok || m.NodeID != s.ID || m.Occurrence != s.DefaultOccurrence || m.Provenance == nil || !reflect.DeepEqual(*m.Provenance, o) || m.URI != uri || m.PositionEncoding != "utf-16" || m.Source == nil || m.Source.Digest != hash || m.Source.ByteLength != uint64(len(source)) || m.Status != "CONTENT_DEFERRED" || m.Gap != "" || m.Support || m.RangeSource != "CAPTURE_EXACT_OCCURRENCE" || m.Range != (graph.Range{Start: graph.Position(o.Range.Start), End: graph.Position(o.Range.End)}) || m.SelectionRange != (graph.Range{Start: graph.Position(o.SelectionRange.Start), End: graph.Position(o.SelectionRange.End)}) {
			return fail("member source/provenance")
		}
		matches := 0
		for _, src := range refs.Sources {
			if src.URI == m.URI && src.Object == *m.Source {
				matches++
			}
		}
		if matches != 1 {
			return fail("source object join")
		}
	}
	if len(d.Relationships) != 1 || len(d.Units) != 2 {
		return fail("one original call with site")
	}
	relation := d.Relationships[0]
	if relation.Locator.Method != "callHierarchy/outgoingCalls" || attempts[relation.Locator.ID].Method != relation.Locator.Method {
		return fail("relationship provenance")
	}
	sites := 0
	for _, u := range d.Units {
		if u.From != names["Caller"] || u.To != names["Callee"] || u.Relationship != relation.Occurrence || !reflect.DeepEqual(u.Locator, relation.Locator) || u.Reason != "" {
			return fail("unit endpoint/provenance")
		}
		if u.Kind == "call-site" {
			sites++
			if u.Mass != 1 || u.Disposition != "INCLUDED" || u.Ordinal != 0 {
				return fail("call-site unit mass")
			}
			matched := 0
			for _, c := range relation.Components {
				if c.Token == u.Component && c.Role == "call-site" && c.Ordinal == u.Ordinal && c.URI == uri && c.Readable && c.Source != nil && c.Source.Digest == hash && c.Source.ByteLength == uint64(len(source)) && c.Range != nil && *c.Range == (sourceposition.Range{Start: sourceposition.Position{Line: 1, Character: 27}, End: sourceposition.Position{Line: 1, Character: 33}}) {
					matched++
				}
			}
			if matched != 1 {
				return fail("call-site original range")
			}
		} else if u.Kind != "call-entry" || u.Mass != 0 || u.Disposition != "CALL_ENTRY_ZERO" {
			return fail("entry zero mass")
		}
	}
	if sites != 1 || len(d.Numerical.Graph) != 1 || d.Numerical.Graph[0].From != names["Caller"] || d.Numerical.Graph[0].To != names["Callee"] || d.Numerical.Graph[0].Weight != 1 {
		return fail("observed directed numerical edge")
	}
	mathGroups := map[string]bool{}
	seenMembers := map[string]bool{}
	for _, c := range d.Numerical.Partition.Communities {
		if len(c.Members) == 0 || mathGroups[key(c.Members)] {
			return fail("empty/duplicate math group")
		}
		mathGroups[key(c.Members)] = true
		for _, id := range c.Members {
			if subjects[id].ID == "" || seenMembers[id] {
				return fail("math member")
			}
			seenMembers[id] = true
		}
	}
	if len(seenMembers) != 2 || len(d.Communities) != len(mathGroups) || len(v.Structure.Communities) != len(mathGroups) {
		return fail("complete actual partition")
	}
	tasks := map[inv.EvidenceRef]inv.ReferenceTask{}
	for _, task := range refs.Tasks {
		if task.Ref == "" || tasks[task.Ref].Ref != "" {
			return fail("duplicate task")
		}
		tasks[task.Ref] = task
	}
	used := map[inv.EvidenceRef]bool{}
	groups := map[string]bool{}
	for _, c := range d.Communities {
		if !mathGroups[key(c.Members)] || groups[key(c.Members)] || !c.DescriptionEligible {
			return fail("community numerical membership")
		}
		groups[key(c.Members)] = true
		roots, targets := []string{}, []string{}
		seeds := []int{}
		for _, r := range d.Roots {
			for _, member := range c.Members {
				if r.Subject == member {
					roots = append(roots, r.Subject)
					targets = append(targets, fmt.Sprintf("seed:%d", r.Seed))
					seeds = append(seeds, r.Seed)
				}
			}
		}
		if !reflect.DeepEqual(c.Seeds, seeds) {
			return fail("community seed membership")
		}
		matched := 0
		for _, projected := range v.Structure.Communities {
			if projected.ID != c.ID {
				continue
			}
			matched++
			task, ok := tasks[projected.Evidence]
			if !ok || used[task.Ref] || projected.Disposition != "DESCRIBE_TASK" || key(projected.Members) != key(c.Members) || key(projected.Targets) != key(targets) || task.SelectorKind != "community" || task.Community != c.ID || key(task.Members) != key(c.Members) || key(task.Roots) != key(roots) || key(task.Targets) != key(targets) {
				return fail("task/community/seed join")
			}
			used[task.Ref] = true
		}
		if matched != 1 {
			return fail("projected community identity")
		}
	}
	if len(tasks) == 0 || len(used) != len(tasks) || len(rows) != len(tasks) {
		return fail("task/index coverage")
	}
	indexed := map[inv.EvidenceRef]bool{}
	taskIDs := map[inv.TaskID]bool{}
	for _, row := range rows {
		if !used[row.Evidence] || indexed[row.Evidence] || taskIDs[row.Task.ID] || row.Task.Evidence != row.Evidence || row.Task.Kind != "describe" || row.Task.ID == "" || row.Task.Revision == 0 {
			return fail("index task join")
		}
		indexed[row.Evidence] = true
		taskIDs[row.Task.ID] = true
	}
	c := v.Coverage
	if c.EvidenceRecords != len(tasks) || c.Pending != len(tasks) || c.Reviewed != 0 || c.Source.EligibleSources != len(tasks) || c.Source.PlanMembers != 2 {
		return fail("coverage counts")
	}
	return nil
}

func checkCaptureNativeOracleMutations(t *testing.T, view inv.View, refs *inv.ReferenceExport, rows []inv.IndexEntry, uri string, source []byte) {
	t.Helper()
	for _, name := range []string{"unit-mass", "numerical-member", "root-seed", "source-length", "task-member", "qualification", "dropped-nested-observation", "rewritten-identifier", "smaller-default"} {
		t.Run("oracle-"+name, func(t *testing.T) {
			raw, _ := json.Marshal(view)
			var v inv.View
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Fatal(err)
			}
			raw, _ = json.Marshal(refs)
			var r inv.ReferenceExport
			if err := json.Unmarshal(raw, &r); err != nil {
				t.Fatal(err)
			}
			var d st.CaptureResult
			if err := json.Unmarshal(v.Structure.Proposal, &d); err != nil {
				t.Fatal(err)
			}
			expected := ""
			switch name {
			case "dropped-nested-observation":
				// Remove a whole nested bucket and its observations coherently.
				s := &d.Subjects[0]
				removed := map[string]bool{}
				for i, extent := range s.Extents {
					if extent.Range.Start.Character == 5 {
						for _, token := range extent.Occurrences {
							removed[token] = true
						}
						s.Extents = append(s.Extents[:i], s.Extents[i+1:]...)
						break
					}
				}
				if len(removed) == 0 {
					t.Fatal("no nested bucket to drop")
				}
				kept := s.Occurrences[:0]
				for _, token := range s.Occurrences {
					if !removed[token] {
						kept = append(kept, token)
					}
				}
				s.Occurrences = kept
				observations := d.Occurrences[:0]
				for _, o := range d.Occurrences {
					if !removed[o.Symbol.Occurrence] {
						observations = append(observations, o)
					}
				}
				d.Occurrences = observations
				expected = "subject identity/extent"
			case "rewritten-identifier":
				// Keep bucket membership coherent but invent an unobserved extent.
				s := &d.Subjects[0]
				changed := false
				for i := range s.Extents {
					if s.Extents[i].Range.Start.Character != 5 {
						continue
					}
					s.Extents[i].Range.End.Character--
					for j := range d.Occurrences {
						o := &d.Occurrences[j].Symbol
						if o.Subject == s.ID && o.Locator.Method != "textDocument/documentSymbol" {
							rangeCopy := s.Extents[i].Range
							o.Range = &rangeCopy
							changed = true
						}
					}
				}
				if !changed {
					t.Fatal("no identifier observation to rewrite")
				}
				expected = "occurrence source/range"
			case "smaller-default":
				s := &d.Subjects[0]
				var smaller census.CaptureSymbol
				for _, o := range d.Occurrences {
					if o.Symbol.Subject == s.ID && o.Symbol.Locator.Method == "textDocument/prepareCallHierarchy" {
						smaller = o.Symbol
						break
					}
				}
				if smaller.Range == nil {
					t.Fatal("no smaller original occurrence")
				}
				s.DefaultOccurrence = smaller.Occurrence
				for i := range d.Roots {
					if d.Roots[i].Subject == s.ID {
						d.Roots[i].ExtentOccurrence = smaller.Occurrence
					}
				}
				v.Structure.CaptureRoots = d.Roots
				for i := range r.Members {
					m := &r.Members[i]
					if m.ID != s.ID {
						continue
					}
					m.Occurrence, m.Provenance = smaller.Occurrence, &smaller
					m.Range = graph.Range{Start: graph.Position(smaller.Range.Start), End: graph.Position(smaller.Range.End)}
					m.SelectionRange = graph.Range{Start: graph.Position(smaller.SelectionRange.Start), End: graph.Position(smaller.SelectionRange.End)}
				}
				expected = "default must be lexical-first original declaration occurrence"
			case "unit-mass":
				for i := range d.Units {
					if d.Units[i].Kind == "call-site" {
						d.Units[i].Mass++
					}
				}
			case "numerical-member":
				d.Numerical.Partition.Communities[0].Members[0] = "foreign"
			case "root-seed":
				d.Roots[0].Seed = 1
				v.Structure.CaptureRoots = d.Roots
			case "source-length":
				r.Members[0].Source.ByteLength++
			case "task-member":
				r.Tasks[0].Members[0] = "foreign"
			case "qualification":
				d.Accepted = true
			}
			v.Structure.Proposal, _ = json.Marshal(d)
			if err := checkCaptureNativePartition(v, &r, rows, uri, source); err == nil {
				t.Fatal("corrupt native fixture admitted")
			} else {
				if expected != "" && !strings.Contains(err.Error(), expected) {
					t.Fatalf("mutation rejected by wrong guard: want %q, got %v", expected, err)
				}
				t.Log(err)
			}
		})
	}
}

func nativeWorkflowGitOnly(t *testing.T, git string) string {
	t.Helper()
	if !filepath.IsAbs(git) {
		t.Fatal("absolute installed Git required")
	}
	// Build before the caller replaces PATH with ONLY this directory.
	dir := testgit.Build(t, testgit.Config{Git: git})
	assertNativeWorkflowNonRaceChild(t, filepath.Join(dir, "git"))
	assertNativeWorkflowNonRaceChild(t, filepath.Join(dir, "git.exe"))
	return dir
}

func nativeWorkflowOfflineControls(t *testing.T, read func(string) (inv.View, int, string), fixture, gitOnly string, refs *inv.ReferenceExport) {
	t.Helper()
	rejected := func(t *testing.T, name string) {
		t.Helper()
		if _, code, diag := read(`{"Export":{}}`); code == 0 {
			t.Fatalf("%s accepted", name)
		} else {
			t.Logf("%s rejected: %s", name, diag)
		}
	}
	restored := func() {
		t.Helper()
		v, code, diag := read(`{"Export":{}}`)
		if code != 0 || !strings.Contains(v.ReferenceValidation, "EXACT_CAPTURE_REPLAY_VALIDATED") {
			t.Fatalf("restored replay: %d %s", code, diag)
		}
	}
	t.Run("missingGitExecutable", func(t *testing.T) { t.Setenv("PATH", t.TempDir()); rejected(t, "missing Git executable") })
	if os.Getenv("PATH") != gitOnly {
		t.Fatal("PATH not restored")
	}
	restored()
	gitDir := filepath.Join(fixture, ".git")
	t.Run("missingRepo", func(t *testing.T) {
		parked := filepath.Join(t.TempDir(), "repository")
		if err := os.Rename(gitDir, parked); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.Rename(parked, gitDir); err != nil {
				t.Fatal(err)
			}
		}()
		rejected(t, "missing pinned repository")
	})
	restored()
	// Map source-object corruption to the current committed-source authority:
	// remove/corrupt the selected tiny.go loose Git blob, never an obsolete store body.
	blob := ""
	for _, m := range refs.Members {
		if m.Provenance != nil && m.Provenance.Source != nil {
			blob = m.Provenance.Source.Blob
			break
		}
	}
	if len(blob) < 3 {
		t.Fatal("missing selected Git blob")
	}
	object := filepath.Join(gitDir, "objects", blob[:2], blob[2:])
	original, err := os.ReadFile(object)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missingSelectedBlob", "corruptSelectedBlob"} {
		t.Run(name, func(t *testing.T) {
			if err := os.Remove(object); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.WriteFile(object, original, 0444); err != nil {
					t.Fatal(err)
				}
			}()
			if name == "corruptSelectedBlob" {
				if err := os.WriteFile(object, bytes.Repeat([]byte("x"), len(original)), 0600); err != nil {
					t.Fatal(err)
				}
			}
			rejected(t, name)
		})
		restored()
	}
}
