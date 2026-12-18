package sourcepolicy

import (
	"fmt"
	"testing"
)

func TestHistoricalBoundarySemanticPartition(t *testing.T) {
	p := Policy{Workspace: "/workspace", Mode: "RETAINED_MEMBERS"}
	for i := 0; i < 5; i++ {
		p.Allowed = append(p.Allowed, fmt.Sprintf("file:///workspace/%02d.go", i))
	}
	counts := map[Disposition]int{}
	for i := 0; i < 63; i++ {
		d, e := p.Classify(fmt.Sprintf("file:///workspace/%02d.go", i))
		if e != nil {
			t.Fatal(e)
		}
		counts[d]++
	}
	for i := 0; i < 7; i++ {
		d, e := p.Classify(fmt.Sprintf("file:///external/%02d.go", i))
		if e != nil {
			t.Fatal(e)
		}
		counts[d]++
	}
	if counts[Permitted] != 5 || counts[PolicyWithheld] != 58 || counts[OutsideScope] != 7 {
		t.Fatal(counts)
	}
	// Eligibility is not readability or a claim that any bytes were read.
	p = Policy{Workspace: "/workspace", Mode: "WORKSPACE"}
	if d, e := p.Classify("file:///workspace/unselected.go"); e != nil || d != Permitted {
		t.Fatal("unselected helper withheld", d, e)
	}
	for _, u := range []string{"", "file:///workspace/../external.go", "file:///workspace/%2e%2e/external.go", "file://remote/workspace/a", "file:///workspace/a?", "file:///workspace/a#", "https://example.invalid/a"} {
		if _, e := p.Classify(u); e == nil {
			t.Fatalf("malformed URI became scope disposition: %q", u)
		}
	}
	t.Log("ASSERT_BOUNDARY_PARTITION: PERMITTED=5 POLICY_WITHHELD=58 OUTSIDE_SCOPE=7; eligibility only")
}
