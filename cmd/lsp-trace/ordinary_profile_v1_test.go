//go:build darwin || linux

package main

import (
	"lsp-trace/internal/managedprocess"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestOrdinaryLinuxBoundedProfile(t *testing.T) {
	for _, mode := range []string{"valid", "environment-reference", "oversize-comments", "args", "env", "expanded-value", "unfunded"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			home := t.TempDir()
			body := "[profiles.gopls]\ncommand=\"/not-executed/gopls\"\nargs=[\"a\",\"b\"]\nenv=[\"Z=${TWO}\",\"ONE\"]\nlanguage_ids=[\"go\"]\n"
			if mode == "valid" {
				body = strings.Replace(body, `env=["Z=${TWO}","ONE"]`, `env=[]`, 1)
			}
			snapshot := []string{"HOME=" + home, "ONE=one", "TWO=two"}
			if mode == "oversize-comments" {
				body = strings.Repeat("# comment\n", 1<<17) + body
			}
			if mode == "args" {
				body = "[profiles.gopls]\nargs=[" + strings.Repeat("\"x\",", 129) + "]\n"
			}
			if mode == "env" {
				body = "[profiles.gopls]\nenv=[" + strings.Repeat("\"X\",", 257) + "]\n"
			}
			if mode == "expanded-value" {
				body = "[profiles.gopls]\nargs=[\"not-copied\"]\nenv=[\"LONG=${V}\"]\n"
				snapshot = append(snapshot, "V="+strings.Repeat("v", 8190))
			}
			trusted := filepath.Join(home, ".config", "lsp-trace")
			if e := os.MkdirAll(trusted, 0700); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(filepath.Join(trusted, "config.toml"), []byte(body), 0600); e != nil {
				t.Fatal(e)
			}
			ambient, parse, copies, joins := 0, 0, 0, 0
			fx := ordinaryProfileEffectsV1{parse: func(b []byte) (profileFile, error) { parse++; return parseOrdinaryProfileV1(b) }, clone: func(s []string) []string { copies++; return append([]string(nil), s...) }, join: func(k, v string) string { joins++; return k + "=" + v }}
			h := uint64(8 << 20)
			if mode == "unfunded" {
				h = 0
			}
			p, env, e := loadOrdinaryProfileEffectsV1(root, managedprocess.NewOrdinaryLinuxPreparationV1(h), func() []string { ambient++; return snapshot }, fx)
			if mode == "valid" {
				if e != nil || ambient != 1 || parse != 1 || copies != 2 || joins != 0 || len(env) != len(snapshot) || len(p.Environment) != 0 || strings.Join(p.Args, ",") != "a,b" {
					t.Fatal("valid ordered profile", e, ambient, parse, copies, joins, p)
				}
				return
			}
			if e == nil || copies != 0 || joins != 0 {
				t.Fatal("refusal after affected copy", mode, e, copies, joins)
			}
			if mode == "unfunded" {
				if ambient != 0 || parse != 0 {
					t.Fatal("unfunded effects")
				}
			} else if ambient != 1 {
				t.Fatal("snapshot count", ambient)
			}
			if mode == "oversize-comments" && parse != 0 {
				t.Fatal("oversize parsed", parse)
			}
			if (mode == "args" || mode == "env" || mode == "expanded-value") && parse != 1 {
				t.Fatal("bounded parse required before semantic refusal", parse)
			}
		})
	}
}
func TestOrdinaryLinuxSnapshotLookup(t *testing.T) {
	dir := t.TempDir()
	name := "ordinary-profile-nonexecuted-probe"
	file := filepath.Join(dir, name)
	if e := os.WriteFile(file, []byte("never executed"), 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", dir)
	if path, e := ordinaryLookPathV1(name, []string{"PATH=."}); e == nil {
		t.Fatal("ambient PATH replaced snapshot", path)
	}
	if path, e := ordinaryLookPathV1(name, []string{"PATH=" + dir}); e != nil || path != file {
		t.Fatal("frozen PATH", path, e)
	}
}

func TestOrdinaryLinuxRegularProfileRead(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "profile")
	if e := os.WriteFile(file, []byte("#safe\n"), 0600); e != nil {
		t.Fatal(e)
	}
	calls := 0
	parse := func(b []byte) (profileFile, error) { calls++; return parseOrdinaryProfileV1(b) }
	if _, _, e := readOrdinaryProfileV1(file, 6, parse); e != nil || calls != 1 {
		t.Fatal("exact cap", e, calls)
	}
	calls = 0
	if _, _, e := readOrdinaryProfileV1(file, 5, parse); e == nil || calls != 0 {
		t.Fatal("sentinel cap", e, calls)
	}
	fifo := filepath.Join(root, "fifo")
	if e := syscall.Mkfifo(fifo, 0600); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(root, "link")
	if e := os.Symlink(file, link); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{root, fifo, link} {
		if _, _, e := readOrdinaryProfileV1(p, 64, parse); e == nil || calls != 0 {
			t.Fatal("nonregular file admitted", p, e)
		}
	}
}
