package censusacquisition

import (
	"errors"
	"net/url"
	"path/filepath"
	"strings"
)

// Offline path checks do not read the original source. They retain the same
// canonical workspace-membership boundary; they do not authenticate a provider.
func validateReachedSource(s WorkspaceSourceObservation, c MixedCollection) error {
	if err := validateObservationSupply(s, c.Namespace); err != nil {
		return err
	}
	u, err := url.Parse(s.Supply.URI)
	if err != nil || u.Scheme != "file" || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || !filepath.IsAbs(u.Path) {
		return errors.New("reached source URI outside workspace")
	}
	path := filepath.Clean(u.Path)
	if (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String() != s.Supply.URI {
		return errors.New("noncanonical reached source URI")
	}
	rel, err := filepath.Rel(c.Discovery.Discovery.Workspace, path)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("reached source outside workspace")
	}
	return nil
}
