package fileuri

import (
	errors "errors"
	url "net/url"
	path "path"
	strings "strings"
	utf8 "unicode/utf8"
)

func retainedText(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func drive(s string) bool {
	return len(s) >= 2 && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) && s[1] == ':'
}

func canonicalSlash(s string) bool {
	return retainedText(s) && !strings.Contains(s, `\`) && path.IsAbs(s) && !strings.HasPrefix(s, "//") && path.Clean(s) == s
}

// RetainedRoot validates a recorded root, independent of the host. The returned
// URI-path spelling is only a comparison key, never a local path or replacement
// identity. Only canonical POSIX roots and native backslash local-drive roots
// are admitted. It performs no filesystem observation or normalization.
func RetainedRoot(root string) (string, error) {
	if !retainedText(root) {
		return "", errors.New("canonical retained root required")
	}
	if drive(root) {
		if len(root) < 3 || root[2] != '\\' || strings.Contains(root, "/") {
			return "", errors.New("native canonical drive root required")
		}
		s := "/" + strings.ReplaceAll(root, `\`, "/")
		if len(root) == 3 {
			return s, nil
		}
		if !canonicalSlash(s) {
			return "", errors.New("noncanonical retained drive root")
		}
		return s, nil
	}
	if !canonicalSlash(root) {
		return "", errors.New("canonical retained POSIX root required")
	}
	return root, nil
}

// RetainedURIPath admits exact local file URI syntax without asserting that the
// address exists or is local to this machine. Authorities and UNC are rejected.
func RetainedURIPath(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.Opaque != "" || u.User != nil || u.Host != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || raw != (&url.URL{Scheme: "file", Path: u.Path}).String() {
		return "", errors.New("strict canonical retained file URI required")
	}
	p := u.Path
	driveRoot := len(p) == 4 && p[0] == '/' && drive(p[1:]) && p[3] == '/'
	if !canonicalSlash(p) && !driveRoot {
		return "", errors.New("canonical retained URI path required")
	}
	if len(p) >= 3 && p[0] == '/' && drive(p[1:]) && (len(p) < 4 || p[3] != '/') {
		return "", errors.New("drive-relative URI rejected")
	}
	return p, nil
}

// RetainedWithin compares validated root and URI-path keys, including the root
// itself. It does not fold case or infer filesystem aliases.
func RetainedWithin(root, target string) bool {
	return target == root || strings.HasPrefix(target, strings.TrimSuffix(root, "/")+"/")
}

// RetainedRelative derives an exact, nonempty slash-relative file identity.
func RetainedRelative(workspace, rawURI string) (string, error) {
	root, err := RetainedRoot(workspace)
	if err != nil {
		return "", err
	}
	target, err := RetainedURIPath(rawURI)
	if err != nil {
		return "", err
	}
	prefix := strings.TrimSuffix(root, "/") + "/"
	if !strings.HasPrefix(target, prefix) {
		return "", errors.New("target outside retained workspace")
	}
	rel := strings.TrimPrefix(target, prefix)
	if !RetainedRelativePath(rel) {
		return "", errors.New("canonical retained relative path required")
	}
	return rel, nil
}

// RetainedRelativePath validates the portable seed/source slash format.
func RetainedRelativePath(s string) bool {
	if !retainedText(s) || strings.Contains(s, `\`) || path.IsAbs(s) || path.Clean(s) != s {
		return false
	}
	for i, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." || i == 0 && strings.Contains(part, ":") {
			return false
		}
	}
	return true
}

// RetainedSeedPath validates relative slash seeds and canonical absolute POSIX
// seeds. Native Windows absolute seeds cannot satisfy the existing seed format's
// simultaneous forward-slash and native Clean requirements, so are not added.
// The returned value is a lexical comparison key only, not translation authority.
func RetainedSeedPath(workspace, name string) (string, error) {
	root, err := RetainedRoot(workspace)
	if err != nil {
		return "", err
	}
	if RetainedRelativePath(name) {
		return strings.TrimSuffix(root, "/") + "/" + name, nil
	}
	if !drive(workspace) && canonicalSlash(name) && RetainedWithin(root, name) {
		return name, nil
	}
	return "", errors.New("seed path must be canonical and within retained workspace")
}
