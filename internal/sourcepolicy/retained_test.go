package sourcepolicy

import (
	"path/filepath"
	"testing"
)

// Synthetic native-drive policy metadata, not Windows-produced evidence.
func TestRetainedPolicyPortability(t *testing.T) {
	for _, tc := range []struct{ root, prefix string }{{"/work", "file:///work"}, {`C:\work`, "file:///C:/work"}} {
		p := Policy{Workspace: tc.root, Mode: "RETAINED_MEMBERS", Allowed: []string{tc.prefix + "/a.go"}}
		before := p.Digest()
		if err := p.ValidateRetained(); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			uri  string
			want Disposition
		}{{tc.prefix + "/a.go", Permitted}, {tc.prefix + "/A.go", PolicyWithheld}, {tc.prefix + "/b.go", PolicyWithheld}, {tc.prefix + "2/a.go", OutsideScope}} {
			got, err := p.ClassifyRetained(c.uri)
			if err != nil || got != c.want {
				t.Fatalf("%s: %s %v", c.uri, got, err)
			}
		}
		if p.Digest() != before {
			t.Fatal("policy identity changed")
		}
		for _, uri := range []string{tc.prefix + "/../escape", tc.prefix + "/%61.go", tc.prefix + "/a.go?", "file://host/work/a"} {
			if _, err := p.ClassifyRetained(uri); err == nil {
				t.Fatalf("invalid URI admitted: %s", uri)
			}
		}
	}
	for _, tc := range []struct{ root, uri string }{{"/", "file:///a"}, {`C:\`, "file:///C:/a"}} {
		p := Policy{Workspace: tc.root, Mode: "WORKSPACE"}
		if got, err := p.ClassifyRetained(tc.uri); err != nil || got != Permitted {
			t.Fatalf("root policy: %s %v", got, err)
		}
	}
	exercised := 0
	for _, root := range []string{"/work", `C:\work`} {
		if !filepath.IsAbs(root) {
			exercised++
			p := Policy{Workspace: root, Mode: "WORKSPACE"}
			if p.Validate() == nil {
				t.Fatalf("live policy admitted nonnative root %q", root)
			}
			if _, err := p.Classify("file:///work/a"); err == nil {
				t.Fatalf("live classify admitted nonnative root %q", root)
			}
		}
	}
	if exercised == 0 {
		t.Fatal("no nonnative roots exercised")
	}
}
