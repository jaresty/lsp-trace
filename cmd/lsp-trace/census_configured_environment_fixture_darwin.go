//go:build darwin && lsp_trace_retained_go_fixture

package main

import (
	"debug/buildinfo"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	ai "lsp-trace/internal/applicationinventory"
)

// Set only by the retained-native root while building its private CLI. No
// ambient variable, inherited file descriptor, or runtime option activates it.
var retainedGoBinding string

func configuredCensusEnvironment(batch ai.InventoryNativeBatchV1, _ []string) ([]string, error) {
	bad := ai.ErrDurableInventory
	raw, err := base64.RawURLEncoding.DecodeString(retainedGoBinding)
	fields := strings.Split(string(raw), "\x00")
	if err != nil || len(fields) != 4 {
		return nil, bad
	}
	workspace, provider, dir, tool := fields[0], fields[1], fields[2], fields[3]
	r := batch.Provider
	if !batch.Retained || r == nil || batch.Workspace != workspace || r.Executable != provider || r.Name != "gopls" || len(r.Args) != 0 || len(batch.Members) != 1 || batch.Members[0].LanguageID != "go" {
		return nil, bad
	}
	if !filepath.IsAbs(dir) || strings.ContainsRune(dir, os.PathListSeparator) || !filepath.IsAbs(tool) {
		return nil, bad
	}
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil || canonical != dir {
		return nil, bad
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0700 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, bad
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "go" {
		return nil, bad
	}
	target, err := os.Readlink(filepath.Join(dir, "go"))
	if err != nil || target != tool {
		return nil, bad
	}
	canonical, err = filepath.EvalSymlinks(tool)
	if err != nil || canonical != tool {
		return nil, bad
	}
	st, err = os.Stat(tool)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return nil, bad
	}
	info, err := buildinfo.ReadFile(tool)
	if err != nil || info.Path != "cmd/go" || info.GoVersion != runtime.Version() {
		return nil, bad
	}
	return []string{"PATH=" + dir + ":/usr/bin:/bin", "GOENV=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOVCS=*:off", "GOTELEMETRY=off"}, nil
}
