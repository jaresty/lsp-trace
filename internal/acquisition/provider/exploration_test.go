package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/scopejob"
)

// Decode the public scope contract so the pre-implementation baseline compiles
// and fails on missing behavior, rather than on a missing Go field.
func explorationScope(t *testing.T, s *Scope, roots []string) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(returnedJSON(t, s), &fields); err != nil {
		t.Fatal(err)
	}
	fields["ExplorationRoots"] = returnedJSON(t, roots)
	if err := json.Unmarshal(returnedJSON(t, fields), s); err != nil {
		t.Fatal(err)
	}
}

func TestExplorationQueriesInternalOnly(t *testing.T) {
	r, wire, paths := returnedFixture(t, func(s *Scope) { explorationScope(t, s, []string{"."}); s.DownDepth = 2 })
	internal, external := fileuri.FromPath(paths[1]), fileuri.FromPath(paths[2])
	queried := false
	for _, m := range wire {
		var p struct {
			TextDocument struct{ URI string }
			Item         *struct{ URI string }
		}
		_ = json.Unmarshal(m.Params, &p)
		uri := p.TextDocument.URI
		if p.Item != nil {
			uri = p.Item.URI
		}
		if uri == external {
			t.Fatalf("external dependency received traffic: %s", m.Method)
		}
		if uri == internal && m.Method == "callHierarchy/outgoingCalls" {
			queried = true
		}
	}
	if !queried {
		t.Fatal("authorized internal dependency was not queried")
	}
	if len(r.Files) != 1 || len(r.Discovery.Targets) != 1 {
		t.Fatal("exploration widened discovery")
	}
	for _, s := range r.Sources {
		if s.URI == internal && s.Kind != returnedSourceKind {
			t.Fatal("explored source promoted to selected")
		}
	}
	expectedPath, err := fileuri.RetainedURIPath(internal)
	if err != nil {
		t.Fatal(err)
	}
	supplied := false
	for _, ob := range r.Observations {
		if ob.Method == "source/prepareDocument" && ob.Error == "" {
			var s Source
			if err := json.Unmarshal(ob.Result, &s); err != nil {
				t.Fatal(err)
			}
			if s.URI == internal {
				supplied = s.Kind == returnedSourceKind && s.Path == expectedPath
			}
		}
	}
	if !supplied {
		t.Fatal("explored dependency lacks distinct before-query supply")
	}
	retained, objects := retainedReturned(t, r)
	for _, name := range paths {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ValidateRetained(retained, objects); err != nil {
		t.Fatalf("offline exploration replay: %v", err)
	}
}

func TestExplorationAdmissionGuards(t *testing.T) {
	workspace := returnedTempDir(t)
	policy, err := scopejob.FreezeLanguagePolicy([]string{"go"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := Scope{Workspace: workspace, Roots: []string{"cmd"}, ExplorationRoots: []string{"cmd", "internal"}, LanguagePolicy: policy, PrunedDirectories: []string{"vendor"}, Filters: censusacquisition.Filters{Excludes: []string{"internal/private.go"}}}
	selected := map[string]censusacquisition.SourceFile{}
	for _, tt := range []struct{ name, phase, reason string }{
		{"internal/ok.go", "execution", ""},
		{"internal/ok.go", "discovery", "OUTSIDE_SOURCE_SCOPE"},
		{"internality/escape.go", "execution", "OUTSIDE_SOURCE_SCOPE"},
		{"internal/private.go", "execution", "PATH_EXCLUDED"},
		{"internal/vendor/lib.go", "execution", "PATH_PRUNED"},
		{"internal/no.py", "execution", "LANGUAGE_EXCLUDED"},
	} {
		t.Run(tt.name+tt.phase, func(t *testing.T) {
			f, err := queryAdmission(s, selected, tt.phase, fileuri.FromPath(filepath.Join(workspace, tt.name)))
			if tt.reason == "" {
				if err != nil || f.Path != tt.name || f.LanguageID != "go" {
					t.Fatalf("authorized metadata: %+v %v", f, err)
				}
				return
			}
			if err == nil || err.Error() != tt.reason {
				t.Fatalf("policy refusal = %v; want %s", err, tt.reason)
			}
		})
	}
	clone := cloneScope(s)
	s.ExplorationRoots[0] = "changed"
	if clone.ExplorationRoots[0] != "cmd" {
		t.Fatal("exploration scope slice aliases caller")
	}
}

func TestExplorationSupplyCustody(t *testing.T) {
	for _, change := range []string{"none", "changed", "symlink", "metadata"} {
		t.Run(change, func(t *testing.T) {
			root := returnedTempDir(t)
			name := filepath.Join(root, "dependency.go")
			body := []byte("func g() {}\n")
			if err := os.WriteFile(name, body, 0600); err != nil {
				t.Fatal(err)
			}
			uri := fileuri.FromPath(name)
			prior := Source{Kind: returnedSourceKind, Path: name, URI: uri, LanguageID: "go", Digest: digest(body), Content: body}
			client, finish := returnedClient(t, nil)
			e := Evidence{Scope: Scope{Workspace: root, Roots: []string{"selected.go"}, ExplorationRoots: []string{"."}}, Sources: []Source{prior}}
			o := owner{client: client, out: &e, files: map[string]censusacquisition.SourceFile{}, sources: map[string]Source{uri: prior}}
			f := censusacquisition.SourceFile{URI: uri, Path: "dependency.go", LanguageID: "go"}
			switch change {
			case "changed":
				if err := os.WriteFile(name, []byte("func h() {}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				target := filepath.Join(root, "target.go")
				if err := os.WriteFile(target, body, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(name); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, name); err != nil {
					t.Fatal(err)
				}
			case "metadata":
				f.Path = "selected.go"
			}
			err := o.Supply(context.Background(), f)
			wire := finish()
			if change == "none" {
				if err != nil || !reflect.DeepEqual(o.sources[uri], prior) || !reflect.DeepEqual(e.Sources, []Source{prior}) || !o.opened[uri] {
					t.Fatalf("returned supply custody changed: %v", err)
				}
			} else {
				if err == nil {
					t.Fatal("unsafe dependency supplied")
				}
				if change == "changed" && err.Error() != "SOURCE_CHANGED" {
					t.Fatalf("source-change diagnostic lost: %v", err)
				}
				for _, m := range wire {
					if m.Method == "textDocument/didOpen" {
						t.Fatal("refused dependency opened")
					}
				}
			}
		})
	}
}

func TestExplorationRetainedPolicyIntegrity(t *testing.T) {
	r, _, _ := returnedFixture(t, func(s *Scope) { s.ExplorationRoots = []string{"."}; s.DownDepth = 2 })
	for _, failure := range []string{"", "controlled partial diagnostic"} {
		t.Run("partial="+failure, func(t *testing.T) {
			valid := returnedClone(t, r)
			valid.Failure = failure
			if err := valid.Validate(); err != nil {
				t.Fatal(err)
			}
			retained, objects := retainedReturned(t, valid)
			if _, err := ValidateRetained(retained, objects); err != nil {
				t.Fatal(err)
			}
			detached := returnedClone(t, valid)
			detached.Scope.ExplorationRoots[0] = "changed"
			if valid.Scope.ExplorationRoots[0] != "." {
				t.Fatal("record scope aliases clone")
			}
			if err := detached.Validate(); err == nil {
				t.Fatal("scope/input tampering accepted")
			}
			removed := returnedClone(t, valid)
			removed.Scope.ExplorationRoots = nil
			removed.Inputs.Scope = returnedJSON(t, removed.Scope)
			if err := removed.Validate(); err == nil || !strings.Contains(err.Error(), "outside source policy") {
				t.Fatalf("execution success outside narrowed policy admitted: %v", err)
			}
			changed := returnedClone(t, valid)
			for i := range changed.Observations {
				if changed.Observations[i].Method == "source/prepareDocument" && changed.Observations[i].Error == "" {
					var s Source
					_ = json.Unmarshal(changed.Observations[i].Result, &s)
					if s.Kind == returnedSourceKind {
						changed.Observations[i].Phase = "discovery"
						break
					}
				}
			}
			if err := changed.Validate(); err == nil {
				t.Fatal("explored execution promoted to discovery")
			}
		})
	}
}

func TestExplorationLiveRefusals(t *testing.T) {
	for _, kind := range []string{"language", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := returnedTempDir(t)
			selected := filepath.Join(root, "selected.go")
			dependency := filepath.Join(root, "dependency.go")
			if kind == "language" {
				dependency = filepath.Join(root, "dependency.py")
			}
			for _, name := range []string{selected, dependency} {
				if err := os.WriteFile(name, []byte("func f() {}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "symlink" {
				if err := os.Remove(dependency); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(selected, dependency); err != nil {
					t.Fatal(err)
				}
			}
			policy, err := scopejob.FreezeLanguagePolicy([]string{"go"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			uri := fileuri.FromPath(dependency)
			client, finish := returnedClient(t, []lsp.CallHierarchyItem{returnedItem(uri)})
			e, err := Acquire(context.Background(), client, Scope{Workspace: root, Roots: []string{"selected.go"}, ExplorationRoots: []string{"."}, LanguagePolicy: policy, DownDepth: 2, Context: ac.AcquisitionContext{ID: "guard", SessionID: "guard", Generation: 1, PositionEncoding: "utf-16"}})
			if err != nil {
				t.Fatal(err)
			}
			wire := finish()
			for _, m := range wire {
				if strings.Contains(string(m.Params), uri) {
					t.Fatalf("refused dependency received provider traffic: %s", m.Method)
				}
			}
			found := false
			for _, ob := range e.Observations {
				if ob.Phase == "execution" && strings.Contains(string(ob.Params), uri) && ob.Error != "" {
					found = true
					if ob.ErrorCode != nil {
						t.Fatal("local policy refusal misreported as provider response")
					}
				}
			}
			if !found {
				t.Fatal("missing explicit local execution refusal diagnostic")
			}
			r, err := e.Record()
			if err != nil {
				t.Fatal(err)
			}
			retained, objects := retainedReturned(t, r)
			if _, err := ValidateRetained(retained, objects); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestExplorationRootPreflight(t *testing.T) {
	for _, roots := range [][]string{{"../escape"}, {"/absolute"}, {"./internal"}, {"internal/../other"}, {""}, {"elsewhere"}} {
		t.Run(string(returnedJSON(t, roots)), func(t *testing.T) {
			client, finish := returnedClient(t, nil)
			s := Scope{Workspace: returnedTempDir(t), Roots: []string{"."}, Context: ac.AcquisitionContext{ID: "test", SessionID: "test", Generation: 1, PositionEncoding: "utf-16"}}
			explorationScope(t, &s, roots)
			if err := os.WriteFile(filepath.Join(s.Workspace, "selected.go"), []byte("func f() {}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			e, err := Acquire(context.Background(), client, s)
			finish()
			if err == nil || len(e.Files) != 0 || len(e.Observations) != 0 {
				t.Fatal("invalid exploration policy passed preflight")
			}
			if err.Error() != "INVALID_EXPLORATION_POLICY" {
				t.Fatalf("invalid exploration policy not identified: %v", err)
			}
			r, recordErr := e.Record()
			if recordErr != nil || r.Failure != "INVALID_EXPLORATION_POLICY" {
				t.Fatalf("preflight diagnostic lost: %v", recordErr)
			}
			if err := r.Validate(); err != nil {
				t.Fatal(err)
			}
			retained, objects := retainedReturned(t, r)
			if _, err := ValidateRetained(retained, objects); err != nil {
				t.Fatal(err)
			}
		})
	}
}
