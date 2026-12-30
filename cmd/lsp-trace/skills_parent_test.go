package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const parentSkillTestName = "lsp-trace-retained-work"
const removedSkillTestName = "lsp-trace-feature-inventory"

func parentSkillSource(t *testing.T) []byte {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("embedded-skills", parentSkillTestName, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	return source
}

// This compact guard is also the baseline RED/candidate GREEN contract witness.
func TestParentSkillContract(t *testing.T) {
	t.Run("parent", func(t *testing.T) {
		source := parentSkillSource(t)
		var out, diagnostic bytes.Buffer
		code := run([]string{"skills", "show", parentSkillTestName}, &out, &diagnostic)
		if code != 0 || diagnostic.Len() != 0 || !bytes.Equal(out.Bytes(), source) {
			t.Fatalf("parent exact embedded bytes: code=%d diagnostic=%q equal=%v", code, &diagnostic, bytes.Equal(out.Bytes(), source))
		}
	})
	t.Run("unknown", func(t *testing.T) {
		for _, name := range []string{removedSkillTestName, "unknown"} {
			var out, diagnostic bytes.Buffer
			code := run([]string{"skills", "show", name}, &out, &diagnostic)
			want := fmt.Sprintf("skills: unknown skill %q; available: %s (parent guidance); workers use native help/handoffs\n", name, parentSkillTestName)
			if code != 2 || out.Len() != 0 || diagnostic.String() != want {
				t.Errorf("ordinary unknown-name rejection %q: code=%d output=%q diagnostic=%q; want %q", name, code, &out, &diagnostic, want)
			}
		}
		if _, err := os.Stat(filepath.Join("embedded-skills", removedSkillTestName, "SKILL.md")); !os.IsNotExist(err) {
			t.Fatalf("removed asset still present: %v", err)
		}
	})
	t.Run("discovery", func(t *testing.T) {
		for _, args := range [][]string{{"--help"}, {"skills", "--help"}, {"skills", "-h"}, {"inventory", "--help"}} {
			var out, diagnostic bytes.Buffer
			if code := run(args, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
				t.Fatalf("help %q: %d %s", args, code, &diagnostic)
			}
			for _, phrase := range []string{"skills show " + parentSkillTestName, "parent", "workers", "native help/handoffs"} {
				if !strings.Contains(out.String(), phrase) {
					t.Errorf("help %q missing %q", args, phrase)
				}
			}
			if strings.Contains(out.String(), "embedded-skills/"+removedSkillTestName) {
				t.Errorf("help %q recommends deleted asset", args)
			}
		}
	})
}

func TestParentSkillArgumentsAndOutput(t *testing.T) {
	for _, args := range [][]string{{"skills"}, {"skills", "show"}, {"skills", "show", "unknown"}, {"skills", "show", "../" + parentSkillTestName}, {"skills", "show", "/" + parentSkillTestName}, {"skills", "show", parentSkillTestName + "/SKILL.md"}, {"skills", "show", parentSkillTestName, "extra"}, {"skills", "show", removedSkillTestName, "extra"}, {"skills", "install", parentSkillTestName}, {"skills", "--help", "extra"}} {
		var out, diagnostic bytes.Buffer
		if code := run(args, &out, &diagnostic); code != 2 || out.Len() != 0 || diagnostic.Len() == 0 {
			t.Errorf("invalid arguments %q: %d %q %q", args, code, &out, &diagnostic)
		}
	}
	var out, diagnostic bytes.Buffer
	run([]string{"skills", "show", "unknown"}, &out, &diagnostic)
	if !strings.Contains(diagnostic.String(), "available: "+parentSkillTestName) {
		t.Fatal("available parent name missing", &diagnostic)
	}
	for _, args := range [][]string{{"skills", "show", parentSkillTestName}, {"skills", "--help"}, {"skills", "-h"}} {
		for _, writer := range []io.Writer{skillShortWriter{}, skillErrorWriter{}} {
			diagnostic.Reset()
			if code := run(args, writer, &diagnostic); code != 1 || !strings.Contains(diagnostic.String(), "skills: output failed:") {
				t.Errorf("output failure hidden: %q %d %s", args, code, &diagnostic)
			}
		}
	}
}

func TestParentSkillProcessIsolation(t *testing.T) {
	source := parentSkillSource(t)
	config := fixtureConfig(t, "not valid TOML = [")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	decoys := map[string]string{
		filepath.Join("embedded-skills", parentSkillTestName, "SKILL.md"):  "MUTABLE PARENT DECOY",
		filepath.Join("embedded-skills", removedSkillTestName, "SKILL.md"): "MUTABLE REMOVED DECOY",
		filepath.Join(".pi", "skills", parentSkillTestName, "SKILL.md"):    "WORKSPACE DECOY",
		".lsp-trace.toml": "invalid workspace TOML = [",
	}
	for path, content := range decoys {
		target := filepath.Join(cwd, path)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{parentSkillTestName, removedSkillTestName, "unknown", "../" + parentSkillTestName} {
		args, _ := json.Marshal([]string{"skills", "show", name})
		cmd := exec.Command(exe, "-test.run=^TestEmbeddedSkillProcessHelper$")
		cmd.Dir = cwd
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if !strings.EqualFold(key, "PATH") && !strings.EqualFold(key, "CONTROLLED_SKILL_ARGS") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "PATH=", "CONTROLLED_SKILL_ARGS="+string(args))
		var out, diagnostic bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diagnostic
		err := cmd.Run()
		if name == parentSkillTestName {
			if err != nil || diagnostic.Len() != 0 || !bytes.Equal(out.Bytes(), source) {
				t.Fatalf("isolated parent: %v %s", err, &diagnostic)
			}
		} else {
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 2 || out.Len() != 0 {
				t.Fatalf("isolated rejection %q: %v %s", name, err, &diagnostic)
			}
			if !strings.Contains(diagnostic.String(), "unknown skill") {
				t.Fatal("no unknown-skill diagnostic", &diagnostic)
			}
		}
	}
	files := 0
	err = filepath.WalkDir(cwd, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		files++
		rel, err := filepath.Rel(cwd, path)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if want, ok := decoys[rel]; !ok || string(raw) != want {
			t.Errorf("unexpected filesystem change: %s", rel)
		}
		return nil
	})
	if err != nil || files != len(decoys) {
		t.Fatal("filesystem effects", files, err)
	}
	raw, err := os.ReadFile(config)
	if err != nil || string(raw) != "not valid TOML = [" {
		t.Fatal("configuration altered", err)
	}
}
