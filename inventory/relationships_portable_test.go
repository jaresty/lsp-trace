package inventory

import "testing"

func TestRelationshipRetainedRelativeFile(t *testing.T) {
	for _, tc := range []struct{ root, uri string }{{"/portable-provider", "file:///portable-provider/sub/a%20b.go"}, {`C:\portable-provider`, "file:///C:/portable-provider/sub/a%20b.go"}} {
		for _, file := range []string{"sub/a b.go", tc.uri} {
			if !relationshipFileMatches(tc.uri, tc.root, file) {
				t.Fatalf("retained exact selector %q under %q", file, tc.root)
			}
		}
		for _, file := range []string{"sub/a%20b.go", "a b.go", "sub/../sub/a b.go", `sub\a b.go`, "../sub/a b.go"} {
			if relationshipFileMatches(tc.uri, tc.root, file) {
				t.Fatalf("nonmatching retained selector admitted: %q", file)
			}
		}
		if relationshipFileMatches("file:///outside/sub/a%20b.go", tc.root, "sub/a b.go") {
			t.Fatal("outside workspace selected")
		}
	}
}
