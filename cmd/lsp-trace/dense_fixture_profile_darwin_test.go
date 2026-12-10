//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import "testing"

// Definition only: no workspace, child, acquisition, or capture.
func TestDenseFixtureProfiles(t *testing.T) {
	for _, tc := range []struct {
		name          string
		members, refs int
		ranges        [4]int
	}{{"clustered", 49, 32, [4]int{8, 0, 0, 0}}, {"distributed", 50, 40, [4]int{2, 2, 2, 2}}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CENSUS_DENSE_REFERENCE_PEER", "1")
			t.Setenv(freshTerminalFixture, "1")
			t.Setenv("CENSUS_TEST_DENSE_LAYOUT", tc.name)
			p := denseProfile()
			n, _ := numberedFolder("process-sparse48")
			var counts [4]int
			for i := 0; i < n; i++ {
				if selectedNumberedSource("process-sparse48", i) {
					counts[(i+1)/16]++
				}
			}
			if n+1 != tc.members || 48-p.firstRef != tc.refs || counts != tc.ranges || p.ranges != counts {
				t.Fatalf("members=%d refs=%d root counts=%v", n+1, 48-p.firstRef, counts)
			}
		})
	}
}
