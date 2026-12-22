// Package fileuri encodes native paths for local file URI transport.
// Encoding is not admission: callers retain their workspace and URI validation.
package fileuri

import (
	"net/url"
	"path/filepath"
)

// FromPath preserves path bytes (including case) and URL-escapes them. Only a
// fully qualified local drive path gets the Windows URI leading slash; relative
// and UNC paths are not promoted to admitted local paths.
func FromPath(path string) string {
	uriPath := filepath.ToSlash(path)
	if volume := filepath.VolumeName(path); len(volume) == 2 && volume[1] == ':' && filepath.IsAbs(path) {
		uriPath = "/" + uriPath
	}
	return (&url.URL{Scheme: "file", Path: uriPath}).String()
}
