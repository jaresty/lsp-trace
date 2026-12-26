package seedformat_test

import (
	"bytes"
	. "lsp-trace/internal/seedformat"
	"path/filepath"
	"strings"
	"testing"
)

// Synthetic metadata, not qualification of a Windows-produced carrier.
func TestRetainedSeedPortability(t *testing.T) {
	raw := validJSON()
	for _, root := range []string{"/work", "/", `C:\work`, `C:\`} {
		f, err := DecodeRetained(raw, root)
		if err != nil {
			t.Fatalf("%q: %v", root, err)
		}
		encoded, err := EncodeCanonicalRetained(f, root)
		if err != nil || !bytes.Equal(raw, encoded) {
			t.Fatalf("seed bytes changed for %q: %s %v", root, encoded, err)
		}
		if err := ValidateRetained(f, root); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"../escape.go", "a/../b.go", "a//b.go", "a/", `a\b.go`, "C:relative.go", "C:/work/a.go", `C:\work\a.go`} {
			changed := bytes.ReplaceAll(raw, []byte("src/a.go"), []byte(strings.ReplaceAll(bad, `\`, `\\`)))
			if _, err := DecodeRetained(changed, root); err == nil {
				t.Fatalf("seed admitted: %q under %q", bad, root)
			}
		}
	}
	absolute := bytes.ReplaceAll(raw, []byte("src/a.go"), []byte("/work/a.go"))
	if _, err := DecodeRetained(absolute, "/work"); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeRetained(absolute, "/other"); err == nil {
		t.Fatal("absolute seed escaped")
	}
	exercised := 0
	for _, root := range []string{"/work", `C:\work`} {
		if !filepath.IsAbs(root) {
			exercised++
			if _, err := Decode(raw, root); err == nil {
				t.Fatalf("local Decode admitted nonnative root %q", root)
			}
			f, err := DecodeRetained(raw, root)
			if err != nil {
				t.Fatalf("retained Decode rejected %q: %v", root, err)
			}
			if Validate(f, root) == nil {
				t.Fatalf("local Validate admitted nonnative root %q", root)
			}
			if _, err := EncodeCanonical(f, root); err == nil {
				t.Fatalf("local encoder admitted nonnative root %q", root)
			}
		}
	}
	if exercised == 0 {
		t.Fatal("no nonnative roots exercised")
	}
}
