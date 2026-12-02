package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

const privatePreparationFailureJSONL = "{\"schema_version\":\"lsp-trace.census-diagnostic.v1\",\"status\":\"FAILED\",\"stage\":\"config\",\"code\":\"INVALID_CONFIG\",\"retry\":true}\n"

type privatePreparationObservation struct {
	trace                               []string
	starter, manager, handler, provider int
	code                                int
	stdout, stderr                      string
}

// This starter cannot launch anything, even if an unexpected caller reaches Start.
type privatePreparationStarter struct {
	observation *privatePreparationObservation
}

func (s *privatePreparationStarter) Start(context.Context, managedprocess.Spec) (sessionruntime.Child, managedprocess.StartObservation) {
	s.observation.provider++
	return nil, managedprocess.StartObservation{}
}

// Keep the argv shape of inventoryFixturePrivate (census_inventory_private_test.go),
// with the application process fixture's server replacement and appended selector.
// Deliberately do not call either fixture: their files and real CLI/provider are
// unnecessary for the runner ordering contract. None of these paths is opened.
func privatePreparationArgs(application bool) []string {
	args := []string{"--workspace", "/private-order/workspace", "--server", "owned", "--source", ".", "--exclude", "excluded.go", "--publication-root", "/private-order/publication", "--machine", "--private-enumeration-projection", "--private-inventory-config", "/private-order/config.json", "--batch-targets", "1", "--down-depth", "1", "--up-depth", "1", "--max-nodes", "128", "--timeout", "30s", "--request-timeout", "5s"}
	if application {
		args[3] = os.Args[0]
		args = append(args, "--server-arg", "-test.run=^TestInventoryOwnedLSPProcessPrivate$")
	}
	return args
}

func observePrivatePreparation(t *testing.T, application bool, failAt string) privatePreparationObservation {
	t.Helper()
	args := privatePreparationArgs(application)
	opts, err := parseCensusCLIOptions(append([]string{"census"}, args...))
	if err != nil {
		t.Fatal(err)
	}
	// The actual runner parses this same argv again. Check every routing and
	// effect-bearing option rather than accidentally exercising ordinary-folder entry.
	if opts.FolderInvocation || opts.CallerHost || opts.DurableInventory || opts.DurableDescribe || opts.ScopeJobCandidate || opts.EnumerationPreflight || opts.Catalog || opts.Resume != "" || opts.Profile != "" || opts.ConfigPath != "" || opts.PrivateInventoryBridgeConfigPath != "" || opts.PrivateInventoryQualifiedPrepareConfigPath != "" || opts.PrivateAcquisitionDiagnosticPath != "" || opts.PrivateControlFlowDiagnosticPath != "" || opts.PrivateProviderProbePath != "" || !opts.Machine || !opts.PrivateEnumerationProjection || opts.Workspace != args[1] || opts.Server != args[3] || opts.PublicationRoot != args[9] || opts.PrivateInventoryConfigPath != args[13] || !slices.Equal(opts.Sources, []string{"."}) || !slices.Equal(opts.Excludes, []string{"excluded.go"}) || opts.DownDepth != 1 || opts.UpDepth != 1 || opts.MaxNodes != 128 || opts.MaxBatchTargets != 1 || opts.Timeout != 30*time.Second || opts.RequestTimeout != 5*time.Second {
		t.Fatalf("fixture-equivalent explicit private route not parsed: %+v", opts)
	}
	var wantServerArgs []string
	if application {
		wantServerArgs = []string{"-test.run=^TestInventoryOwnedLSPProcessPrivate$"}
	}
	if !slices.Equal(opts.ServerArgs, wantServerArgs) {
		t.Fatalf("fixture server args: %q", opts.ServerArgs)
	}
	var got privatePreparationObservation
	failure := errors.New("private failure must not escape")
	starter := &privatePreparationStarter{&got}
	manager := &sessionruntime.Manager{} // identity only; never initialized or used
	// No production dependency factory: unlisted hooks remain nil, not live fallbacks.
	deps := censusRunnerDependencies{
		abs: func(path string) (string, error) {
			step := "commandAbs"
			if path == opts.Workspace {
				step = "workspaceAbs"
			}
			got.trace = append(got.trace, step)
			if failAt == "abs" && step == "workspaceAbs" {
				return "", failure
			}
			return path, nil
		},
		openRoot: func(path string) (*publication.Root, error) {
			got.trace = append(got.trace, "openRoot")
			if path != opts.PublicationRoot {
				t.Fatalf("unexpected root %q", path)
			}
			if failAt == "openRoot" {
				return nil, failure
			}
			// Close on this empty capability is a no-op, avoiding real root IO.
			return &publication.Root{}, nil
		},
		lookPath: func(command string) (string, error) {
			got.trace = append(got.trace, "lookPath")
			if command != opts.Server {
				t.Fatalf("unexpected command %q", command)
			}
			return "/private-order/server", nil
		},
		newStarter: func() (sessionruntime.Starter, error) {
			got.trace = append(got.trace, "starter")
			got.starter++
			if failAt == "starter" {
				return nil, failure
			}
			return starter, nil
		},
		newManager: func(cfg sessionruntime.Config) (*sessionruntime.Manager, error) {
			got.trace = append(got.trace, "manager")
			got.manager++
			if cfg.Starter != starter {
				t.Fatal("injected starter not propagated")
			}
			return manager, nil
		},
		shutdownManager: func(*sessionruntime.Manager) error { t.Fatal("unexpected shutdown"); return nil },
		runPrivateInventory: func(o censusCLIOptions, cfg censusCoreConfig, _, _ io.Writer) int {
			got.trace = append(got.trace, "privateHandler")
			got.handler++
			if !reflect.DeepEqual(o, opts) || cfg.runner.manager != manager || cfg.privateFreshRunner == nil || !cfg.runner.privateEnumerationProjection || cfg.runner.start.Process.Path != "/private-order/server" || !slices.Equal(cfg.runner.start.Process.Args, wantServerArgs) {
				t.Fatal("private handler did not receive admitted fixture and injected manager")
			}
			return 0
		},
		runOwnedInventory: func(censusCLIOptions, io.Writer, io.Writer) int { t.Fatal("unexpected owned route"); return 1 },
		resolveFolder: func(censusCLIOptions) (censusCLIOptions, error) {
			t.Fatal("unexpected folder route")
			return censusCLIOptions{}, failure
		},
		runNativeCatalog: func(censusCLIOptions, censusCoreConfig, io.Writer, io.Writer) int {
			t.Fatal("unexpected catalog route")
			return 1
		},
		runCore: func(censusCLIOptions, censusCoreConfig, censusCoreDependencies) censusPublicationOutcome {
			t.Fatal("unexpected core route")
			return censusPublicationOutcome{}
		},
	}
	var stdout, stderr bytes.Buffer
	got.code = runCensusWithDependencies(args, &stdout, &stderr, deps)
	got.stdout, got.stderr = stdout.String(), stderr.String()
	return got
}

// Shared by positive cases and negative controls: a failure must match the
// entire trace/count/output tuple, not merely the generic INVALID_CONFIG code.
func privatePreparationMatches(got, want privatePreparationObservation) bool {
	return reflect.DeepEqual(got, want)
}

func TestCensusPrivatePreparationOrder(t *testing.T) {
	for _, application := range []bool{false, true} {
		name := "inventory"
		if application {
			name = "application"
		}
		t.Run(name, func(t *testing.T) {
			baseline := privatePreparationObservation{trace: []string{"workspaceAbs", "openRoot", "lookPath", "commandAbs", "starter", "manager", "privateHandler"}, starter: 1, manager: 1, handler: 1}
			if got := observePrivatePreparation(t, application, ""); !privatePreparationMatches(got, baseline) {
				t.Fatalf("baseline: got=%+v want=%+v", got, baseline)
			}
			for _, tc := range []struct {
				name     string
				trace    []string
				starters int
			}{
				{"abs", []string{"workspaceAbs"}, 0},
				{"openRoot", []string{"workspaceAbs", "openRoot"}, 0},
				{"starter", []string{"workspaceAbs", "openRoot", "lookPath", "commandAbs", "starter"}, 1},
			} {
				t.Run(tc.name, func(t *testing.T) {
					want := privatePreparationObservation{trace: tc.trace, starter: tc.starters, code: 1, stderr: privatePreparationFailureJSONL}
					got := observePrivatePreparation(t, application, tc.name)
					if !privatePreparationMatches(got, want) {
						t.Fatalf("ordering/output: got=%+v want=%+v", got, want)
					}
					// Bypass only the injected refusal: the real runner must reach the
					// inert private handler, and the failure guard must reject it.
					bypass := observePrivatePreparation(t, application, "")
					if !privatePreparationMatches(bypass, baseline) || privatePreparationMatches(bypass, want) {
						t.Fatal("bypass control not discriminated")
					}
					// Same public failure bytes, but an unexpected downstream call:
					// a diagnostic-only assertion would wrongly accept these controls.
					for _, field := range []string{"starter", "manager", "handler", "provider", "trace", "stdout", "stderr", "code"} {
						bad := got
						switch field {
						case "starter":
							bad.starter++
						case "manager":
							bad.manager++
						case "handler":
							bad.handler++
						case "provider":
							bad.provider++
						case "trace":
							bad.trace = append(slices.Clone(got.trace), "unexpected")
						case "stdout":
							bad.stdout = "attempt locator"
						case "stderr":
							bad.stderr = "{}\n"
						case "code":
							bad.code = 0
						}
						if privatePreparationMatches(bad, want) {
							t.Fatalf("%s control not discriminated", field)
						}
					}
					t.Log("ordering/output PASS; bypass and eight single-field controls REJECTED")
				})
			}
		})
	}
}
