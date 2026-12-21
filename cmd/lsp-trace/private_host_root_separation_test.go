//go:build darwin || linux

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHostProductRootSeparation(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(base, "source"), filepath.Join(base, "publication")
	for _, p := range []string{a, b, filepath.Join(a, "nested")} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(a, alias); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, a, b string
		related    bool
	}{
		{"siblings", a, b, false}, {"same", a, a, true}, {"parent", a, filepath.Join(a, "nested"), true}, {"reverse", filepath.Join(a, "nested"), a, true}, {"symlink", alias, b, true}, {"missing", a, filepath.Join(base, "missing"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := hostProductRootsRelated(tc.a, tc.b); got != tc.related {
				t.Errorf("related=%v want %v", got, tc.related)
			}
		})
	}
}
