package provider

import (
	"errors"
	"strings"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/fileuri"
)

// withinExploration compares canonical relative path components, not textual
// prefixes. It is portable and never consults the replay host's filesystem.
func withinExploration(root, name string) bool {
	if root == "." {
		return true
	}
	a, b := strings.Split(root, "/"), strings.Split(name, "/")
	if len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ValidateExplorationPolicy checks the explicit execution envelope before launch
// or enumeration. Absence preserves selected-only behavior. Selection roots are
// still discovery seeds; exploration roots never enumerate additional seeds.
func ValidateExplorationPolicy(s Scope) error {
	if len(s.ExplorationRoots) == 0 {
		return nil
	}
	invalid := errors.New("INVALID_EXPLORATION_POLICY")
	if _, err := fileuri.RetainedRoot(s.Workspace); err != nil {
		return invalid
	}
	seen := map[string]bool{}
	for _, root := range s.ExplorationRoots {
		if root != "." && !fileuri.RetainedRelativePath(root) || seen[root] {
			return invalid
		}
		seen[root] = true
	}
	if len(s.Roots) == 0 {
		return invalid
	}
	for _, seed := range s.Roots {
		if seed != "." && !fileuri.RetainedRelativePath(seed) {
			return invalid
		}
		inside := false
		for _, root := range s.ExplorationRoots {
			inside = inside || withinExploration(root, seed)
		}
		if !inside {
			return invalid
		}
	}
	return nil
}

// queryAdmission is the one deterministic policy shared by execution and retained
// semantic admission. Returned-source read permission is not query permission.
// Includes select discovery seeds; exclusions, pruning and language policy apply
// to reached execution context as well. Filesystem checks remain the live owner.
func queryAdmission(s Scope, selected map[string]censusacquisition.SourceFile, phase, uri string) (censusacquisition.SourceFile, error) {
	if err := ValidateExplorationPolicy(s); err != nil {
		return censusacquisition.SourceFile{}, err
	}
	if _, err := fileuri.RetainedURIPath(uri); err != nil {
		return censusacquisition.SourceFile{}, errors.New("NONLOCAL_OR_NONCANONICAL_URI")
	}
	if f, ok := selected[uri]; ok {
		return f, nil
	}
	denied := func(reason string) (censusacquisition.SourceFile, error) {
		return censusacquisition.SourceFile{}, errors.New(reason)
	}
	if phase != "execution" || len(s.ExplorationRoots) == 0 {
		return denied("OUTSIDE_SOURCE_SCOPE")
	}
	rel, err := fileuri.RetainedRelative(s.Workspace, uri)
	if err != nil {
		return denied("OUTSIDE_SOURCE_SCOPE")
	}
	inside := false
	for _, root := range s.ExplorationRoots {
		inside = inside || withinExploration(root, rel)
	}
	if !inside {
		return denied("OUTSIDE_SOURCE_SCOPE")
	}
	_, language, reason := returnedAdmission(s, ReturnedIdentity{URI: uri})
	if reason != "" {
		return denied(reason)
	}
	return censusacquisition.SourceFile{Path: rel, URI: uri, LanguageID: language}, nil
}
