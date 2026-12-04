//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"lsp-trace/internal/managedprocess"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/scopejob"
)

// Shared by the compile-only hosted fixture and the non-provider regression.
func hostedRetainedFixtureOptions(t *testing.T, workspace string) censusCLIOptions {
	t.Helper()
	// Call once per fresh test-owned workspace, from nonparallel tests only:
	// ordinary profile discovery must never merge an inherited user config.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "lsp-trace")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal("fixture profile directory creation failed")
	}
	config, err := os.OpenFile(filepath.Join(dir, "config.toml"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatalf("fixture profile create_ok=false error_class=%T", err)
	}
	command := "gopls"
	if pinned := os.Getenv("LSP_TRACE_RETAINED_GOPLS"); pinned != "" {
		if !filepath.IsAbs(pinned) {
			t.Fatal("pinned gopls path must be absolute")
		}
		command = pinned
	}
	_, writeErr := fmt.Fprintf(config, "[profiles.gopls]\ncommand = %q\nargs = []\nenv = []\nlanguage_ids = [\"go\"]\n", command)
	if err := errors.Join(writeErr, config.Close()); err != nil {
		t.Fatalf("fixture profile write_close_ok=false error_class=%T", err)
	}
	root := hostedRetainedFixturePrivateRoot(t, t.TempDir())
	// Frozen explicit test allowance, checked below against production quotes.
	// H includes 64MiB creation/enumeration, two batches, one prefix check and
	// two inspections. 72 is the least whole batch-vector multiplier covering
	// that complete sum (work is the limiting coordinate), not 72 acquisitions.
	h, _, units := hostedRetainedFixtureFunding(t, 16)
	return censusCLIOptions{Workspace: workspace, Profile: "gopls", Sources: []string{"."}, StorageBytes: 4 << 30, AcquisitionBytes: h, AcquisitionBatches: units, AcquisitionQueries: 16, InventoryInterpreter: "unused", InventoryReviewer: "unused-reviewer", PublicationRoot: root}
}

// The parent seam lets the pure regression control parent permissions without
// changing the process umask or relying on testing.TempDir's implementation.
func hostedRetainedFixturePrivateRoot(t *testing.T, parent string) string {
	t.Helper()
	child := filepath.Join(parent, "publication")
	// Mkdir must create a new child; never accept a pre-existing directory.
	// Unlike TempDir's returned child, this requests no group/other access.
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatalf("fixture root mkdir_ok=false error_class=%T", err)
	}
	root, err := filepath.EvalSymlinks(child)
	if err != nil {
		t.Fatalf("fixture root canonicalize_ok=false error_class=%T", err)
	}
	return root
}

// Metadata only: no publication.OpenRoot, storage discovery, or owner start.
// Both hosted Unix targets use the same UID comparison as validateRootOwner.
func assertHostedRetainedFixtureRoot(t *testing.T, root, workspace string) {
	t.Helper()
	info, err := os.Stat(root)
	if err != nil {
		t.Fatalf("fixture root stat_ok=false error_class=%T", err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("fixture root stat_ok=true canonicalize_ok=false error_class=%T", err)
	}
	stat, ownerObserved := info.Sys().(*syscall.Stat_t)
	ownerMatch := ownerObserved && stat.Uid == uint32(os.Geteuid())
	overlap := censusPathWithin(workspace, canonical)
	t.Logf("fixture root stat_ok=true canonical_equal=%t is_dir=%t permissions=%04o workspace_overlap=%t owner_observed=%t owner_match=%t", canonical == root, info.IsDir(), info.Mode().Perm(), overlap, ownerObserved, ownerMatch)
	if canonical != root {
		t.Fatal("fixture root canonical_equal=false")
	}
	if !info.IsDir() {
		t.Fatal("fixture root is_dir=false")
	}
	if info.Mode().Perm() != 0700 {
		t.Fatalf("fixture root permissions=%04o want=0700", info.Mode().Perm())
	}
	if overlap {
		t.Fatal("fixture root workspace_overlap=true")
	}
	if !ownerObserved {
		t.Fatal("fixture root owner_match=unobserved")
	}
	if !ownerMatch {
		t.Fatal("fixture root owner_match=false")
	}
}

func TestHostedRetainedFixturePrivateRootUnderPublicParent(t *testing.T) {
	parent := t.TempDir()
	// This is a test-owned parent, never an ambient directory or global umask.
	if err := os.Chmod(parent, 0755); err != nil {
		t.Fatalf("fixture parent chmod_ok=false error_class=%T", err)
	}
	info, err := os.Stat(parent)
	if err != nil {
		t.Fatalf("fixture parent stat_ok=false error_class=%T", err)
	}
	if info.Mode().Perm() != 0755 {
		t.Fatalf("fixture parent permissions=%04o want=0755", info.Mode().Perm())
	}
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("fixture workspace canonicalize_ok=false error_class=%T", err)
	}
	root := hostedRetainedFixturePrivateRoot(t, parent)
	assertHostedRetainedFixtureRoot(t, root, workspace)
	canonicalParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatalf("fixture parent canonicalize_ok=false error_class=%T", err)
	}
	if root == canonicalParent || filepath.Dir(root) != canonicalParent {
		t.Fatal("fixture root fresh_child=false")
	}
}

// Configuration-only: an empty PATH prevents accidental executable discovery.
// Neither this test nor the shared setup constructs or starts a provider.
func TestHostedRetainedFixtureProfileSelection(t *testing.T) {
	t.Setenv("LSP_TRACE_RETAINED_GOPLS", "")
	t.Setenv("PATH", t.TempDir())
	for _, inherited := range []string{"absent", "malformed"} {
		t.Run(inherited, func(t *testing.T) {
			userConfig := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", userConfig)
			workspace, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := loadRequestedProfile(workspace, profileFlags{Name: "gopls"}); !errors.Is(err, errProfileNotFound) {
				t.Fatalf("absent project profile: got %v, want errProfileNotFound", err)
			}
			if inherited == "malformed" {
				if err := os.Mkdir(filepath.Join(userConfig, "lsp-trace"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(userConfig, "lsp-trace", "config.toml"), []byte("[invalid"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for name, body := range map[string]string{
				"a.go":   "package retained\nfunc One() {}\nfunc Two() {}\n",
				"b.go":   "package retained\nfunc Three() {}\nfunc Four() {}\n",
				"go.mod": "module retained.test\n\ngo 1.26\n",
			} {
				if err := os.WriteFile(filepath.Join(workspace, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			o := hostedRetainedFixtureOptions(t, workspace)
			if o.ConfigPath != "" {
				t.Fatal("fixture profile must use ordinary discovery, not ConfigPath")
			}
			profile, err := loadRequestedProfile(workspace, profileFlags{Name: o.Profile})
			if err != nil {
				t.Fatalf("fixture profile resolution: %v", err)
			}
			if profile.Command != "gopls" || len(profile.Args) != 0 || len(profile.Environment) != 0 || profile.LanguageID != "go" || !slices.Equal(profile.LanguageIDs, []string{"go"}) {
				t.Fatalf("fixture profile fields: %+v", profile)
			}
			if os.Getenv("XDG_CONFIG_HOME") == userConfig {
				t.Fatal("fixture inherited user configuration")
			}
			if _, err := os.Lstat(filepath.Join(workspace, ".lsp-trace.toml")); !os.IsNotExist(err) {
				t.Fatal("unexpected workspace profile", err)
			}
			info, err := os.Stat(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "lsp-trace", "config.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
				t.Fatalf("fixture profile mode=%v want regular 0600", info.Mode())
			}
			name, selection, err := freezeCensusSelection(workspace, o.Profile)
			if err != nil || name != "gopls" || selection == nil {
				t.Fatalf("fixture selection identity: name=%q err=%v", name, err)
			}
			if selection.DefaultLanguage != "go" || !slices.Equal(selection.LanguageIDs, []string{"go"}) {
				t.Fatalf("fixture Go eligibility: %+v", selection)
			}
			entries, err := os.ReadDir(workspace)
			if err != nil {
				t.Fatal(err)
			}
			var selected []string
			for _, entry := range entries {
				language, err := selection.Resolve(entry.Name())
				if err != nil {
					t.Fatal(err)
				}
				if slices.Contains(selection.LanguageIDs, language) {
					selected = append(selected, entry.Name())
				}
			}
			if !slices.Equal(selected, []string{"a.go", "b.go"}) {
				t.Fatalf("fixture selected denominator=%v want [a.go b.go]", selected)
			}
		})
	}
}

// Upper bounds, not measured gopls output sizes or new production grants.
// Two flat functions/file: 1 SYMBOLS + 2*(D,R,INCOMING,OUTGOING) = 9
// families, each with at most three 16MiB objects, plus an 8MiB record.
// Repeated references are counted again, as required by the history contract.
func hostedRetainedFixtureFunding(t *testing.T, queries uint64, linux ...bool) (uint64, [14]uint64, uint64) {
	t.Helper()
	const recordBytes = uint64(8<<20) + 9*3*(16<<20)
	const recordObjects = uint64(1 + 9*3)
	h := uint64(64 << 20) // entire unchanged enumeration/creation allowance
	var total [14]uint64
	add := func(q uint64, v [14]uint64, ok bool) {
		t.Helper()
		if !ok || q > ^uint64(0)-h {
			t.Fatal("fixture quote overflow")
		}
		h += q
		for i, n := range v {
			if n > ^uint64(0)-total[i] {
				t.Fatal("fixture vector overflow", i)
			}
			total[i] += n
		}
	}
	q, batch, ok := is.InventoryRetainedBatchQuoteV1(queries)
	add(q, batch, ok)
	add(q, batch, ok)
	add(is.InventoryRetainedHistoryQuoteV1(1, recordBytes, recordObjects))
	add(is.InventoryRetainedInspectionQuoteV1(2, 2*recordBytes, 2*recordObjects))
	add(is.InventoryRetainedInspectionQuoteV1(3, 2*recordBytes+is.InventoryInspectionReceiptBytesV1, 2*recordObjects+1))
	isLinux := runtime.GOOS == "linux"
	if len(linux) == 1 {
		isLinux = linux[0]
	}
	if isLinux {
		policy := censusOrdinaryLinuxPolicyV1()
		// The fixed accepted input bounds, not an ambient-size/heap guess. The
		// actual prepared quote must fit this componentwise maximum.
		quote, ok := managedprocess.QuoteOrdinaryLinuxV1(managedprocess.OrdinaryLinuxPolicyRequestV1{Version: policy.Version, Backend: policy.Backend, Target: policy.Target, ExportAttempts: policy.ExportAttempts, Input: managedprocess.OrdinaryLinuxInputV1{MemberEntries: 16, ProviderEntries: 16, ArgumentEntries: 128, EnvironmentEntries: 256, InputBytes: (4<<20 - 4096) / 6, SerializedBytes: 4 << 20, IdentityPasses: 2, StderrRetention: 65536}})
		if !ok {
			t.Fatal("Linux fixture maximum quote")
		}
		pv, ok := is.InventoryLinuxPreparationVectorV1(policy.PreparationH)
		add(policy.PreparationH, pv, ok)
		add(policy.PreparationH, pv, ok)
		bv, ok := is.InventoryLinuxBackendVectorV1(quote)
		add(quote.H, bv, ok)
		add(quote.H, bv, ok)
	}
	// CLI units multiply the batch vector; find the smallest integer dominating
	// the complete componentwise sum. Units are capacity, not executed batches.
	units := uint64(2)
	for i, n := range total {
		if batch[i] == 0 {
			if n != 0 {
				t.Fatal("fixture cannot fund currency", i)
			}
			continue
		}
		needed := n / batch[i]
		if n%batch[i] != 0 {
			needed++
		}
		units = max(units, needed)
	}
	if h > 1<<40 || units > 1<<20 {
		t.Fatal("fixture exceeds explicit CLI bounds")
	}
	return h, total, units
}

// No owner start, store creation, provider construction, acquisition or replay.
// Only test temporary-directory setup, metadata checks and pure constructors.
func TestHostedRetainedFixtureConfigEligibility(t *testing.T) {
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o := hostedRetainedFixtureOptions(t, workspace)
	t.Run("existing-canonical-private-root", func(t *testing.T) {
		assertHostedRetainedFixtureRoot(t, o.PublicationRoot, workspace)
		entries, err := os.ReadDir(o.PublicationRoot)
		if err != nil || len(entries) != 0 {
			t.Fatal("pure fixture has store effects", err)
		}
	})
	t.Run("constructor-and-full-funding", func(t *testing.T) {
		// The same option-to-vector mapping as runCensusOwnerStart; all fixture
		// constants live in hostedRetainedFixtureOptions, not another option literal.
		_, vector, ok := is.InventoryRetainedBatchQuoteV1(o.AcquisitionQueries)
		if !ok {
			t.Fatal("batch quote rejected")
		}
		for i, n := range vector {
			if n != 0 && o.AcquisitionBatches > ^uint64(0)/n {
				t.Fatal("allocation overflow")
			}
			vector[i] *= o.AcquisitionBatches
		}
		selection, err := scopejob.FreezeSelection([]string{"go"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		c, err := scopejob.Canonical(scopejob.Config{Workspace: workspace, Roots: o.Sources, Profile: o.Profile, Language: selection.DefaultLanguage, Selection: selection, Budget: scopejob.DefaultBudget()})
		if err != nil {
			t.Fatal(err)
		}
		limits := ai.InventoryAcquisitionLimits{MaxQueriesPerOperation: o.AcquisitionQueries, MaxOperations: o.AcquisitionBatches, Vector: vector}
		config, err := ai.RetainedAcquisitionConfig(c, o.AcquisitionBytes, limits)
		if runtime.GOOS == "linux" {
			config, err = ai.RetainedLinuxAcquisitionConfig(c, o.AcquisitionBytes, limits, censusOrdinaryLinuxPolicyV1())
		}
		if err != nil {
			t.Fatal("exact fixture retained constructor rejected", err)
		}
		h, required, units := hostedRetainedFixtureFunding(t, o.AcquisitionQueries)
		t.Logf("H required=%d configured=%d; vector units required=%d configured=%d; vector required=%v allocation=%v", h, config.BudgetBytes, units, o.AcquisitionBatches, required, vector)
		if config.BudgetBytes < h {
			t.Error("fixture full H funding")
		}
		for i, n := range required {
			if vector[i] < n {
				t.Error("fixture full vector funding", i)
			}
		}
		// 1 documentSymbol + two symbols*(D + R + prepare + incoming + outgoing).
		if o.AcquisitionQueries < 1+2*(1+1+3) || o.AcquisitionBatches < 2 {
			t.Error("fixture fixed workload coverage")
		}
	})
}
