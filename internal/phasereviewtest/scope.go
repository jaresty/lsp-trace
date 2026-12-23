// Package phasereviewtest supports explicit historical test-scope review only.
// Production packages must not depend on it. A scope verdict is not behavioral
// qualification and never infers a baseline from the current worktree.
package phasereviewtest

import (
	"bytes"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"strings"
)

func CheckPaths(allowed map[string]bool, paths []string) error {
	for _, p := range paths {
		if p == "" || path.IsAbs(p) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") || strings.ContainsAny(p, "\\\x00") {
			return fmt.Errorf("malformed phase path: %q", p)
		}
		if !allowed[p] {
			return fmt.Errorf("outside historical phase write set: %q", p)
		}
	}
	return nil
}

func ParsePaths(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if raw[len(raw)-1] != 0 {
		return nil, fmt.Errorf("unterminated phase path list")
	}
	parts := bytes.Split(raw[:len(raw)-1], []byte{0})
	paths := make([]string, len(parts))
	for i, p := range parts {
		if len(p) == 0 {
			return nil, fmt.Errorf("empty phase path")
		}
		paths[i] = string(p)
	}
	return paths, nil
}

// ReviewWorktree includes tracked changes relative to an intentional immutable
// baseline plus nonignored untracked paths. --no-renames checks both endpoints.
// It does not open historical source artifacts or qualify any source bytes.
func ReviewWorktree(root, baseline string, allowed map[string]bool) error {
	run := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		return cmd.Output()
	}
	return reviewWithRunner(baseline, allowed, run)
}

func reviewWithRunner(baseline string, allowed map[string]bool, run func(...string) ([]byte, error)) error {
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(baseline) {
		return fmt.Errorf("explicit full 40-hex phase review baseline required")
	}
	revision, err := run("rev-parse", "--verify", baseline+"^{commit}")
	if err != nil {
		return fmt.Errorf("phase baseline: %w", err)
	}
	if strings.TrimSpace(string(revision)) != baseline {
		return fmt.Errorf("phase baseline is not the exact supplied commit")
	}
	for _, args := range [][]string{{"diff", "--name-only", "--no-renames", "-z", baseline, "--"}, {"ls-files", "--others", "--exclude-standard", "-z"}} {
		raw, err := run(args...)
		if err != nil {
			return err
		}
		paths, err := ParsePaths(raw)
		if err != nil {
			return err
		}
		if err = CheckPaths(allowed, paths); err != nil {
			return err
		}
	}
	return nil
}
