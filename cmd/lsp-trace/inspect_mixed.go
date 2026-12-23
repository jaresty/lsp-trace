package main

import (
	"context"
	"errors"
	"io"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedinspection"
	"lsp-trace/internal/retainedoperation"
	"lsp-trace/internal/schema"
	"lsp-trace/internal/sourceobject"
	"os"
)

func runMixedReferenceProjection(input string, o *hydratedOptions, jsonOutput bool, stdout io.Writer, fail func(error) int) int {
	ctx, cancel := signalContext()
	defer cancel()
	return runMixedReferenceProjectionContext(ctx, input, o, jsonOutput, stdout, fail)
}

func runMixedReferenceProjectionContext(ctx context.Context, input string, o *hydratedOptions, jsonOutput bool, stdout io.Writer, fail func(error) int) int {
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if !jsonOutput || o.retainedProjectionV2 || o.artifactStore == "" || o.publicationRoot != "" || o.privateRoot != "" || o.enablePrivatePaths || len(o.sidecars) != 0 {
		return fail(errors.New("mixed reference projection requires --hydrated --json --artifact-store; legacy ingress modes are incompatible"))
	}
	for _, set := range []bool{len(o.request.NodeIDs) != 0, len(o.request.RelationIDs) != 0, len(o.request.SiblingRelationIDs) != 0, len(o.request.SidecarRecordIDs) != 0, o.request.IncludeBodies, o.request.WholeFile, o.request.EndpointContext, o.request.Page, o.request.Cursor != "", o.request.PositionEncoding != ""} {
		if set {
			return fail(errors.New("mixed projection selection and limits belong in the V4 request"))
		}
	}
	info, err := os.Lstat(input)
	if err != nil {
		return fail(err)
	}
	if !info.Mode().IsRegular() {
		return fail(errors.New("request must be a regular nonsymlink file"))
	}
	raw, err := os.ReadFile(input)
	if err != nil {
		return fail(err)
	}
	if _, err = retainedinspection.DecodeMixed(raw); err != nil {
		return fail(err)
	}
	root, err := publication.OpenRoot(o.artifactStore)
	if err != nil {
		return fail(err)
	}
	defer root.Close()
	lookup, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return fail(err)
	}
	result, failure := retainedoperation.NewInspectHydratedHandlerWithMixed(nil, lookup)(ctx, operation.Request{Name: operation.InspectHydrated, Input: raw, ArtifactStore: root})
	if failure != nil {
		return fail(failure)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	if o.mixedOutput != "" {
		if err = publishValidatedBundleContext(ctx, o.mixedOutput, result.Artifact, func(raw []byte) error {
			_, e := schema.ValidateFor(raw, schema.FamilyMixedSourceProjection, "v1")
			return e
		}); err != nil {
			return fail(err)
		}
		if err = ctx.Err(); err != nil {
			return fail(err)
		}
	} else {
		// Final delivery decision; cancellation cannot preempt the following Write.
		if err = ctx.Err(); err != nil {
			return fail(err)
		}
		if _, err = stdout.Write(result.Artifact); err != nil {
			return fail(err)
		}
	}
	return 0
}
