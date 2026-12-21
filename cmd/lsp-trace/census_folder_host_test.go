package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceassembly"
	"lsp-trace/internal/censussourcedriver"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
)

// Every native boundary is inert and observable; these tests cannot start a server.
func censusFolderHostGuardDependencies(calls *[]string) censusNativeCatalogDependencies {
	stop := errors.New("host guard test stop")
	return censusNativeCatalogDependencies{
		enumerate: func(censusCLIOptions) ([]censusacquisition.SourceFile, error) {
			*calls = append(*calls, "enumerate")
			return nil, stop
		},
		buildPlan: func([]censusacquisition.SourceFile, string, int) (censussourceplan.Plan, error) {
			*calls = append(*calls, "buildPlan")
			return censussourceplan.Plan{}, stop
		},
		validatePlan: func(censussourceplan.Plan, int) error {
			*calls = append(*calls, "validatePlan")
			return stop
		},
		runSession: func(initializedAcquisitionRunnerConfig, func(context.Context, *initializedAcquisitionRuntime) int) int {
			*calls = append(*calls, "runSession")
			return 1
		},
		openRoots: func(string) (*publication.Root, *publication.Root, func() error, error) {
			*calls = append(*calls, "openRoots")
			return nil, nil, nil, stop
		},
		discoverPartition: func(context.Context, censusCLIOptions, *initializedAcquisitionRuntime, []censusacquisition.SourceFile) (censusacquisition.Discovery, error) {
			*calls = append(*calls, "discoverPartition")
			return censusacquisition.Discovery{}, stop
		},
		runAssembly: func(context.Context, censussourceassembly.Request) (censussourcedriver.Result, *censussourceassembly.TerminalRecord) {
			*calls = append(*calls, "runAssembly")
			return censussourcedriver.Result{}, nil
		},
	}
}

func TestCensusFolderMissingHostPreservesExplicitNativeAcquisition(t *testing.T) {
	for _, machine := range []bool{false, true} {
		var calls []string
		var out, errout bytes.Buffer
		runCensusNativeCatalogWithDependencies(censusCLIOptions{FolderInvocation: false, Machine: machine}, censusCoreConfig{}, &out, &errout, censusFolderHostGuardDependencies(&calls))
		want := []byte("host guard test stop\n")
		if machine {
			diagnostic, _ := buildCensusCLIDiagnostic(censusStageDiscovery, nil)
			want, _ = marshalCensusCLIDiagnostic(diagnostic)
		}
		if len(calls) != 1 || calls[0] != "enumerate" || !bytes.Equal(errout.Bytes(), want) {
			t.Errorf("ASSERT_EXPLICIT_NATIVE_ACQUISITION_PRESERVED: machine=%v calls=%v stderr=%q", machine, calls, errout.String())
		} else {
			t.Logf("ASSERT_EXPLICIT_NATIVE_ACQUISITION_PRESERVED: PASS machine=%v", machine)
		}
	}
}
