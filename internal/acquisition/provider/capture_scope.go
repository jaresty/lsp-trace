package provider

import (
	"errors"
	"path"
	"strings"

	"lsp-trace/internal/fileuri"
)

// Capture roots are canonical selected relative paths (or dot), not execution
// envelopes. This is lexical and intentionally performs no workspace access.
func captureRoot(root string) bool {
	return root == "." || fileuri.RetainedRelativePath(root)
}
func capturePruned(prunes []string, rel string) bool {
	// Mirrors source.prunedDirectory's exact slash-delimited lexical predicate.
	for _, p := range prunes {
		if rel == p || strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	return false
}
func captureScope(inv CaptureInvocation) error {
	if len(inv.Scope.Roots) == 0 {
		return errors.New("capture: selected roots required")
	}
	for _, root := range inv.Scope.Roots {
		if !captureRoot(root) {
			return errors.New("capture: noncanonical selected root")
		}
	}
	for _, file := range inv.Files {
		// Validate before walking ancestors: an absolute path reaches a fixed
		// point at slash rather than the selected relative root.
		if !fileuri.RetainedRelativePath(file.Path) {
			return errors.New("capture: noncanonical enumerated path")
		}
		admitted := false
		for _, root := range inv.Scope.Roots {
			if capturePruned(inv.Scope.PrunedDirectories, root) {
				continue
			}
			if root != "." && file.Path != root && !strings.HasPrefix(file.Path, root+"/") {
				continue
			}
			// A directly selected input is pruned before stat. During a directory walk,
			// pruning applies to directories, not a regular file with the same name.
			blocked := false
			if file.Path != root {
				for ancestor := path.Dir(file.Path); ; ancestor = path.Dir(ancestor) {
					if capturePruned(inv.Scope.PrunedDirectories, ancestor) {
						blocked = true
						break
					}
					if ancestor == root || ancestor == "." {
						break
					}
				}
			}
			if !blocked {
				admitted = true
				break
			}
		}
		if !admitted {
			return errors.New("capture: enumeration outside selected roots or beneath pruned directory")
		}
	}
	return nil
}
func captureDigest(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	for _, c := range value[7:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
