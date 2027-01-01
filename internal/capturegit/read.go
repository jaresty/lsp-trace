package capturegit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func readRepository(ctx context.Context, r Repository, args ...string) ([]byte, error) {
	return run(ctx, r.GitDir, append([]string{"--git-dir=" + r.GitDir}, args...)...)
}
func verifyReadLocator(ctx context.Context, r Repository) error {
	gitdir, e := canonical(r.GitDir)
	if e != nil {
		return e
	}
	common, e := canonical(r.CommonDir)
	if e != nil {
		return e
	}
	if gitdir != r.GitDir || common != r.CommonDir {
		return errors.New("capturegit: changed local repository locator")
	}
	if gitdir == common {
		if filepath.Join(r.Root, ".git") != gitdir {
			return errors.New("capturegit: repository root binding")
		}
	} else {
		raw, e := os.ReadFile(filepath.Join(gitdir, "gitdir"))
		if e != nil {
			return e
		}
		if filepath.Clean(strings.TrimSpace(string(raw))) != filepath.Join(r.Root, ".git") {
			return errors.New("capturegit: linked worktree root binding")
		}
	}
	raw, e := readRepository(ctx, r, "rev-parse", "--show-object-format", "--path-format=absolute", "--git-common-dir")
	if e != nil {
		return e
	}
	// Only the first LF separates the two answers. Common-directory paths may
	// themselves contain newlines; retain the original TrimSpace/canonical rules.
	format, commonPath, ok := strings.Cut(string(raw), "\n")
	if !ok {
		return errors.New("capturegit: invalid repository locator response")
	}
	actual, e := canonical(strings.TrimSpace(commonPath))
	if e != nil || actual != common {
		return errors.New("capturegit: common directory binding")
	}
	if strings.TrimSpace(format) != r.ObjectFormat {
		return errors.New("capturegit: object format changed")
	}
	return safe(ctx, gitdir, common)
}

// SelectedPath checks only the capture-time path boundary. Readers never consult
// mutable workspace contents, and source bytes always come from Blob/Resolve.
func SelectedPath(r Repository, relative string) error {
	current := r.Root
	parts := strings.Split(relative, "/")
	for i, part := range parts {
		if strings.EqualFold(part, ".git") {
			return errors.New("capturegit: Git metadata is not selected source")
		}
		current = filepath.Join(current, part)
		info, e := os.Lstat(current)
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("capturegit: selected symlink traversal")
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return errors.New("capturegit: selected non-directory traversal")
			}
			if _, e = os.Lstat(filepath.Join(current, ".git")); e == nil {
				return errors.New("capturegit: selected cross-repository traversal")
			} else if !errors.Is(e, os.ErrNotExist) {
				return e
			}
		}
	}
	return nil
}
