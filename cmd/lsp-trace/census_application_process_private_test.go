//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	pilot "lsp-trace/internal/censuslineagepilot"
)

func applicationFixturePrivate(t *testing.T) (string, string, string, []string) {
	t.Helper()
	base, src, config, args := inventoryTwoFixturePrivate(t)
	for i := 0; i < 62; i++ {
		if e := os.WriteFile(filepath.Join(src, fmt.Sprintf("eligible-%03d.go", i)), []byte("package owned\n\nfunc A0() {}\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	directory := filepath.Join(base, "application")
	if e := os.Mkdir(directory, 0700); e != nil {
		t.Fatal(e)
	}
	c, e := loadCensusInventoryConfigPrivate(config)
	if e != nil {
		t.Fatal(e)
	}
	c.Application = &censusApplicationConfigPrivate{censusApplicationProfilePrivate, directory, 1 << 20, 2 << 20, 128 << 20, 128}
	saveInventoryConfigPrivate(t, config, c)
	return base, src, config, args
}
func applicationHostObservationPrivate(t *testing.T, r censusInventoryReportPrivate, exit, pid int, joined, stopped bool) {
	t.Helper()
	b := r.ApplicationBinding
	if b == nil {
		t.Fatal("application binding absent")
	}
	directory := r.Configuration.Application.Directory
	result, e := os.ReadFile(filepath.Join(directory, censusApplicationLeafPrivate(b.Segment, "result")))
	if e != nil {
		t.Fatal(e)
	}
	report, e := os.ReadFile(filepath.Join(r.AttemptDirectory, "report.json"))
	if e != nil {
		t.Fatal(e)
	}
	host := censusApplicationHostObservationPrivate{Schema: "lsp-trace.census-application-host-process.private.v1", Trust: censusApplicationHostTrustPrivate, FullPlanSHA256: b.FullPlanSHA256, Segment: b.Segment, ProcessID: pid, ExitCode: exit, Joined: joined, Stopped: stopped, AttemptDirectory: r.AttemptDirectory, ClaimSHA256: b.ClaimSHA256, ResultSHA256: pilot.Digest(result), ReportSHA256: pilot.Digest(report), ScopeSHA256: r.ScopeSHA256}
	if r.Outcome != nil {
		host.NativeSHA256 = r.Outcome.EnvelopeSHA256
		host.NativeBytes = r.Outcome.ByteLength
	}
	if e := writeCensusInventoryFilePrivate(filepath.Join(directory, censusApplicationLeafPrivate(b.Segment, "host")), host); e != nil {
		t.Fatal(e)
	}
}
