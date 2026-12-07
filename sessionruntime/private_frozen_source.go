package sessionruntime

import (
	"context"
	"crypto/sha256"
	"net/url"
	"path/filepath"
)

// Verify the entire next range before constructing its starter. File contents
// are not returned or installed here. Actual document supply separately pays
// for its read and compares the digest of the exact bytes it will send.
func (w *privateDiscoveryWindow) verifyFrozenMembers(c PrivateDiscoveryConstruction) error {
	if c.FrozenDigests == ([16][32]byte{}) {
		return nil
	}
	workspace := c.Start.Profile.Workspace().String()
	if len(c.Members) == 0 || len(c.Members) > 16 {
		return ErrPrivateDiscovery
	}
	seen := make(map[string][32]byte, len(c.Members))
	for i, want := range c.FrozenDigests {
		if i >= len(c.Members) {
			if want != ([32]byte{}) {
				return ErrPrivateDiscovery
			}
			continue
		}
		f := c.Members[i]
		if want == ([32]byte{}) || !filepath.IsLocal(f.Path) || filepath.Clean(f.Path) != f.Path || c.FrozenReadCaps[i] == 0 {
			return ErrPrivateDiscovery
		}
		path := filepath.Join(workspace, f.Path)
		if f.URI != (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String() {
			return ErrPrivateDiscovery
		}
		if _, ok := seen[f.URI]; ok {
			return ErrPrivateDiscovery
		}
		bound := w.sourceLimitFor(f.URI)
		if bound != int(c.FrozenReadCaps[i]) {
			return ErrPrivateDiscovery
		}
		raw, e := readPreparedNoFollow(workspace, path, bound)
		if e != nil || sha256.Sum256(raw) != want || w.ctx.Err() != nil {
			return ErrPrivateDiscovery
		}
		seen[f.URI] = want
	}
	w.expectedDigests = seen
	return nil
}

// FrozenMemberDigest reads a single already-funded named member; it never walks a directory.
func FrozenMemberDigest(ctx context.Context, workspace, path, uri string, bound uint32) ([32]byte, error) {
	if ctx == nil || ctx.Err() != nil || !filepath.IsLocal(path) || filepath.Clean(path) != path || bound == 0 || bound > MaxDocumentSupplyBytes {
		return [32]byte{}, ErrPrivateDiscovery
	}
	abs := filepath.Join(workspace, path)
	if uri != (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String() {
		return [32]byte{}, ErrPrivateDiscovery
	}
	raw, e := readPreparedNoFollow(workspace, abs, int(bound))
	if e != nil || ctx.Err() != nil {
		return [32]byte{}, ErrPrivateDiscovery
	}
	return sha256.Sum256(raw), nil
}
