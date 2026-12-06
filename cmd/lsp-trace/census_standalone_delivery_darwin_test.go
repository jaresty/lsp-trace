//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func checkStandaloneDelivery(t *testing.T, path, workspace, home string) (string, string, string) {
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
