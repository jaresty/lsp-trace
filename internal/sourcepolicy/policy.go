// Package sourcepolicy describes a read boundary, never source or query authority.
package sourcepolicy

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"lsp-trace/internal/fileuri"
)

type Disposition string

const (
	Permitted      Disposition = "PERMITTED"
	OutsideScope   Disposition = "OUTSIDE_SCOPE"
	PolicyWithheld Disposition = "POLICY_WITHHELD"
)

type Policy struct {
	Workspace string   `json:"workspace"`
	Mode      string   `json:"mode"` // WORKSPACE | RETAINED_MEMBERS
	Allowed   []string `json:"allowed"`
}

func LocalPath(raw string) (string, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "file" || u.Host != "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || !filepath.IsAbs(u.Path) || strings.ContainsRune(u.Path, 0) {
		return "", errors.New("invalid local source URI")
	}
	p := filepath.Clean(filepath.FromSlash(u.Path))
	if raw != (&url.URL{Scheme: "file", Path: filepath.ToSlash(p)}).String() {
		return "", errors.New("noncanonical source URI")
	}
	return p, nil
}
func within(root, p string) bool {
	rel, e := filepath.Rel(root, p)
	return e == nil && rel != ".." && !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func (p Policy) Validate() error {
	if !filepath.IsAbs(p.Workspace) || filepath.Clean(p.Workspace) != p.Workspace || strings.ContainsRune(p.Workspace, 0) {
		return errors.New("invalid workspace policy root")
	}
	return p.validate(p.Workspace, LocalPath, within)
}

// ValidateRetained validates the recorded read boundary lexically. It grants no
// local source authority and does not change the original policy or its digest.
func (p Policy) ValidateRetained() error {
	root, err := fileuri.RetainedRoot(p.Workspace)
	if err != nil {
		return err
	}
	return p.validate(root, fileuri.RetainedURIPath, fileuri.RetainedWithin)
}

func (p Policy) validate(root string, parse func(string) (string, error), contains func(string, string) bool) error {
	if p.Mode != "WORKSPACE" && p.Mode != "RETAINED_MEMBERS" {
		return errors.New("unknown source policy")
	}
	if p.Mode == "WORKSPACE" && len(p.Allowed) != 0 {
		return errors.New("workspace policy has unexpected members")
	}
	for i, u := range p.Allowed {
		path, e := parse(u)
		if e != nil || !contains(root, path) || i > 0 && p.Allowed[i-1] >= u {
			return errors.New("invalid policy member")
		}
	}
	return nil
}
func (p Policy) Classify(uri string) (Disposition, error) {
	if e := p.Validate(); e != nil {
		return "", e
	}
	return p.classify(uri, p.Workspace, LocalPath, within)
}

// ClassifyRetained reproduces a retained boundary, not a present-day read permit.
func (p Policy) ClassifyRetained(uri string) (Disposition, error) {
	if err := p.ValidateRetained(); err != nil {
		return "", err
	}
	root, _ := fileuri.RetainedRoot(p.Workspace)
	return p.classify(uri, root, fileuri.RetainedURIPath, fileuri.RetainedWithin)
}

func (p Policy) classify(uri, root string, parse func(string) (string, error), contains func(string, string) bool) (Disposition, error) {
	path, e := parse(uri)
	if e != nil {
		return "", e
	}
	if !contains(root, path) {
		return OutsideScope, nil
	}
	if p.Mode == "RETAINED_MEMBERS" && !slices.Contains(p.Allowed, uri) {
		return PolicyWithheld, nil
	}
	return Permitted, nil
}
func (p Policy) Digest() string {
	b, _ := json.Marshal(p)
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}
func (p Policy) Clone() Policy { p.Allowed = slices.Clone(p.Allowed); return p }
