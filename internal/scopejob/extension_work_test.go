package scopejob

import (
	"path"
	"strings"
	"testing"
)

func TestExtensionSelectionParity(t *testing.T) {
	for _, extra := range []map[string]string{nil, {"*.go": "override", "*.GO": "upper"}, {"*.gen.go": "go", "api/*.go": "alternate", "file[0-9].ts": "typescript"}} {
		p, err := FreezeSelection([]string{"go"}, extra)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"x.go", "x.Go", "x.GO", "api/a.gen.go", "d/.go", "d/a.b.gen.go", "api/file3.ts", "dir.go/file", "无.go", "d/x.tsx", "a.go///", "file1.ts", "d/noext"} {
			var want string
			var conflict bool
			for _, a := range p.Associations {
				key := f
				if !strings.Contains(a.Pattern, "/") {
					key = path.Base(f)
				}
				if ok, _ := path.Match(a.Pattern, key); ok {
					if want != "" && want != a.Language {
						conflict = true
						want = ""
						break
					}
					want = a.Language
				}
			}
			got, e := p.Resolve(f)
			if got != want || (e == ErrAssociationConflict) != conflict || e != nil && !conflict {
				t.Fatalf("%s: %q,%v want %q conflict=%v", f, got, e, want, conflict)
			}
		}
		n := 4096
		if extra != nil && len(extra) == 3 {
			if p.extensionWork(n) != p.work(n) {
				t.Fatal("general glob repriced")
			}
		} else if p.extensionWork(n) >= p.work(n) {
			t.Fatal("no literal-only saving")
		}
	}
}

func BenchmarkExtensionSelection(b *testing.B) {
	p, _ := FreezeSelection([]string{"go"}, nil)
	f := strings.Repeat("d", 4090) + ".go"
	b.Run("literal", func(b *testing.B) {
		for b.Loop() {
			_, _ = p.Resolve(f)
		}
	})
	b.Run("glob-reference", func(b *testing.B) {
		for b.Loop() {
			for _, a := range p.Associations {
				_, _ = path.Match(a.Pattern, path.Base(f))
			}
		}
	})
	b.Logf("two classifications: literal quote %d vs legacy %d logical work", p.extensionWork(len(f)), p.work(len(f)))
}
