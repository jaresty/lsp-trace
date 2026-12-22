package seedformat_test

import (
	"bytes"
	. "lsp-trace/internal/seedformat"
	"runtime"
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
	foreign := `C:\work`
	if runtime.GOOS == "windows" {
		foreign = "/work"
	}
	if _, err := Decode(raw, foreign); err == nil {
		t.Fatal("local Decode admitted foreign root")
	}
	f, _ := DecodeRetained(raw, foreign)
	if Validate(f, foreign) == nil {
		t.Fatal("local Validate admitted foreign root")
	}
	if _, err := EncodeCanonical(f, foreign); err == nil {
		t.Fatal("local encoder admitted foreign root")
	}
}
