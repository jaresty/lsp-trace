package provider

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"reflect"
	"strings"

	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/source"
)

func captureTree(ctx context.Context, inv CaptureInvocation) ([]censusacquisition.SourceFile, map[string]capturegit.Entry, error) {
	repo := inv.GitBefore.Repository
	entries, e := capturegit.Entries(ctx, *repo)
	if e != nil {
		return nil, nil, e
	}
	var files []censusacquisition.SourceFile
	byPath := map[string]capturegit.Entry{}
	for _, entry := range entries {
		rel := entry.Path
		if repo.Prefix != "." {
			if !strings.HasPrefix(rel, repo.Prefix+"/") {
				continue
			}
			rel = strings.TrimPrefix(rel, repo.Prefix+"/")
		}
		for _, root := range inv.Scope.Roots {
			if (root == rel || strings.HasPrefix(root, rel+"/")) && (entry.Mode != "100644" && entry.Mode != "100755") {
				return nil, nil, fmt.Errorf("capture: selected unsupported Git mode %s at %s", entry.Mode, rel)
			}
		}
		f := censusacquisition.SourceFile{Path: rel, URI: fileuri.FromPath(filepath.Join(inv.Scope.Workspace, filepath.FromSlash(rel))), LanguageID: source.LanguageID(rel)}
		candidate := inv
		candidate.Files = []censusacquisition.SourceFile{f}
		if captureScope(candidate) != nil {
			continue
		}
		// Unsupported tree entries are never traversed. Explicit roots above refuse.
		if entry.Mode != "100644" && entry.Mode != "100755" {
			continue
		}
		files = append(files, f)
		byPath[rel] = entry
	}
	return files, byPath, nil
}
func (s *CaptureSession) finishGit(err error) error {
	if s.invocation.GitBefore.Status == "clean" && s.invocation.GitBefore.Repository != nil {
		post, e := capturegit.Check(s.context, *s.invocation.GitBefore.Repository)
		s.state.GitAfter = post
		err = errors.Join(err, e)
	} else {
		s.state.GitAfter = capturegit.Observation{Status: "not-run", Diagnostic: "pre-admission did not pass"}
	}
	return err
}
func captureGitObservation(o capturegit.Observation) error {
	if o.Repository != nil {
		if e := capturegit.ValidateRepository(*o.Repository); e != nil {
			return e
		}
	}
	switch o.Status {
	case "clean":
		if o.Repository == nil || o.Diagnostic != "" || !o.MaskingClear || !o.TrackedChecked || len(o.TrackedStatus) != 0 {
			return errors.New("capture: contradictory clean Git observation")
		}
	case "failed", "unavailable", "not-run":
		if o.Diagnostic == "" {
			return errors.New("capture: failed Git observation without diagnostic")
		}
	default:
		return errors.New("capture: invalid Git observation status")
	}
	return nil
}

// captureGitInvocation checks only retained pre-admission facts. Both prepared
// admission and terminal replay use these rules without reobserving Git.
func captureGitInvocation(inv CaptureInvocation) error {
	if e := captureGitObservation(inv.GitBefore); e != nil {
		return e
	}
	before := inv.GitBefore
	if before.Status != "clean" && (inv.Refusal == "" || len(inv.Sources) != 0 || len(inv.Files) != 0) {
		return errors.New("capture: failed Git admission dispatched")
	}
	if before.Repository != nil && before.Repository.RequestedWorkspace != filepath.Clean(inv.Scope.Workspace) {
		return errors.New("capture: Git workspace binding")
	}
	for _, src := range inv.Sources {
		if (src.Git == nil) != (src.Object == nil) {
			return errors.New("capture: missing Git source binding")
		}
		if src.Git != nil {
			if before.Repository == nil {
				return errors.New("capture: missing repository")
			}
			if e := capturegit.ValidateSource(*before.Repository, *src.Git); e != nil {
				return e
			}
			if src.Git.Path != path.Join(before.Repository.Prefix, src.File.Path) || src.Git.Digest != src.Object.Digest || src.Git.ByteLength != src.Object.ByteLength {
				return errors.New("capture: changed Git source identity")
			}
		}
	}
	return nil
}

func captureGitCorrespondence(inv CaptureInvocation, state CaptureState) error {
	if e := captureGitInvocation(inv); e != nil {
		return e
	}
	if e := captureGitObservation(state.GitAfter); e != nil {
		return e
	}
	before := inv.GitBefore
	if before.Status != "clean" && state.GitAfter.Status != "not-run" {
		return errors.New("capture: failed Git admission dispatched")
	}
	if state.GitAfter.Status == "clean" && (before.Status != "clean" || !reflect.DeepEqual(before.Repository, state.GitAfter.Repository)) {
		return errors.New("capture: changed postcheck repository")
	}
	if state.GitAfter.Status != "clean" && state.Failure == "" {
		return errors.New("capture: Git postcheck failure reported success")
	}
	return nil
}
