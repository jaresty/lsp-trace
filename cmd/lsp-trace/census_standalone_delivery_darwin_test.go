//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"encoding/json"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graphkernel"
	"lsp-trace/internal/programc"
	rg "lsp-trace/internal/referencegrouping"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func checkStandaloneDelivery(t *testing.T, path, workspace, home string, traces map[string]json.RawMessage) (string, string, string) {
	t.Helper()
	st, e := os.Lstat(path)
	if e != nil || filepath.Base(path) != "inventory.json" || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
		t.Fatalf("unsafe file: %v %v", st, e)
	}
	copied := filepath.Join(t.TempDir(), "inventory.json")
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(copied, b, 0600); e != nil {
		t.Fatal(e)
	}
	b = nil
	for _, dir := range []string{workspace, home} {
		if e = os.RemoveAll(dir); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("original file still accessible", e)
	}
	b, e = os.ReadFile(copied)
	if e != nil {
		t.Fatal(e)
	}
	var d struct {
		Status, Completeness, ReviewMode, ReviewIdentity, ProposalRevision, ReviewedRevision string
		Authority                                                                            *int
		Accepted                                                                             *bool
		Groups                                                                               []struct {
			Name    string
			Members []struct{ Anchor, File, Evidence string }
		}
		MixedTraces   map[string]json.RawMessage
		EvidenceIDs   map[string]string
		Dispositions  []struct{ Status string }
		UntouchedGaps []string
		Explanation   struct {
			ProposedGroups []struct {
				Name    string
				Members []string
			}
			AffectedProposalGroups []string
			Items                  map[string]struct {
				File        string
				Observation struct{ PositionEncoding, Status, Excerpt string }
				Judgment    struct{ Role, ConsumerStatus string }
			}
		}
	}
	if e = json.Unmarshal(b, &d); e != nil {
		t.Fatal(e)
	}
	if len(d.MixedTraces) != 2 {
		t.Fatal("missing root traces")
	}
	for anchor, trace := range d.MixedTraces {
		if !bytes.Equal(trace, traces[d.Explanation.Items[anchor].File]) {
			t.Fatal("misattributed portable trace", anchor)
		}
	}
	type rootTrace struct {
		Node, Target        string
		Outgoing, Incoming  []acquisition.Expansion
		Contributions       []rg.PairContribution
		Predecessors        []programc.FolderOccurrencePredecessor
		SharedPartitionArcs []graphkernel.Arc
		ReferenceGaps       []struct {
			RequestID, Reason string
			Ordinal           int
		}
	}
	roots := map[string]rootTrace{}
	for anchor, raw := range d.MixedTraces {
		var v rootTrace
		if json.Unmarshal(raw, &v) != nil || len(v.Contributions) != 1 || len(v.Predecessors) != 1 || len(v.SharedPartitionArcs) != 1 || len(v.Incoming) != 2 {
			t.Fatal("invalid root trace", anchor, v)
		}
		roots[d.Explanation.Items[anchor].File] = v
	}
	a, broot := roots["checkout.go"], roots["price.go"]
	if a.Target == broot.Target || a.Node == broot.Node || len(a.Outgoing) != 2 || len(broot.Outgoing) != 1 {
		t.Fatal("wrong root memberships")
	}
	shared := broot.Outgoing[0]
	if shared.Status != acquisition.SuccessEmpty || shared.NodeID != broot.Node || shared.Depth != 0 || a.Outgoing[1].Depth != 1 || a.Outgoing[1].RequestID != shared.RequestID || !a.Outgoing[1].Cached || !slices.Equal(a.Outgoing[1].Methods, shared.Methods) {
		t.Fatal("lost shared empty expansion")
	}
	incoming := broot.Incoming[0].RequestID
	if incoming == "" || incoming != a.Incoming[0].RequestID || !slices.Equal(a.Predecessors[0].RequestIDs, []string{a.Outgoing[0].RequestID, incoming}) || !slices.Equal(broot.Predecessors[0].RequestIDs, []string{incoming}) {
		t.Fatal("wrong per-root predecessor attribution")
	}
	arc := graphkernel.Arc{From: a.Node, To: broot.Node, Weight: 1}
	if a.SharedPartitionArcs[0] != arc || broot.SharedPartitionArcs[0] != arc || a.Contributions[0].OccurrenceIdentity != broot.Contributions[0].OccurrenceIdentity || a.Predecessors[0].Range != broot.Predecessors[0].Range {
		t.Fatal("shared occurrence multiplied or lost")
	}
	if len(a.ReferenceGaps) == 0 || !slices.Equal(a.ReferenceGaps, broot.ReferenceGaps) || a.ReferenceGaps[0].Reason == "" {
		t.Fatal("missing shared reference gap")
	}
	if d.Status != "PROVISIONAL" || d.Completeness != "UNKNOWN" || d.Accepted == nil || *d.Accepted || d.Authority == nil || *d.Authority != 0 || d.ReviewMode != "SAME_THREAD" || d.ReviewIdentity != "NOT_AUTHENTICATED" || d.ProposalRevision == "" || d.ReviewedRevision == "" || d.ProposalRevision == d.ReviewedRevision || len(d.Groups) != 1 || d.Groups[0].Name != "reviewed label" || len(d.Explanation.ProposedGroups) != 1 || d.Explanation.ProposedGroups[0].Name != "proposal label" || len(d.UntouchedGaps) == 0 || len(d.Explanation.Items) != 2 || bytes.Contains(b, []byte(workspace)) || bytes.Contains(b, []byte("file://")) {
		t.Fatal("incomplete standalone review", string(b))
	}
	if len(d.Explanation.AffectedProposalGroups) != 1 || d.Explanation.AffectedProposalGroups[0] != "checkout" || len(d.Groups[0].Members) != 1 || len(d.Explanation.ProposedGroups[0].Members) != 1 {
		t.Fatal("missing reviewed membership")
	}
	m := d.Groups[0].Members[0]
	if m.Anchor != d.Explanation.ProposedGroups[0].Members[0] || m.Evidence == "" || d.EvidenceIDs[m.Anchor] != m.Evidence || d.Explanation.Items[m.Anchor].File != m.File {
		t.Fatal("unattributable member", m)
	}
	if len(d.Dispositions) != 2 || !(d.Dispositions[0].Status == "DESCRIBED_UNMATCHED" || d.Dispositions[1].Status == "DESCRIBED_UNMATCHED") {
		t.Fatal("lost unmatched disposition", d.Dispositions)
	}
	files := map[string]bool{}
	for _, x := range d.Explanation.Items {
		files[x.File] = true
		want := map[string]string{"checkout.go": "Checkout", "price.go": "price"}[x.File]
		if want == "" || x.Observation.Status != "OBSERVED_SELECTION_SPELLING" || x.Observation.Excerpt != want {
			t.Fatal("missing attributed source selection", x)
		}
		if x.Judgment.ConsumerStatus != "UNRESOLVED" || x.Judgment.Role == "" || x.Observation.PositionEncoding != "utf-16" {
			t.Fatal("missing attribution", x)
		}
	}
	if !files["checkout.go"] || !files["price.go"] {
		t.Fatal(files)
	}
	return d.ProposalRevision, d.ReviewedRevision, m.Evidence
}
