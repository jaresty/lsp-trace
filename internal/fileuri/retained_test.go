package fileuri

import "testing"

// Synthetic foreign metadata; these are not Windows-produced artifact qualifications.
func TestRetainedLexicalPaths(t *testing.T) {
	for _, tc := range []struct{ root, uri, rel string }{
		{"/", "file:///a.go", "a.go"}, {"/work", "file:///work/space%20%25%20%23%20caf%C3%A9.go", "space % # café.go"},
		{`C:\`, "file:///C:/a.go", "a.go"}, {`C:\work`, "file:///C:/work/sub/a.go", "sub/a.go"},
	} {
		got, err := RetainedRelative(tc.root, tc.uri)
		if err != nil || got != tc.rel {
			t.Fatalf("%q %q: %q %v", tc.root, tc.uri, got, err)
		}
	}
	for _, root := range []string{"", "/work/", "/work//a", "/work/../a", "//host/share", `C:/work`, `C:work`, `C:\work\`, `C:\work/a`, `\\host\share`, `\\?\C:\work`, `C:\work\\a`} {
		if _, err := RetainedRoot(root); err == nil {
			t.Errorf("root admitted: %q", root)
		}
	}
	for _, uri := range []string{"file:///work2/a", "file:///work", "file:///work/a/../b", "file:///work//a", "file:///work/a/", "file:///work/%61", "file:///work/a%2Fb", "file:///work/%zz", "file:///work/a?", "file:///work/a#", "file://host/work/a", "file:work/a", "file:///work/a%5Cb", "file:////host/share/a"} {
		if _, err := RetainedRelative("/work", uri); err == nil {
			t.Errorf("URI admitted: %q", uri)
		}
	}
	for _, uri := range []string{"file:///c:/work/a", "file:///C:/Work/a", "file:///D:/work/a", "file:///C:work/a", "file:///work/a"} {
		if _, err := RetainedRelative(`C:\work`, uri); err == nil {
			t.Errorf("drive URI admitted: %q", uri)
		}
	}
}
