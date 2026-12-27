package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/internal/inventoryconsumer"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	sg "lsp-trace/internal/structuralgrouping"
	inv "lsp-trace/inventory"
)

// Current consumers collect explicitly; historical fixture assertions below keep
// their original recorded shape. Neither route restores implicit product output.
func collectLiveStructure(read func(inv.Selection) (inv.View, error)) (inv.View, error) {
	var collected inv.View
	raw, err := inventoryconsumer.CollectStructure(context.Background(), func(selection []byte) ([]byte, error) {
		var q inv.Selection
		if err := json.Unmarshal(selection, &q); err != nil {
			return nil, err
		}
		v, err := read(q)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	})
	if err != nil {
		return collected, err
	}
	err = json.Unmarshal(raw, &collected)
	return collected, err
}

// Fixture expectations only: the product owns numerical-result admission.
// Connectivity is not an expectation about how many communities Leiden returns.
func checkLivePartition(structure inv.View, refs *inv.ReferenceExport, rows []inv.IndexEntry, uri string, source []byte) error {
	fail := func(s string) error { return fmt.Errorf("tiny fixture correspondence: %s", s) }
	if structure.Structure == nil || refs == nil {
		return fail("missing structure/export")
	}
	var d sg.Document
	if err := json.Unmarshal(structure.Structure.Proposal, &d); err != nil {
		return err
	}
	if d.Accepted || d.Authority != 0 || d.Status != "PROVISIONAL" || d.Completeness != "UNKNOWN" || d.Absence != "PROHIBITED" || d.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" {
		return fail("qualification")
	}
	if refs.RevisionKind != "CONTENT_SHA256" || refs.DocumentVersion != "NOT_REPORTED" {
		return fail("source qualification")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(source))
	nodes := map[string]sg.MixedGroupingNode{}
	names := map[string]string{}
	for _, n := range d.Input.Nodes {
		if n.ID == "" || n.Node.ID == "" || nodes[n.ID].ID != "" || names[n.Node.Name] != "" || (n.Node.Name != "Caller" && n.Node.Name != "Callee") {
			return fail("missing/duplicate/foreign endpoint")
		}
		if n.Node.URI != uri || n.Source.URI != uri || n.Source.LanguageID != "go" || strings.TrimPrefix(n.Source.ContentSHA256, "sha256:") != hash {
			return fail("endpoint source identity")
		}
		nodes[n.ID] = n
		names[n.Node.Name] = n.ID
	}
	if len(nodes) != 2 || len(refs.Members) != 2 {
		return fail("expected two distinct fixture functions")
	}
	members := map[string]inv.ReferenceMember{}
	for _, m := range refs.Members {
		n, ok := nodes[m.ID]
		if !ok || members[m.ID].ID != "" || m.NodeID != n.Node.ID || m.URI != uri || m.LanguageID != "go" || m.PositionEncoding != refs.Context.PositionEncoding || m.PositionEncoding == "" || m.Source == nil || strings.TrimPrefix(m.Source.Digest, "sha256:") != hash || m.Source.ByteLength != uint64(len(source)) || m.Status != "CONTENT_DEFERRED" || m.Gap != "" || m.Range.Start == m.Range.End {
			return fail("qualified member/source binding")
		}
		matched := 0
		for _, s := range refs.Sources {
			if s.URI == m.URI && reflect.DeepEqual(s.Object, *m.Source) {
				matched++
			}
		}
		if matched != 1 {
			return fail("source object join")
		}
		members[m.ID] = m
	}
	if len(d.Math.Graph) != 1 || d.Math.Graph[0].From != names["Caller"] || d.Math.Graph[0].To != names["Callee"] || d.Math.Graph[0].Weight != 1 {
		return fail("expected observed Caller -> Callee unit edge")
	}
	units := 0
	for _, v := range d.Input.Dispositions {
		if v.Disposition == "INCLUDED_UNIT" {
			if v.From != names["Caller"] || v.To != names["Callee"] || v.Kind != "CALLS" || v.Key.Method != "callHierarchy/outgoingCalls" || v.Key.SiteOrdinal < 0 || v.WeightNumerator != 1 || v.WeightDenominator != 1 {
				return fail("unexpected weighted occurrence")
			}
			units++
		} else if v.Disposition != "ENTRY_EVIDENCE_NOT_WEIGHT" && v.Disposition != sg.MixedIdentityOnlyDisposition {
			return fail("excluded/unresolved fixture occurrence")
		}
	}
	if units != 1 || len(d.Input.SourceExclusions) != 0 {
		return fail("missing site or excluded source")
	}
	roots := map[string]string{}
	rootNodes := map[string]bool{}
	for _, r := range structure.Structure.Roots {
		n, ok := nodes[r.Endpoint]
		if !ok || r.Disposition != "BOUND" || r.Root != n.Node.ID || r.Target == "" || roots[r.Target] != "" || rootNodes[r.Endpoint] {
			return fail("root disposition/join")
		}
		roots[r.Target] = r.Endpoint
		rootNodes[r.Endpoint] = true
	}
	if len(roots) != 2 {
		return fail("expected both selected roots")
	}
	// The provider grouping projection has no occurrence-root ledger. The
	// authoritative join is retained discovery -> requested/resolved execution
	// target -> RETURNED endpoint witness -> prepared root, as in prepareRoots.
	if structure.ReferenceEvidence == nil {
		return fail("missing retained discovery")
	}
	var execution ac.MixedExecutionResult
	if err := json.Unmarshal(structure.ReferenceEvidence.Execution, &execution); err != nil {
		return err
	}
	requested := map[string]ac.Target{}
	for _, r := range append([]ac.Target{execution.Request.Root}, execution.Request.RequiredTargets...) {
		if r.ID == "" || requested[r.ID].ID != "" {
			return fail("duplicate requested target")
		}
		requested[r.ID] = r
	}
	observedRoots := map[string]bool{}
	discovered := map[int]bool{}
	for _, r := range execution.Targets {
		id := r.Requested.ID
		n, ok := nodes[roots[id]]
		loc := r.Requested.Locator
		if !ok || observedRoots[id] || !reflect.DeepEqual(requested[id], r.Requested) || r.Resolution.Status != ac.Resolved || r.Resolution.Identity == nil || !graph.SameNodeIdentity(*r.Resolution.Identity, n.Node) || loc.Line == nil || loc.Character == nil || loc.URI != n.Node.URI || loc.LanguageID != n.Source.LanguageID {
			return fail("execution/root correspondence")
		}
		witnessed := false
		for _, w := range n.Witnesses {
			for _, request := range r.Resolution.RequestIDs {
				if w.Role == "RETURNED" && w.ExecutionID == request {
					witnessed = true
				}
			}
		}
		if !witnessed {
			return fail("root lacks returned endpoint witness")
		}
		matches := 0
		for i, target := range structure.ReferenceEvidence.Discovery.Targets {
			if target.URI == loc.URI && target.LanguageID == loc.LanguageID && target.Name == n.Node.Name && target.SelectionRange.Start.Line == *loc.Line && target.SelectionRange.Start.Character == *loc.Character {
				if discovered[i] {
					return fail("duplicate discovery binding")
				}
				discovered[i] = true
				matches++
				m := members[n.ID]
				if m.Range != (graph.Range{Start: graph.Position(target.Range.Start), End: graph.Position(target.Range.End)}) {
					return fail("discovery/source range binding")
				}
			}
		}
		if matches != 1 {
			return fail("missing/ambiguous discovery target")
		}
		observedRoots[id] = true
	}
	if len(observedRoots) != len(roots) || len(requested) != len(roots) || len(discovered) != len(roots) || len(discovered) != len(structure.ReferenceEvidence.Discovery.Targets) {
		return fail("missing retained root")
	}

	// Match sets without deriving community IDs or task hashes in the test.
	key := func(ids []string) string {
		x := append([]string(nil), ids...)
		sort.Strings(x)
		return strings.Join(x, "\x00")
	}
	mathGroups := map[string]bool{}
	seen := map[string]bool{}
	for _, c := range d.Math.Partition.Communities {
		if len(c.Members) == 0 || mathGroups[key(c.Members)] {
			return fail("duplicate/empty partition")
		}
		for _, id := range c.Members {
			if nodes[id].ID == "" || seen[id] {
				return fail("foreign/duplicate partition member")
			}
			seen[id] = true
		}
		mathGroups[key(c.Members)] = true
	}
	if len(seen) != len(nodes) || len(structure.Structure.Communities) != len(mathGroups) {
		return fail("missing partition member/community")
	}
	tasks := map[inv.EvidenceRef]inv.ReferenceTask{}
	for _, task := range refs.Tasks {
		if task.Ref == "" || tasks[task.Ref].Ref != "" {
			return fail("duplicate task")
		}
		tasks[task.Ref] = task
	}
	used := map[inv.EvidenceRef]bool{}
	seenGroups := map[string]bool{}
	for _, c := range structure.Structure.Communities {
		if !mathGroups[key(c.Members)] || seenGroups[key(c.Members)] {
			return fail("community/math mismatch")
		}
		seenGroups[key(c.Members)] = true
		targetIDs, rootIDs := []string{}, []string{}
		for target, node := range roots {
			for _, id := range c.Members {
				if node == id {
					targetIDs = append(targetIDs, target)
					rootIDs = append(rootIDs, node)
				}
			}
		}
		task, ok := tasks[c.Evidence]
		if !ok || c.Disposition != "DESCRIBE_TASK" || used[c.Evidence] || c.ID != task.Community || key(task.Members) != key(c.Members) || len(task.Members) != len(c.Members) || key(task.Roots) != key(rootIDs) || key(task.Targets) != key(targetIDs) || key(c.Targets) != key(targetIDs) {
			return fail("task/community/root membership")
		}
		used[c.Evidence] = true
	}
	if len(tasks) == 0 || len(used) != len(tasks) || len(rows) != len(tasks) {
		return fail("task/index coverage")
	}
	indexed := map[inv.EvidenceRef]bool{}
	taskIDs := map[inv.TaskID]bool{}
	for _, row := range rows {
		if !used[row.Evidence] || taskIDs[row.Task.ID] || indexed[row.Evidence] || row.Task.Evidence != row.Evidence || row.Task.Kind != "describe" || row.Task.ID == "" || row.Task.Revision == 0 {
			return fail("wrong/duplicate index task")
		}
		indexed[row.Evidence] = true
		taskIDs[row.Task.ID] = true
	}
	c := structure.Coverage
	if c.EvidenceRecords != len(tasks) || c.Pending != len(tasks) || c.Reviewed != 0 || c.Source.EligibleSources != len(tasks) || c.Source.PlanMembers != 2 {
		return fail("coverage does not count actual tasks")
	}
	return nil
}

// Same evidence-directory contract as the maintained runner and external actors.
func liveFixtureEvidence(t *testing.T) string {
	t.Helper()
	root := os.Getenv("MINIMAL_EVIDENCE_DIR")
	if root == "" {
		return t.TempDir()
	}
	if !filepath.IsAbs(root) {
		t.Fatal("MINIMAL_EVIDENCE_DIR must be absolute")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(root, "native-fixture-")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("fixture diagnostics: " + dir)
	return dir
}
func saveLiveEvidence(t *testing.T, dir, name string, raw []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

// Preserve the tiny inventory and metadata, not an unbounded object-store dump.
func saveLiveStore(t *testing.T, dir, state, store string) {
	t.Helper()
	if raw, err := os.ReadFile(state); err == nil {
		saveLiveEvidence(t, dir, "inventory.json", raw)
	}
	entries, err := os.ReadDir(store)
	if err != nil {
		t.Error(err)
		return
	}
	records := []map[string]any{}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		p := filepath.Join(store, e.Name())
		f, err := os.Open(p)
		if err != nil {
			t.Error(err)
			continue
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			t.Error(err)
			continue
		}
		records = append(records, map[string]any{"Name": e.Name(), "Bytes": n, "SHA256": fmt.Sprintf("sha256:%x", h.Sum(nil))})
	}
	raw, _ := json.Marshal(records)
	saveLiveEvidence(t, dir, "store-metadata.json", raw)
}
func collectLivePages(read func(inv.Selection) (inv.View, error), kind string) ([]inv.IndexEntry, error) {
	rows := []inv.IndexEntry{}
	after := ""
	seen := map[string]bool{}
	total := -1
	count := 0
	revision := ""
	for {
		q := inv.Selection{}
		page := &inv.PageRequest{Size: 1, After: after}
		if kind == "Index" {
			q.Index = page
		} else {
			q.Coverage = page
		}
		v, err := read(q)
		if err != nil {
			return nil, err
		}
		if v.Page == nil {
			return nil, fmt.Errorf("missing page")
		}
		if total < 0 {
			total = v.Page.Total
			revision = v.Page.Revision
		}
		if total != v.Page.Total || revision != v.Page.Revision {
			return nil, fmt.Errorf("changed page")
		}
		if kind == "Index" {
			rows = append(rows, v.Index...)
			count += len(v.Index)
		} else {
			count += len(v.CoverageDetails)
		}
		after = v.Page.Next
		if after == "" {
			break
		}
		if seen[after] {
			return nil, fmt.Errorf("repeated cursor")
		}
		seen[after] = true
	}
	if count != total {
		return nil, fmt.Errorf("incomplete %s pages: %d/%d", kind, count, total)
	}
	return rows, nil
}

// Exact serialized responses from the failed v2 acquisition, not a schema mock.
// The archived fixture URI is only an identity; no workspace or provider access.
func TestLiveFixturePartitionCorrespondence(t *testing.T) {
	dir := filepath.Join("testdata", "live-v2-root")
	load := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var provenance struct {
		Files []struct {
			File, SHA256 string
			Bytes        int
		}
	}
	if err := json.Unmarshal(load("provenance.json"), &provenance); err != nil {
		t.Fatal(err)
	}
	for _, f := range provenance.Files {
		raw := load(f.File)
		if len(raw) != f.Bytes || fmt.Sprintf("%x", sha256.Sum256(raw)) != f.SHA256 {
			t.Fatal("fixture custody", f.File)
		}
	}
	var structure, exported inv.View
	if err := json.Unmarshal(load("read-001.json"), &structure); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(load("read-002.json"), &exported); err != nil {
		t.Fatal(err)
	}
	rows, err := collectLivePages(func(q inv.Selection) (inv.View, error) {
		name := "read-003.json"
		if q.Index.After != "" {
			name = "read-004.json"
		}
		var v inv.View
		err := json.Unmarshal(load(name), &v)
		return v, err
	}, "Index")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = collectLivePages(func(inv.Selection) (inv.View, error) {
		var v inv.View
		err := json.Unmarshal(load("read-005.json"), &v)
		return v, err
	}, "Coverage"); err != nil {
		t.Fatal(err)
	}
	source := load("tiny.txt")
	uri := structure.ReferenceEvidence.Discovery.Targets[0].URI
	if err = checkLivePartition(structure, exported.References, rows, uri, source); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"missing-root", "wrong-root", "missing", "duplicate", "foreign", "task", "source", "edge", "coverage", "discovery", "witness"} {
		t.Run(mutation, func(t *testing.T) {
			raw, _ := json.Marshal(exported.References)
			var refs inv.ReferenceExport
			json.Unmarshal(raw, &refs)
			raw, _ = json.Marshal(structure)
			var s inv.View
			json.Unmarshal(raw, &s)
			x := append([]inv.IndexEntry(nil), rows...)
			switch mutation {
			case "missing-root":
				s.Structure.Roots = s.Structure.Roots[:1]
			case "wrong-root":
				s.Structure.Roots[0].Endpoint = s.Structure.Roots[1].Endpoint
			case "missing":
				refs.Tasks[0].Members = nil
			case "duplicate":
				refs.Tasks[0].Members = append(refs.Tasks[0].Members, refs.Tasks[0].Members[0])
			case "foreign":
				refs.Tasks[0].Members[0] = "foreign"
			case "task":
				x[0].Task.Evidence = "foreign"
			case "source":
				refs.Members[0].Source.Digest = "wrong"
			case "edge":
				s.Structure.Proposal = []byte(strings.Replace(string(s.Structure.Proposal), `"Weight":1`, `"Weight":2`, 1))
			case "coverage":
				s.Coverage.EvidenceRecords++
			case "discovery":
				s.ReferenceEvidence.Discovery.Targets = s.ReferenceEvidence.Discovery.Targets[:1]
			case "witness":
				var d sg.Document
				json.Unmarshal(s.Structure.Proposal, &d)
				d.Input.Nodes[0].Witnesses = nil
				s.Structure.Proposal, _ = json.Marshal(d)
			}
			if err := checkLivePartition(s, &refs, x, uri, source); err == nil {
				t.Fatal("bad fixture admitted")
			}
		})
	}
}

func TestLiveFixturePaginationAndEvidence(t *testing.T) {
	calls := 0
	rows, err := collectLivePages(func(s inv.Selection) (inv.View, error) {
		calls++
		if s.Index == nil || s.Index.Size != 1 {
			t.Fatal("not index")
		}
		next := "second"
		if calls == 2 {
			if s.Index.After != "second" {
				t.Fatal("cursor")
			}
			next = ""
		}
		return inv.View{Index: []inv.IndexEntry{{Evidence: inv.EvidenceRef(fmt.Sprint(calls))}}, Page: &inv.PageInfo{Total: 2, Revision: "r", Next: next}}, nil
	}, "Index")
	if err != nil || len(rows) != 2 || calls != 2 {
		t.Fatal(rows, err, calls)
	}
	_, err = collectLivePages(func(inv.Selection) (inv.View, error) { return inv.View{Page: &inv.PageInfo{Total: 2}}, nil }, "Index")
	if err == nil {
		t.Fatal("truncated index admitted")
	}
	root := t.TempDir()
	t.Setenv("MINIMAL_EVIDENCE_DIR", root)
	var dir, state string
	t.Run("diagnostics-before-fixture-cleanup", func(t *testing.T) {
		dir = liveFixtureEvidence(t)
		store := t.TempDir()
		state = filepath.Join(store, "snapshot")
		if err := os.WriteFile(state, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		saveLiveStore(t, dir, state, store)
	})
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("fixture not cleaned", err)
	}
	for _, name := range []string{"inventory.json", "store-metadata.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}
