//go:build darwin || linux

package main

import (
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestOrdinaryLinuxPinnedFixtureProfile(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	pinned := filepath.Join(t.TempDir(), "not-executed-gopls")
	t.Setenv("LSP_TRACE_RETAINED_GOPLS", pinned)
	workspace, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	hostedRetainedFixtureOptions(t, workspace)
	load := func(h uint64) (resolvedProfile, error) {
		p, _, err := loadOrdinaryProfileV1(workspace, managedprocess.NewOrdinaryLinuxPreparationV1(h), func() []string { return []string{"XDG_CONFIG_HOME=" + os.Getenv("XDG_CONFIG_HOME")} })
		return p, err
	}
	if _, err := load(0); err == nil {
		t.Fatal("unfunded preparation accepted")
	}
	p, e := load(censusOrdinaryLinuxPolicyV1().PreparationH)
	if e != nil || p.Command != pinned || !slices.Equal(p.LanguageIDs, []string{"go"}) || len(p.Args)+len(p.Environment) != 0 {
		t.Fatal("installed binary identity", e)
	}
	project := filepath.Join(workspace, ".lsp-trace.toml")
	if err := os.WriteFile(project, []byte("[profiles.gopls]\nlanguage_ids=[\"go\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := load(censusOrdinaryLinuxPolicyV1().PreparationH); err != nil || p.Command != pinned {
		t.Fatal("classification changed paid launch", err)
	}
	if err := os.WriteFile(project, []byte("[profiles.gopls]\nargs=[]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := load(censusOrdinaryLinuxPolicyV1().PreparationH); err == nil {
		t.Fatal("workspace launch field accepted")
	}
	if err := os.Rename(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "lsp-trace", "config.toml"), project); err != nil {
		t.Fatal(err)
	}
	if _, err := load(censusOrdinaryLinuxPolicyV1().PreparationH); err == nil {
		t.Fatal("workspace-only pin accepted")
	}
}

func TestOrdinaryLinuxFixtureFunding(t *testing.T) {
	base, prior, _ := hostedRetainedFixtureFunding(t, 16, false)
	if base != 374426828800 {
		t.Fatal("Darwin fixture budget changed", base)
	}
	p := censusOrdinaryLinuxPolicyV1()
	if p.PreparationH != 8<<20 || p.ExportAttempts != 4 {
		t.Fatal("explicit policy changed", p)
	}
	const input = (4<<20 - 4096) / 6
	q, ok := managedprocess.QuoteOrdinaryLinuxV1(managedprocess.OrdinaryLinuxPolicyRequestV1{Version: p.Version, Backend: p.Backend, Target: p.Target, ExportAttempts: 4, Input: managedprocess.OrdinaryLinuxInputV1{MemberEntries: 16, ProviderEntries: 16, ArgumentEntries: 128, EnvironmentEntries: 256, InputBytes: input, SerializedBytes: 4 << 20, IdentityPasses: 2, StderrRetention: 65536}})
	if !ok {
		t.Fatal("upper quote")
	}
	// Independent literal ledger, including the explicit twelve-site V4 delta.
	entries := uint64(875 + 43*4 + 2*128 + 2*256 + 3*16 + 16)
	h := entries + 2*(input+4*(4<<20)) + 5*65536 + 4096 + q.CellStorage
	if q.H != h {
		t.Fatal("independent H", q.H, h)
	}
	got, total, units := hostedRetainedFixtureFunding(t, 16, true)
	if got != base+2*(8<<20+h) {
		t.Fatal("explicit total capacity", got)
	}
	prep, ok := is.InventoryLinuxPreparationVectorV1(8 << 20)
	if !ok {
		t.Fatal("prep")
	}
	const raw = 2 * (32*4096 + 1025*4097)
	expected := [14]uint64{h, 0, 0, 0, 0, 0, 0, 32*h + q.CensusWork, 0, entries, 0, raw, raw, 65536}
	for i, n := range expected {
		if total[i] != prior[i]+2*prep[i]+2*n {
			t.Fatal("full fixture vector", i, total[i])
		}
	}
	_, batch, ok := is.InventoryRetainedBatchQuoteV1(16)
	if !ok {
		t.Fatal("batch")
	}
	necessary := false
	for i, n := range total {
		if units*batch[i] < n {
			t.Fatal("units insufficient", i)
		}
		if (units-1)*batch[i] < n {
			necessary = true
		}
	}
	if !necessary {
		t.Fatal("fixture allowance is not least whole multiplier")
	}
}
