package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, root, name, src string) string {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}
func check(t *testing.T, name, src string) (int, string, string) {
	t.Helper()
	root := t.TempDir()
	put(t, root, name, src)
	var out, errs bytes.Buffer
	code := run([]string{root, name}, &out, &errs)
	return code, out.String(), errs.String()
}
func TestMechanisms(t *testing.T) {
	cases := []struct{ name, file, src, want string }{
		{"os", "x_linux.go", "package p\n", ":1:1 filename-goos production linux"},
		{"first-dot", "x_linux.extra.go", "package p\n", "filename-goos production linux"},
		{"cgo-only", "x.go", "//go:build !cgo\n\npackage p\n", "build-constraint production go:build: cgo"},
		{"alias-shadow-rhs", "x.go", "package p\nimport r \"runtime\"\nfunc f(){ r := r.GOOS; _ = r }\n", "runtime-goos production runtime.GOOS"},
		{"arch", "x_arm64.go", "package p\n", "filename-goarch production arm64"},
		{"both-test", "x_windows_amd64_test.go", "package p\n", "filename-goos test-review windows"},
		{"arch-test", "x_windows_amd64_test.go", "package p\n", "filename-goarch test-review amd64"},
		{"modern", "x.go", "//go:build linux && (amd64 || !cgo)\n\npackage p\n", ":1:1 build-constraint production go:build: amd64,cgo,linux"},
		{"legacy", "x.go", "// +build linux darwin\n// +build amd64,!cgo\n\npackage p\n", ":2:1 build-constraint production +build: amd64,cgo"},
		{"unix", "x.go", "//go:build unix\n\npackage p\n", "build-constraint production go:build: unix"},
		{"alias", "x.go", "package p\nimport r \"runtime\"\nvar x = r.GOARCH\n", ":3:9 runtime-goarch production runtime.GOARCH"},
		{"dot", "x.go", "package p\nimport . \"runtime\"\nvar x = GOOS\n", ":3:9 runtime-goos production runtime.GOOS"},
		{"dot-map-key", "x.go", "package p\nimport . \"runtime\"\nvar x = map[string]int{GOOS: 1}\n", "runtime-goos production runtime.GOOS"},
		{"ordinary", "x_test.go", "package p\nimport \"runtime\"\nvar x = runtime.GOOS\n", ":3:9 runtime-goos test-review runtime.GOOS"},
		{"unix-import", "x.go", "package p\nimport _ \"golang.org/x/sys/unix\"\n", ":2:10 import-xsys-unix production"},
		{"windows-import", "x.go", "package p\nimport w \"golang.org/x/sys/windows/registry\"\n", "import-xsys-windows production"},
		{"js-import", "x.go", "package p\nimport \"syscall/js\"\n", "import-syscall-js production"},
		{"cgo-import", "x.go", "package p\nimport \"C\"\n", "import-cgo production C"},
		{"runtime-cgo-import", "x.go", "package p\nimport \"runtime/cgo\"\n", "import-cgo production runtime/cgo"},
		{"plan9-import", "x.go", "package p\nimport \"golang.org/x/sys/plan9\"\n", "import-xsys-plan9 production"},
		{"line-directive", "x.go", "package p\nimport \"runtime\"\n//line invented.go:900\nvar x = runtime.GOOS\n", "x.go:4:9 runtime-goos"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, errs := check(t, c.file, c.src)
			if code != 1 || errs != "" || !strings.Contains(out, c.want) {
				t.Fatalf("code=%d out=%q errors=%q; want %q", code, out, errs, c.want)
			}
		})
	}
}
func TestPortable(t *testing.T) {
	cases := []struct{ name, src string }{
		{"linux.go", "package p\n"}, {"x_unix.go", "package p\n"}, {"x_linux_extra.go", "package p\n"},
		{"x.go", "// runtime.GOOS linux windows\npackage p\nvar x = `runtime.GOARCH C:\\tmp /usr/bin linux`\n"},
		{"x.go", "//go:builder linux\n// +builder windows\npackage p\n"},
		{"x.go", "// +build portable_é\n\npackage p\n"},
		{"fixtures_test.go", "package p\nvar paths = []string{`C:\\foo`, `/tmp/foo`, `windows`, `linux`, `GOOS=darwin`}\n"},
		{"x.go", "//go:build integration && !race\n\npackage p\nimport \"syscall\"\n"},
		{"x.go", "package p\nimport \"runtime\"\nfunc f(){ runtime := struct{GOOS string}{}; _ = runtime.GOOS }\n"},
		{"x.go", "package p\nimport r \"runtime\"\nfunc f(r struct{GOARCH string}){ _ = r.GOARCH }\n"},
		{"x.go", "package p\nimport . \"runtime\"\nfunc f(){ GOOS := \"portable\"; _ = GOOS }\n"},
		{"x.go", "package p\nimport . \"runtime\"\nfunc f(x struct{GOOS string}){ _ = x.GOOS }\n"},
		{"x.go", "package p\nimport . \"runtime\"\nvar x = struct{GOOS string}{GOOS: \"portable\"}\n"},
		{"x.go", "package p\nimport r \"not/runtime\"\nvar x = r.GOOS\n"},
		{"x.go", "package p\nvar runtime = struct{GOOS string}{}\nvar x = runtime.GOOS\n"},
		{"x.go", "package p\nvar x = `\n//go:build linux\n`\n"},
	}
	for i, c := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			code, out, errs := check(t, c.name, c.src)
			if code != 0 || out != "" || errs != "" {
				t.Fatalf("code=%d out=%q errors=%q", code, out, errs)
			}
		})
	}
}
func TestFailures(t *testing.T) {
	for _, src := range []string{"package p\nfunc {", "//go:build linux &&\n\npackage p\n", "//go:build linux\n//go:build darwin\n\npackage p\n", "// +build linux,!!!darwin\n\npackage p\n", "//go:build (linux ||\n// darwin)\n\npackage p\n"} {
		code, _, errs := check(t, "x.go", src)
		if code != 2 || errs == "" {
			t.Fatalf("not closed: code=%d errors=%q source=%q", code, errs, src)
		}
	}
	root := t.TempDir()
	var out, errs bytes.Buffer
	if err := os.Mkdir(filepath.Join(root, "directory.go"), 0755); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{root, "directory.go"}, &out, &errs); code != 2 {
		t.Fatalf("directory input: %d", code)
	}
	out.Reset()
	errs.Reset()
	if code := run([]string{root, "../escape.go"}, &out, &errs); code != 2 {
		t.Fatalf("escaped input: %d", code)
	}
	out.Reset()
	errs.Reset()
	if code := run([]string{root, "missing.go"}, &out, &errs); code != 2 || errs.Len() == 0 {
		t.Fatalf("IO: code=%d errors=%q", code, errs.String())
	}
	out.Reset()
	errs.Reset()
	if code := run([]string{root}, &out, &errs); code != 2 {
		t.Fatalf("not a git repository: %d", code)
	}
	out.Reset()
	errs.Reset()
	if code := run(nil, &out, &errs); code != 2 {
		t.Fatalf("usage: %d", code)
	}
}
func git(t *testing.T, root string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = root
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s %v", args, out, err)
	}
}
func TestTrackedAndStable(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q")
	put(t, root, "z_linux_test.go", "package p\nimport \"runtime\"\nvar x = runtime.GOOS\n")
	put(t, root, "a space_arm64.go", "package p\n")
	put(t, root, "deep/x.go", "package p\nimport _ \"syscall/js\"\n")
	put(t, root, "ignored.go", "package p\nimport \"runtime\"\nvar x = runtime.GOARCH\n")
	put(t, root, "not-go.txt", "runtime.GOOS")
	git(t, root, "add", "z_linux_test.go", "a space_arm64.go", "deep/x.go", "not-go.txt")
	var out, errs bytes.Buffer
	code := run([]string{root}, &out, &errs)
	want := "a space_arm64.go:1:1 filename-goarch production arm64\ndeep/x.go:2:10 import-syscall-js production syscall/js\nz_linux_test.go:1:1 filename-goos test-review linux\nz_linux_test.go:3:9 runtime-goos test-review runtime.GOOS\n"
	if code != 1 || out.String() != want || errs.Len() != 0 {
		t.Fatalf("code=%d output=%q errors=%q", code, out.String(), errs.String())
	}
	out.Reset()
	errs.Reset()
	code = run([]string{root, "z_linux_test.go", "deep/x.go", "a space_arm64.go", "z_linux_test.go"}, &out, &errs)
	if code != 1 || out.String() != want {
		t.Fatalf("unstable explicit: code=%d output=%q", code, out.String())
	}
	// Operational failure must not suppress findings from other inputs.
	out.Reset()
	errs.Reset()
	code = run([]string{root, "missing.go", "z_linux_test.go"}, &out, &errs)
	if code != 2 || !strings.Contains(out.String(), "runtime-goos") || errs.Len() == 0 {
		t.Fatalf("not exhaustive: %d %q %q", code, out.String(), errs.String())
	}
}
func TestCLIProcess(t *testing.T) {
	if os.Getenv("PLATFORMGUARD_HELPER") == "1" {
		main()
		return
	}
	for _, tc := range []struct {
		source string
		code   int
	}{{"package p\n", 0}, {"package p\nimport \"runtime\"\nvar x=runtime.GOOS\n", 1}, {"package", 2}} {
		root := t.TempDir()
		p := put(t, root, "x.go", tc.source)
		cmd := exec.Command(os.Args[0], "-test.run=TestCLIProcess", "--", root, p)
		cmd.Env = append(os.Environ(), "PLATFORMGUARD_HELPER=1")
		// Helper strips testing arguments so main sees exactly the CLI arguments.
		output, err := cmd.CombinedOutput()
		got := 0
		if err != nil {
			if e, ok := err.(*exec.ExitError); ok {
				got = e.ExitCode()
			} else {
				t.Fatal(err)
			}
		}
		if got != tc.code {
			t.Fatalf("exit=%d want=%d output=%s", got, tc.code, output)
		}
	}
}
func TestMain(m *testing.M) {
	if os.Getenv("PLATFORMGUARD_HELPER") == "1" {
		for i, a := range os.Args {
			if a == "--" {
				os.Args = append([]string{os.Args[0]}, os.Args[i+1:]...)
				main()
				return
			}
		}
	}
	os.Exit(m.Run())
}
