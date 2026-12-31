package sourceposition

import (
	"reflect"
	"testing"
)

func TestNestedExtent(t *testing.T) {
	r := func(start, end uint32) Range { return Range{Position{0, start}, Position{0, end}} }
	for _, tc := range []struct {
		name     string
		ranges   []Range
		want     Range
		conflict bool
	}{
		{"equal", []Range{r(2, 8), r(2, 8)}, r(2, 8), false},
		{"nested", []Range{r(5, 6), r(0, 11), r(4, 8)}, r(0, 11), false},
		{"disjoint", []Range{r(0, 2), r(3, 5)}, Range{}, true},
		{"crossing", []Range{r(0, 8), r(4, 11)}, Range{}, true},
		{"outer-crossing-inner", []Range{r(0, 20), r(2, 8), r(4, 11)}, Range{}, true},
		{"outer-disjoint-inner", []Range{r(0, 20), r(2, 4), r(6, 8)}, Range{}, true},
		{"duplicate-max", []Range{r(0, 11), r(5, 6), r(0, 11)}, r(0, 11), false},
		{"empty-range", []Range{r(5, 5), r(0, 11)}, r(0, 11), false},
		{"multiline", []Range{{Position{1, 100}, Position{3, 0}}, {Position{2, 0}, Position{2, 999}}}, Range{Position{1, 100}, Position{3, 0}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var permutations func(int)
			permutations = func(n int) {
				if n == len(tc.ranges) {
					before := append([]Range(nil), tc.ranges...)
					i, conflict := NestedExtent(tc.ranges)
					if conflict != tc.conflict || conflict && i != -1 || !conflict && (i < 0 || tc.ranges[i] != tc.want) {
						t.Fatalf("ranges=%v index=%d conflict=%v", tc.ranges, i, conflict)
					}
					if !reflect.DeepEqual(before, tc.ranges) {
						t.Fatal("mutated input")
					}
					if !conflict {
						for j := 0; j < i; j++ {
							if tc.ranges[j] == tc.want {
								t.Fatal("did not choose first equal maximum")
							}
						}
					}
					return
				}
				for i := n; i < len(tc.ranges); i++ {
					tc.ranges[n], tc.ranges[i] = tc.ranges[i], tc.ranges[n]
					permutations(n + 1)
					tc.ranges[n], tc.ranges[i] = tc.ranges[i], tc.ranges[n]
				}
			}
			permutations(0)
		})
	}
	if i, conflict := NestedExtent(nil); i != -1 || conflict {
		t.Fatal("empty input is unavailable, not conflicting")
	}
}
