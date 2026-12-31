package sourceposition

// NestedExtent returns the index of the largest actually observed range when
// every pair is equal or nested. Equal maxima select the first input index.
// Empty input returns (-1, false); any incomparable pair returns (-1, true),
// even if a third range contains both. No range or endpoint is synthesized.
// Callers must independently establish a common subject, pinned source and
// encoding, and validate every range against that source before calling.
func NestedExtent(ranges []Range) (index int, conflicting bool) {
	index = -1
	for i, r := range ranges {
		for _, other := range ranges[:i] {
			if !containsExtent(r, other) && !containsExtent(other, r) {
				return -1, true
			}
		}
		if index < 0 || r != ranges[index] && containsExtent(r, ranges[index]) {
			index = i
		}
	}
	return index, false
}

func containsExtent(outer, inner Range) bool {
	lessEqual := func(a, b Position) bool {
		return a.Line < b.Line || a.Line == b.Line && a.Character <= b.Character
	}
	return lessEqual(outer.Start, inner.Start) && lessEqual(inner.End, outer.End)
}
