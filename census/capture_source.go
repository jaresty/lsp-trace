package census

import (
	"context"
	"errors"
	"unicode/utf8"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/sourceposition"
)

type CaptureSourceRequest struct {
	Path     string
	Encoding string
	Range    sourceposition.Range
}
type CaptureSourceRange struct {
	Path              string
	Encoding          string
	Range             sourceposition.Range
	StartByte         int
	EndByte           int
	ByteLength        uint64
	Text              string
	Repository        capturegit.Repository
	Source            capturegit.Source
	CaptureStatus     string
	Qualification     string
	ConsumerReadiness string
}

// ReadCaptureSource checks all global originals, then resolves exactly the selected
// committed blob. Inspection never inherits this function's source-read authority.
func ReadCaptureSource(ctx context.Context, manifest string, d Dependencies, request CaptureSourceRequest) (CaptureSourceRange, error) {
	out := CaptureSourceRange{Path: request.Path, Encoding: request.Encoding, Range: request.Range, Qualification: CaptureQualification, ConsumerReadiness: "NOT_EVALUATED / NOT_ADMITTED"}
	if !fileuri.RetainedRelativePath(request.Path) || !sourceposition.Supported(request.Encoding) {
		return out, errors.New("capture source: explicit canonical path and supported encoding required")
	}
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		return out, err
	}
	return readCaptureSourceView(ctx, view, request)
}

// readCaptureSourceView consumes the caller's freshly verified inspection. It is
// internal so reading can bind source and capture identity without inspecting twice.
func readCaptureSourceView(ctx context.Context, view CaptureInspection, request CaptureSourceRequest) (CaptureSourceRange, error) {
	return readCaptureSourceScopeView(ctx, view, request, false)
}
func readCaptureAdmittedSourceView(ctx context.Context, view CaptureInspection, request CaptureSourceRequest, scopes ...*capturegit.ReadScope) (CaptureSourceRange, error) {
	return readCaptureSourceScopeView(ctx, view, request, true, scopes...)
}

// Only explicit internal-use bridges supply a scope. No context value is read.
func captureReadScope(scopes []*capturegit.ReadScope) *capturegit.ReadScope {
	if len(scopes) > 1 {
		panic("census: ambiguous inventory read scope")
	}
	if len(scopes) == 1 {
		return scopes[0]
	}
	return nil
}
func readCaptureSourceScopeView(ctx context.Context, view CaptureInspection, request CaptureSourceRequest, support bool, scopes ...*capturegit.ReadScope) (CaptureSourceRange, error) {
	out := CaptureSourceRange{Path: request.Path, Encoding: request.Encoding, Range: request.Range, Qualification: CaptureQualification, ConsumerReadiness: "NOT_EVALUATED / NOT_ADMITTED"}
	if view.Invocation == nil || view.State == nil || view.Invocation.GitBefore.Status != "clean" || view.State.GitAfter.Status != "clean" || view.Invocation.GitBefore.Repository == nil {
		return out, errors.New("capture source: Git admission/postcheck unavailable or failed")
	}
	out.CaptureStatus = view.Manifest.Status
	out.Repository = *view.Invocation.GitBefore.Repository
	sources := view.Invocation.Sources
	if support {
		sources = provider.CaptureSources(*view.Invocation, *view.State)
	}
	for _, src := range sources {
		if src.File.Path != request.Path {
			continue
		}
		if src.Git == nil {
			return out, errors.New("capture source: source identity unavailable")
		}
		out.Source = *src.Git
		scope := captureReadScope(scopes)
		// Membership above is deliberately checked on hits as well as misses.
		raw, e := scope.Resolve(ctx, out.Repository, out.Source)
		if e != nil {
			return out, e
		}
		if !utf8.Valid(raw) {
			return out, sourceposition.ErrInvalidUTF8
		}
		start, end, e := sourceposition.Offsets(raw, request.Encoding, request.Range)
		if e != nil {
			return out, e
		}
		out.StartByte, out.EndByte = start, end
		out.ByteLength = uint64(end - start)
		out.Text = string(raw[start:end])
		if err := scope.Err(); err != nil {
			return CaptureSourceRange{}, err
		}
		return out, ctx.Err()
	}
	return out, errors.New("capture source: path is not selected")
}
