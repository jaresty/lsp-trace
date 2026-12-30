package provider

import (
	"context"
	"errors"
	"path"
	"reflect"
	"unicode/utf8"

	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceobject"
)

func captureSelected(inv CaptureInvocation) map[string]censusacquisition.SourceFile {
	selected := map[string]censusacquisition.SourceFile{}
	for _, s := range inv.Sources {
		selected[s.File.URI] = s.File
	}
	return selected
}

// captureQueryAdmission substitutes capture's scope-relative pruning for the
// legacy returned-source component policy. All other shared admission checks
// remain in force; the invocation's original policy is never modified.
func captureQueryAdmission(scope Scope, selected map[string]censusacquisition.SourceFile, uri string) (censusacquisition.SourceFile, error) {
	shared := scope
	shared.PrunedDirectories = nil
	file, err := queryAdmission(shared, selected, "execution", uri)
	if err != nil {
		return file, err
	}
	if _, ok := selected[uri]; ok {
		return file, nil // selected enumeration already passed captureScope
	}
	// A pruned, explicitly selected file must not re-enter as support through a
	// broader exploration root. During a directory walk, a same-named regular
	// file is not itself a pruned directory.
	for _, root := range scope.Roots {
		if root == file.Path && capturePruned(scope.PrunedDirectories, root) {
			return censusacquisition.SourceFile{}, errors.New("PATH_PRUNED")
		}
	}
	// Use the existing capture root/directory semantics for the reached file,
	// including explicitly named exploration files and a pruned dot root.
	scope.Roots = scope.ExplorationRoots
	if err := captureScope(CaptureInvocation{Scope: scope, Files: []censusacquisition.SourceFile{file}}); err != nil {
		return censusacquisition.SourceFile{}, errors.New("PATH_PRUNED")
	}
	return file, nil
}

func (s *CaptureSession) captureResolve(ctx context.Context, client *lsp.Client) captureAnchorResolver {
	selected := captureSelected(s.invocation)
	known := map[string]CaptureSource{}
	for _, src := range s.invocation.Sources {
		known[src.File.URI] = src
	}
	return func(origin *CaptureOrigin, uri string, pos lsp.Position) (src CaptureSource, why string, err error) {
		receipt := CaptureAnchor{Origin: origin, URI: uri, Position: pos}
		defer func() {
			receipt.Path = src.File.Path
			receipt.Reason = why
			s.state.Anchors = append(s.state.Anchors, receipt)
		}()
		if err = ctx.Err(); err != nil {
			why = "interrupted"
			return
		}
		file, e := captureQueryAdmission(s.invocation.Scope, selected, uri)
		if e != nil {
			why = e.Error()
			return
		}
		var ok bool
		src, ok = known[uri]
		if !ok {
			src = CaptureSource{File: file}
			support := CaptureSupportSource{Origin: origin}
			repo := s.invocation.GitBefore.Repository
			if repo == nil {
				e = errors.New("capture: pinned repository unavailable")
			} else {
				_, e = capturegit.Check(ctx, *repo)
				if e == nil {
					var entries []capturegit.Entry
					entries, e = capturegit.Entries(ctx, *repo)
					found := false
					for _, entry := range entries {
						if entry.Path != path.Join(repo.Prefix, file.Path) {
							continue
						}
						found = true
						if entry.Mode != "100644" && entry.Mode != "100755" {
							e = errors.New("capture: unsupported support Git mode")
							break
						}
						if e = capturegit.SelectedPath(*repo, entry.Path); e != nil {
							break
						}
						var body []byte
						body, e = capturegit.Blob(ctx, *repo, entry)
						if e != nil {
							break
						}
						id := sourceobject.Identity{Digest: digest(body), ByteLength: uint64(len(body))}
						src.Object = &id
						src.Git = &capturegit.Source{Path: entry.Path, Mode: entry.Mode, Blob: entry.OID, Digest: id.Digest, ByteLength: id.ByteLength}
						s.bodies[file.Path] = body
						break
					}
					if e == nil && !found {
						e = errors.New("capture: support absent from pinned commit")
					}
				}
			}
			if e != nil {
				src.RetentionError = e.Error()
			} else if !utf8.Valid(s.bodies[file.Path]) {
				support.OpenError = "capture: support source invalid UTF-8"
			} else {
				support.OpenAttempted = true
				if e = client.DidOpen(file.URI, file.LanguageID, string(s.bodies[file.Path])); e != nil {
					support.OpenError = e.Error()
				}
			}
			support.Source = src
			s.state.SupportSources = append(s.state.SupportSources, support)
			known[uri] = src
			if support.OpenAttempted && support.OpenError != "" {
				why, err = "support-supply-failed", e
				return
			}
			if e != nil && captureStop(e) != "" {
				why = "interrupted"
				err = e
				return
			}
		}
		if src.Object == nil {
			why = "source-not-retained"
			return
		}
		for _, support := range s.state.SupportSources {
			if support.Source.File.URI == uri && (!support.OpenAttempted || support.OpenError != "") {
				why = "source-not-supplied"
				return
			}
		}
		if !capturePosition(s.bodies[src.File.Path], pos) {
			why = "invalid-source-position"
		} else if !captureOriginRangesValid(origin, s.state.Attempts, s.bodies[src.File.Path]) {
			why = "invalid-source-range"
		}
		return
	}
}

// Replay does not claim to authenticate a provider or re-read source text.
// Coordinate receipts have the same qualification as explicit seed checks;
// source-bearing reader requests independently resolve and validate Git bytes.
func captureReplayResolver(inv CaptureInvocation, state CaptureState, index *int) captureAnchorResolver {
	selected := captureSelected(inv)
	known := map[string]CaptureSource{}
	for _, src := range inv.Sources {
		known[src.File.URI] = src
	}
	supportIndex := 0
	return func(origin *CaptureOrigin, uri string, pos lsp.Position) (CaptureSource, string, error) {
		fail := func() (CaptureSource, string, error) {
			return CaptureSource{}, "", errors.New("capture: recursive source admission correspondence")
		}
		if *index >= len(state.Anchors) {
			return fail()
		}
		got := state.Anchors[*index]
		*index++
		if !captureSameJSON(origin, got.Origin) || got.URI != uri || got.Position != pos {
			return fail()
		}
		if got.Reason == "interrupted" {
			if *index != len(state.Anchors) || state.ContextStop == "" || state.Phase != "querying" || state.ContextBoundary != nil {
				return fail()
			}
			return CaptureSource{}, "interrupted", errCaptureFatal
		}
		file, e := captureQueryAdmission(inv.Scope, selected, uri)
		if e != nil {
			if got.Path != "" || got.Reason != e.Error() {
				return fail()
			}
			return CaptureSource{}, got.Reason, nil
		}
		src, ok := known[uri]
		if !ok {
			if supportIndex >= len(state.SupportSources) {
				return fail()
			}
			support := state.SupportSources[supportIndex]
			supportIndex++
			if !reflect.DeepEqual(support.Source.File, file) || !captureSameJSON(support.Origin, origin) {
				return fail()
			}
			src = support.Source
			known[uri] = src
		}
		if got.Path != src.File.Path {
			return fail()
		}
		if got.Reason == "support-supply-failed" {
			if *index != len(state.Anchors) || state.Phase != "querying" || state.Failure == "" || state.ContextBoundary != nil {
				return fail()
			}
			for _, support := range state.SupportSources {
				if support.Source.File.URI == uri && support.OpenAttempted && support.OpenError != "" {
					return src, got.Reason, errCaptureFatal
				}
			}
			return fail()
		}
		expected := ""
		if src.Object == nil {
			expected = "source-not-retained"
		} else {
			for _, support := range state.SupportSources {
				if support.Source.File.URI == uri && (!support.OpenAttempted || support.OpenError != "") {
					expected = "source-not-supplied"
				}
			}
		}
		if expected == "" && (got.Reason == "invalid-source-position" || origin != nil && got.Reason == "invalid-source-range") {
			expected = got.Reason
		}
		if got.Reason != expected {
			return fail()
		}
		return src, expected, nil
	}
}

func captureValidateSupport(inv CaptureInvocation, state CaptureState) error {
	seen := map[string]bool{}
	for _, src := range inv.Sources {
		seen[src.File.URI] = true
	}
	selected := captureSelected(inv)
	for _, support := range state.SupportSources {
		src := support.Source
		file, e := captureQueryAdmission(inv.Scope, selected, src.File.URI)
		if e != nil || seen[src.File.URI] || !reflect.DeepEqual(file, src.File) || support.Origin == nil || len(src.PositionChecks) != 0 {
			return errors.New("capture: invalid support authority")
		}
		seen[src.File.URI] = true
		if (src.Git == nil) != (src.Object == nil) || (src.Object == nil) != (src.RetentionError != "") {
			return errors.New("capture: support source identity unavailable")
		}
		if src.Git != nil {
			repo := inv.GitBefore.Repository
			if repo == nil {
				return errors.New("capture: support repository unavailable")
			}
			if e := capturegit.ValidateSource(*repo, *src.Git); e != nil {
				return e
			}
			if src.Git.Path != path.Join(repo.Prefix, src.File.Path) || src.Git.Digest != src.Object.Digest || src.Git.ByteLength != src.Object.ByteLength {
				return errors.New("capture: support Git identity mismatch")
			}
		}
		if support.OpenAttempted && src.Object == nil || !support.OpenAttempted && src.Object != nil && support.OpenError == "" {
			return errors.New("capture: support supply correspondence")
		}
		used := false
		for _, a := range state.Anchors {
			if a.URI == src.File.URI && captureSameJSON(a.Origin, support.Origin) {
				used = true
				break
			}
		}
		if !used {
			return errors.New("capture: unused support source")
		}
	}
	return nil
}
