package graphprovenance

import "testing"

// These are persisted lexical identities, not paths on the executing host.
func TestReceiptRelativeURIPortable(t *testing.T) {
	for _, tc := range []struct{ name, root, uri, relative, status string }{
		{"posix", "file:///work", "file:///work/a.go", "a.go", ""},
		{"drive", "file:///C:/work", "file:///C:/work/a.go", "a.go", ""},
		{"drive-root", "file:///C:/", "file:///C:/a.go", "a.go", ""},
		{"escaped", "file:///C:/work", "file:///C:/work/a%20b.go", "a b.go", ""},
		{"other-drive", "file:///C:/work", "file:///D:/work/a.go", "", "OUTSIDE_SCOPE"},
		{"drive-case", "file:///C:/work", "file:///c:/work/a.go", "", "OUTSIDE_SCOPE"},
		{"prefix", "file:///work", "file:///work-other/a.go", "", "OUTSIDE_SCOPE"},
		{"root-itself", "file:///C:/work", "file:///C:/work", "", "OUTSIDE_SCOPE"},
		{"escape", "file:///C:/work", "file:///C:/work/../a.go", "", "INVALID_URI"},
		{"encoded-escape", "file:///work", "file:///work/%2e%2e/a.go", "", "INVALID_URI"},
		{"encoded-separator", "file:///work", "file:///work/a%2Fb.go", "", "INVALID_URI"},
		{"colon", "file:///work", "file:///work/a:b.go", "", "INVALID_URI"},
		{"stream", "file:///C:/work", "file:///C:/work/a.go:stream", "", "INVALID_URI"},
		{"relative-drive", "file:///C:/work", "file:///C:a.go", "", "INVALID_URI"},
		{"query", "file:///work", "file:///work/a.go?", "", "INVALID_URI"},
		{"fragment", "file:///work", "file:///work/a.go#x", "", "INVALID_URI"},
		{"backslash", "file:///work", "file:///work/a%5Cb.go", "", "INVALID_URI"},
		{"nul", "file:///work", "file:///work/a%00.go", "", "INVALID_URI"},
		{"unc-authority", "file://host/share", "file://host/share/a.go", "", "INVALID_URI"},
		{"unc-path", "file:////host/share", "file:////host/share/a.go", "", "INVALID_URI"},
		{"bad-root", "file:///work/..", "file:///work/a.go", "", "INVALID_URI"},
		{"virtual", "file:///work", "untitled:a.go", "", "VIRTUAL_URI"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel, status := RelativeURI(tc.root, tc.uri)
			if rel != tc.relative || status != tc.status {
				t.Fatalf("got (%q,%q), want (%q,%q)", rel, status, tc.relative, tc.status)
			}
			if tc.status == "" {
				r := receiptV2(tc.uri, tc.relative, PostTraversal, "READABLE", []byte("package p\n"), nil)
				if err := validateReceiptV2(tc.root, r); err != nil {
					t.Fatal(err)
				}
				r.Path = "wrong.go"
				if err := validateReceiptV2(tc.root, r); err == nil {
					t.Fatal("mismatched relative identity admitted")
				}
			}
		})
	}
}
