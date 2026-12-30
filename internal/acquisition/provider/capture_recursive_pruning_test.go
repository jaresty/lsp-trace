package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/fileuri"
)

// These are capture's scope-relative directory prunes, not legacy component names.
func TestCaptureRecursivePruning(t *testing.T) {
	for _, tc := range []struct {
		name, prune, target, roots string
		allowed, selected          bool
	}{
		{"multi-component", "generated/nested", "generated/nested/y.go", "seed", false, false},
		{"nearby-prefix", "generated/nested", "generated/nested-near/y.go", "seed", true, false},
		{"single-component-root", "generated", "generated/y.go", "seed", false, false},
		{"pruned-dot-exploration-root", ".", "other/y.go", "seed", false, false},
		{"nested-component-nonmatch", "generated", "other/generated/y.go", "seed", true, false},
		{"file-not-directory", "generated/y.go", "generated/y.go", "seed", true, false},
		{"explicit-pruned-selected-file", "generated/y.go", "generated/y.go", "explicit", false, false},
		{"explicit-pruned-exploration-file", "generated/y.go", "generated/y.go", "exploration", false, false},
		{"ordinary-selected-nested", "generated", "other/generated/y.go", "directory", true, true},
		{"ordinary-selected-file-not-directory", "generated/y.go", "generated/y.go", "directory", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scope, plan, body := captureFixture(t)
			scope.Roots = []string{"x.go"}
			scope.PrunedDirectories = []string{tc.prune}
			plan.DownDepth, plan.UpDepth = 2, 0
			plan.ExplorationRoots = []string{"."}
			if tc.roots == "explicit" {
				scope.Roots = append(scope.Roots, tc.target)
			}
			if tc.roots == "exploration" {
				plan.ExplorationRoots = []string{"x.go", tc.target}
			}
			if tc.selected {
				scope.Roots, plan.ExplorationRoots = []string{"."}, nil
			}
			q := &plan.Queries[0]
			q.References, q.Prepare, q.Incoming, q.Outgoing = false, false, false, false
			q.IncludeDeclaration = nil
			targetPath := filepath.Join(scope.Workspace, tc.target)
			if err := os.MkdirAll(filepath.Dir(targetPath), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(targetPath, body, 0600); err != nil {
				t.Fatal(err)
			}
			captureCommitFixture(t, scope.Workspace)
			target := fileuri.FromPath(targetPath)
			seed := fileuri.FromPath(filepath.Join(scope.Workspace, "x.go"))
			result := "[" + recursiveLocation(target, 2) + "]"
			fake := func() *captureFake {
				return &captureFake{caps: `{"definitionProvider":true}`, resultFor: func(method string, params json.RawMessage) string {
					if method == "textDocument/definition" && strings.Contains(string(params), seed) {
						return result
					}
					return "[]"
				}}
			}
			f := fake()
			inv, state := runCaptureFixture(t, scope, plan, f)
			if !reflect.DeepEqual(inv.Scope.PrunedDirectories, scope.PrunedDirectories) {
				t.Fatal("P1 original invocation pruning policy changed")
			}
			selected := false
			for _, src := range inv.Sources {
				selected = selected || src.File.URI == target
			}
			if selected != tc.selected {
				t.Errorf("P1 ordinary selected admission=%v want=%v", selected, tc.selected)
			}
			support := 0
			for _, src := range state.SupportSources {
				if src.Source.File.URI == target {
					support++
				}
			}
			wantSupport := 0
			if tc.allowed && !tc.selected {
				wantSupport = 1
			}
			if support != wantSupport {
				t.Errorf("P1 support retention=%d want=%d", support, wantSupport)
			}
			observed, anchored, queried := false, false, false
			for _, attempt := range state.Attempts {
				if attempt.Method == "textDocument/definition" {
					observed = observed || attempt.Path == "x.go" && string(attempt.Result) == result
					queried = queried || attempt.Path == tc.target && attempt.Attempted
				}
			}
			for _, anchor := range state.Anchors {
				if anchor.URI != target {
					continue
				}
				reason := ""
				if !tc.allowed {
					reason = "PATH_PRUNED"
				}
				anchored = anchored || anchor.Origin != nil && anchor.Reason == reason
			}
			if !observed || !anchored {
				t.Errorf("P1 observed result=%v policy-qualified anchor=%v", observed, anchored)
			}
			supplied, dispatched := false, false
			f.mu.Lock()
			for i, method := range f.methods {
				if !strings.Contains(string(f.params[i]), target) {
					continue
				}
				supplied = supplied || method == "textDocument/didOpen"
				dispatched = dispatched || method == "textDocument/definition"
			}
			f.mu.Unlock()
			if supplied != tc.allowed || queried != tc.allowed || dispatched != tc.allowed {
				t.Errorf("P1 supplied=%v queried=%v wire-dispatched=%v want=%v", supplied, queried, dispatched, tc.allowed)
			}
			// A producer trace acquired without pruning must not replay under a pruning
			// policy that forbids that same retained/supplied/queried support source.
			if tc.name == "multi-component" {
				unpruned := scope
				unpruned.PrunedDirectories = nil
				forged, trace := runCaptureFixture(t, unpruned, plan, fake())
				forged.Scope.PrunedDirectories = scope.PrunedDirectories
				if repairReplay(forged, trace) == nil {
					t.Error("P1 replay accepted pruned support custody and dispatch")
				}
			}
		})
	}
}
