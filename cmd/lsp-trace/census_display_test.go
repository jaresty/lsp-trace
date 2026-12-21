package main

import "testing"

func TestCensusDisplayEscapingPreserved(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"plain é\n\t", "plain é\n\t"},
		{"\x00\x1b\r\x7f", `\u0000\u001b\u000d\u007f`},
		{"\u202e\u2028\u2029\U000e0001", `\u202e\u2028\u2029\U000e0001`},
	} {
		if got := censusDisplaySafe(tc.in); got != tc.want {
			t.Errorf("display %q: got %q want %q", tc.in, got, tc.want)
		}
	}
}
