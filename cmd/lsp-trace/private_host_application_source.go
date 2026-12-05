//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"syscall"

	pilot "lsp-trace/internal/censuslineagepilot"
)

// Match native source.prunedDirectory: workspace-relative prefix, never basename.
func applicationFileIdentity(st os.FileInfo) string {
	v, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return pilot.Digest([]byte(fmt.Sprintf("%d/%d/%d/%d/%d", v.Dev, v.Ino, st.Size(), st.ModTime().UnixNano(), st.Mode())))
}
