package main

import (
	"errors"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/projectionfailure"
	"lsp-trace/internal/requestlifecycle"
)

// Certification consumes the scope's sources before either projector or publisher
// runs. Failure after certification never keeps or recertifies original backing.
func (r *initializedAcquisitionRuntime) finalizeLifecycleDiagnostic(public []byte, root, selector string) (string, error) {
	source, ok := r.manager.DiagnosticSnapshotSetFor(r.attemptID, r.diagnosticGeneration, r.diagnosticHandles(), requestlifecycle.MaxRecords)
	if !ok {
		return "SOURCE_UNCERTIFIED", errors.New("private lifecycle source unavailable")
	}
	raw, err := requestlifecycle.ProjectRuntime(source, public, "")
	if err != nil {
		return "PROJECTION_REJECTED", err
	}
	err = manageddiagnostic.PublishHardened(root, selector, raw, func(raw []byte) error { _, err := requestlifecycle.Verify(raw, public); return err })
	if err != nil {
		return "PUBLICATION_REJECTED", err
	}
	return "", nil
}

func (r *initializedAcquisitionRuntime) finalizeProjectionFailureDiagnostic(req projectionfailure.Request, root, selector string) (string, error) {
	source, ok := r.manager.DiagnosticSnapshotSetFor(r.attemptID, r.diagnosticGeneration, r.diagnosticHandles(), projectionfailure.MaxRecords)
	if !ok {
		return "SOURCE_UNCERTIFIED", errors.New("private projection failure source unavailable")
	}
	raw, err := projectionfailure.Project(source, req)
	if err != nil {
		return "PRIVATE_PROJECTION_REJECTED", err
	}
	if err := manageddiagnostic.PublishHardened(root, selector, raw, projectionfailure.Validate); err != nil {
		return "PRIVATE_PUBLICATION_REJECTED", err
	}
	return "", nil
}
