package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/presentation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/schema"
	"lsp-trace/internal/sourceobject"
)

// savedResultError keeps typed internal causes while public text is bounded and
// actionable. It never prints provider reasons or artifact-authored paths.
type savedResultError struct {
	Code, Action string
	Cause        error
}

func (e *savedResultError) Error() string { return e.Code + ": " + e.Action }
func (e *savedResultError) Unwrap() error { return e.Cause }
func savedFailure(code, action string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return &savedResultError{"CANCELED", "saved-result delivery canceled; no successful view", err}
	}
	var policy *publication.StoragePolicyError
	if errors.As(err, &policy) {
		return &savedResultError{"UNSUPPORTED_ACCOUNTING_STORE", policy.Error(), err}
	}
	var object *sourceobject.Error
	classifiedObject := errors.As(err, &object)
	if classifiedObject && object.Code == sourceobject.CodeLimit || !classifiedObject && errors.Is(err, publication.ErrBoundFileLimit) {
		return &savedResultError{"SIZE_LIMIT", "object/read SIZE LIMIT exceeded", err}
	}
	return &savedResultError{code, action, err}
}

type savedResult struct {
	input  inspectArtifactLoad
	native *presentation.NativeTraceView
}

// resolveSavedInput is the sole selector/direct-artifact resolution boundary.
// Selector custody remains owned by loadValidatedCustodiedGeneration.
func resolveSavedInput(path string) (inspectArtifactLoad, error) {
	input, err := os.ReadFile(path)
	if err != nil {
		return inspectArtifactLoad{}, savedFailure("INPUT_UNAVAILABLE", "provide an existing readable saved selector or artifact", err)
	}
	var header map[string]json.RawMessage
	if err := json.Unmarshal(input, &header); err != nil {
		return inspectArtifactLoad{}, savedFailure("INVALID_SAVED_INPUT", "provide saved JSON evidence, not a command or source file", err)
	}
	if _, native := header["format"]; native {
		return inspectArtifactLoad{artifact: input}, nil
	}
	if _, legacy := header["schema_version"]; legacy {
		return inspectArtifactLoad{artifact: input}, nil
	}
	loaded, _, err := loadValidatedCustodiedGeneration(path)
	if err != nil {
		return inspectArtifactLoad{}, savedFailure("CUSTODY_INVALID", "restore the exact selected artifact and receipt; do not relabel the input", err)
	}
	return inspectArtifactLoad{artifact: loaded.artifact, selectorGeneration: loaded.generation}, nil
}

func savedNativeFormat(raw []byte) (string, bool, error) {
	var header map[string]json.RawMessage
	if err := json.Unmarshal(raw, &header); err != nil {
		return "", false, err
	}
	field, present := header["format"]
	if !present {
		return "", false, nil
	}
	var format string
	err := json.Unmarshal(field, &format)
	return format, true, err
}

func validateSavedLegacy(loaded inspectArtifactLoad) error {
	_, native, err := savedNativeFormat(loaded.artifact)
	if err != nil {
		return err
	}
	if native {
		return savedFailure("UNSUPPORTED_VIEW", "saved native evidence: use inspect INPUT --json or render INPUT --format tree with user TOML artifact_store; omit legacy hydration/ancillary flags", nil)
	}
	var header struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(loaded.artifact, &header); err != nil {
		return err
	}
	version := ""
	switch header.SchemaVersion {
	case graph.SchemaVersionV3:
		version = "v3"
	case graph.SchemaVersionV5:
		version = "v5"
	default:
		return fmt.Errorf("inspection requires %s or %s", graph.SchemaVersionV3, graph.SchemaVersionV5)
	}
	if loaded.selectorGeneration != "" {
		version = "v3"
	} // Preserve the existing legacy generation boundary.
	_, err = schema.Validate(loaded.artifact, version)
	return err
}

func loadSavedResult(ctx context.Context, input, store string, observe func(graphprovenance.NativeObjectRole, sourceobject.Identity)) (out savedResult, err error) {
	if ctx == nil {
		return out, savedFailure("INVALID_CONTEXT", "saved-result admission requires a host context", nil)
	}
	if err = presentationDecision(ctx, "saved:input"); err != nil {
		return out, savedFailure("CANCELED", "saved-result delivery canceled", err)
	}
	loaded, err := resolveSavedInput(input)
	if err != nil {
		return out, err
	}
	format, native, err := savedNativeFormat(loaded.artifact)
	if err != nil {
		return out, savedFailure("INVALID_SAVED_INPUT", "native format must be a supported string", err)
	}
	if !native {
		if err := validateSavedLegacy(loaded); err != nil {
			return out, err
		}
		if store != "" {
			return out, savedFailure("UNSUPPORTED_VIEW", "a native evidence store argument is not applicable to legacy graph rendering/seed inspection", nil)
		}
		return savedResult{input: loaded}, ctx.Err()
	}
	if format != graphprovenance.NativeRecordFormat {
		return out, savedFailure("UNSUPPORTED_FORMAT", "saved inspection requires native-acquisition-record.v1; provide its saved parent, not a manifest or derived report", nil)
	}
	if store == "" {
		store, err = configuredArtifactStore("")
		if err != nil {
			return out, savedFailure("ARTIFACT_STORE_REQUIRED", "configure an existing absolute artifact_store in the normal user TOML; no provider is required", err)
		}
	}
	root, err := publication.OpenRoot(store)
	if err != nil {
		return out, savedFailure("ARTIFACT_STORE_INVALID", "configure an existing ordinary artifact directory containing the retained evidence", err)
	}
	defer func() {
		closeErr, contextErr := root.Close(), ctx.Err()
		if closeErr != nil || contextErr != nil {
			err = savedFailure("STORE_CLOSE_FAILED", "saved artifact directory could not be closed cleanly", errors.Join(err, closeErr, contextErr))
			out = savedResult{}
		}
	}()
	if err := root.ValidateObjectStore(); err != nil {
		return out, savedFailure("ARTIFACT_STORE_INVALID", "configure an existing ordinary artifact directory", err)
	}
	view, err := presentation.OpenTraceNative(ctx, root, loaded.artifact, observe)
	if err != nil {
		var parent *graphprovenance.NativeParentError
		var object *sourceobject.Error
		code, action := "NATIVE_ADMISSION_FAILED", "restore valid exact native evidence; no view was delivered"
		if errors.As(err, &parent) {
			code, action = "NATIVE_PARENT_UNAVAILABLE", "restore the exact native parent in the explicitly selected store"
		} else if errors.As(err, &object) {
			code, action = "NATIVE_EVIDENCE_UNAVAILABLE", "restore the exact required protocol/seed evidence in the selected store; source bodies are not required"
		}
		return out, savedFailure(code, action, err)
	}
	if err := presentationDecision(ctx, "saved:admitted"); err != nil {
		return out, savedFailure("CANCELED", "saved-result delivery canceled", err)
	}
	return savedResult{input: loaded, native: view}, nil
}

func writeSavedNative(ctx context.Context, view *presentation.NativeTraceView, format string, stdout io.Writer) error {
	var raw []byte
	switch format {
	case "auto", "tree":
		tree, err := view.Tree(ctx, presentation.TraceV5Options{})
		if err != nil {
			return savedFailure("NATIVE_VIEW_FAILED", "native tree could not be delivered", err)
		}
		raw = []byte(tree)
	case "json":
		var err error
		raw, err = view.JSON(ctx)
		if err != nil {
			return savedFailure("NATIVE_VIEW_FAILED", "native derived report could not be encoded", err)
		}
		raw = append(raw, '\n')
	default:
		return savedFailure("UNSUPPORTED_VIEW", "saved native evidence supports tree or json; JSON is a derived report, not the exact parent bytes", nil)
	}
	if err := writeCLIContext(ctx, stdout, raw); err != nil {
		return savedFailure("DELIVERY_FAILED", "saved-result output was not successfully delivered", err)
	}
	return nil
}
