//go:build darwin || linux

package main

import (
	"os"
	"path/filepath"
)

// folder is canonical. Never search siblings or resolve a gitdir pointer:
// repository and project declarations identify context, not extra sources.
func censusFolderWorkspace(folder string) (string, string, error) {
	for dir := folder; ; dir = filepath.Dir(dir) {
		for _, name := range []string{".lsp-trace.toml", ".git"} {
			info, err := os.Lstat(filepath.Join(dir, name))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return "", "", err
			}
			if !(info.Mode().IsRegular() || name == ".git" && info.IsDir()) {
				return "", "", os.ErrInvalid
			}
			rel, err := filepath.Rel(dir, folder)
			return dir, filepath.ToSlash(rel), err
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return folder, ".", nil
}
