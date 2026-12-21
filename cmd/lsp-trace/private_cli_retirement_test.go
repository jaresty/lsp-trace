package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// This is the exact CLI-only retirement manifest. Internal product/semantic
// packages remain owned by their surviving retained consumers, not this guard.
var retiredPrivateCLIFiles = []string{
	"private_ready_provisioning.go",
	"private_ready_provisioning_test.go",
	"private_source_complete_describe.go",
	"private_source_complete_describe_pipe_fixture_test.go",
	"private_source_complete_describe_test.go",
	"private_source_failure_diagnostic_v1.go",
	"private_source_failure_diagnostic_v1_test.go",
	"private_source_host_application.go",
	"private_source_host_application_test.go",
	"private_source_prepare_describe.go",
	"private_source_prepare_describe_pipe_fixture_test.go",
	"private_source_prepare_describe_test.go",
	"private_source_prepare_trace.go",
	"private_source_prepare_trace_test.go",
	"private_source_rd_prepare.go",
	"private_source_rd_prepare_test.go",
	"private_source_rd_trace.go",
	"private_source_rd_trace_test.go",
	"private_source_start.go",
	"private_source_start_test.go",
	"private_source_timing_test.go",
	"private_host_application.go",
	"private_host_application_allowance.go",
	"private_host_application_bindingrepair_test.go",
	"private_host_application_failure.go",
	"private_host_application_failure_test.go",
	"private_host_application_finalize_attempt.go",
	"private_host_application_finalize_deadline_test.go",
	"private_host_application_finalize_diagnostic.go",
	"private_host_application_finalize_diagnostic_test.go",
	"private_host_application_finalize_publication.go",
	"private_host_application_finalize_retry_test.go",
	"private_host_application_host.go",
	"private_host_application_inventory_v3.go",
	"private_host_application_inventory_v3_host.go",
	"private_host_application_inventory_v3_owner.go",
	"private_host_application_inventory_v3_owner_test.go",
	"private_host_application_inventory_v3_publication.go",
	"private_host_application_inventory_v3_recovery_test.go",
	"private_host_application_inventory_v3_test.go",
	"private_host_application_inventory_v3_transport_test.go",
	"private_host_application_io.go",
	"private_host_application_literal.go",
	"private_host_application_norace_test.go",
	"private_host_application_publication_binding.go",
	"private_host_application_publicationrepair_test.go",
	"private_host_application_publish_darwin.go",
	"private_host_application_publish_linux.go",
	"private_host_application_race_test.go",
	"private_host_application_source.go",
	"private_host_application_startup.go",
	"private_host_application_startup_descriptor_test.go",
	"private_host_application_unit_policy.go",
	"private_host_connected_retirement_test.go",
	"private_host_product_paths_v3.go",
	"private_host_product_request_io_v3.go",
	"private_host_product_transfer_v3.go",
	"private_host_product_v3.go",
	"private_host_product_v3_test.go",
	"private_host_root_separation.go",
	"private_host_root_separation_test.go",
	"census_review_mode_finalize_test.go",
	"census_review_mode_nonempty_test.go",
}

func TestRetiredPrivateCLIFileClosure(t *testing.T) {
	if len(retiredPrivateCLIFiles) != 63 {
		t.Fatal("private CLI retirement manifest must contain exactly 63 files")
	}
	seen := map[string]bool{}
	for _, name := range retiredPrivateCLIFiles {
		if seen[name] {
			t.Errorf("duplicate retired filename: %s", name)
		}
		seen[name] = true
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Errorf("retired private CLI file remains: %s (%v)", name, err)
		}
	}
}

func TestRetiredPrivateCLIEntryClosure(t *testing.T) {
	retired := map[string]bool{}
	for _, name := range []string{
		"startConnectedSource", "finishPrivateSourceStart", "executePrivateSourceHostOwned",
		"runPrivateSourcePrepareDescribe", "runPrivateSourcePrepareDescribeTraced",
		"executePrivateSourcePrepareDescribe", "privateSourcePrepareDescribeOwned",
		"runPrivateSourceCompleteDescribe", "executePrivateSourceCompleteDescribe",
		"runPrivateSourcePrepareRDTraced", "privateRDNativeCLI", "executePrivateRD",
		"runPrivateReadyProvisioning", "runApplicationInventoryControllerV3",
		"applicationFinalizeDispatch", "applicationFinalizeDispatchWithObservation",
		"applicationHostHelper", "acquireHostProductWithCleanupV3", "acquireHostProductWithHookV3",
	} {
		retired[name] = true
	}
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && retired[id.Name] {
				t.Errorf("retired private CLI entry %s in %s", id.Name, path)
			}
			return true
		})
	}
}

func TestRetiredPrivateCLIPublicBoundary(t *testing.T) {
	out, diagnostic, code := captureRun(t, []string{"not-a-command"})
	if code == 0 || diagnostic == "" {
		t.Fatal("missing unknown-command control")
	}
	for _, name := range []string{"private-host-application", "private-host-v3", "source-start", "source-prepare-describe", "source-complete-describe", "source-prepare-rd", "initialize-ready"} {
		t.Run(name, func(t *testing.T) {
			actual, errout, status := captureRun(t, []string{name})
			if status != code || actual != out || errout != diagnostic {
				t.Fatalf("retired private command %s differs from unknown-command control", name)
			}
			var censusOut, censusDiagnostic bytes.Buffer
			// No effectful dependencies: refusal must precede provider/store access.
			if got := runCensusWithDependencies([]string{name}, &censusOut, &censusDiagnostic, censusRunnerDependencies{}); got == 0 || censusOut.Len() != 0 || !strings.Contains(censusDiagnostic.String(), "INVALID_SYNTAX") {
				t.Fatalf("retired census command %s escaped syntax refusal: %d %s", name, got, &censusDiagnostic)
			}
		})
	}
}
