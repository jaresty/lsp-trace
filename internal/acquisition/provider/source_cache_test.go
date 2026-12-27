package provider

import (
	"context"
	"encoding/json"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
	"os"
	"path/filepath"
	"testing"
)

func TestReturnedCacheSelectedSupply(t *testing.T) {
	for _, mode := range []string{"unchanged", "changed", "outside", "descriptor"} {
		t.Run(mode, func(t *testing.T) {
			workspace := returnedTempDir(t)
			name := filepath.Join(workspace, "later.go")
			if err := os.WriteFile(name, []byte("func f() {}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			uri := fileuri.FromPath(name)
			file := censusacquisition.SourceFile{Path: "later.go", URI: uri, LanguageID: "go"}
			client, finish := returnedClient(t, nil)
			e := Evidence{BindingVersion: ResultSourceVersion, Scope: Scope{Workspace: workspace, Context: ac.AcquisitionContext{PositionEncoding: "utf-16"}}}
			o := owner{client: client, out: &e, files: map[string]censusacquisition.SourceFile{uri: file}, sources: map[string]Source{}}
			items := []lsp.CallHierarchyItem{returnedItem(uri)}
			receipts := o.captureReturned(context.Background(), Observation{ID: "earlier", Method: "textDocument/prepareCallHierarchy"}, ac.OperationValue{Prepared: &items})
			if len(receipts) != 1 || receipts[0].Outcome != "CAPTURED" {
				t.Fatal(receipts)
			}
			original := returnedJSON(t, receipts)
			switch mode {
			case "changed":
				if err := os.WriteFile(name, []byte("func changed() {}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "outside":
				delete(o.files, uri)
			case "descriptor":
				file.LanguageID = "other"
			}
			err := o.Supply(context.Background(), file)
			if mode == "unchanged" && err != nil {
				t.Fatal(err)
			}
			if mode != "unchanged" && err == nil {
				t.Error("cached returned source bypassed selected eligibility/stability")
			}
			opened := false
			for _, m := range finish() {
				if m.Method == "textDocument/didOpen" {
					opened = true
				}
			}
			if mode == "unchanged" && !opened {
				t.Error("returned-body cache skipped selected-source DidOpen")
			}
			if mode != "unchanged" && opened {
				t.Error("refused selected supply opened document")
			}
			if string(returnedJSON(t, receipts)) != string(original) || receipts[0].Source.Kind != returnedSourceKind {
				t.Error("prior returned receipt rewritten")
			}
			if mode == "unchanged" && (o.sources[uri].Kind != "" || len(e.Sources) != 1) {
				t.Error("selected lifecycle not recorded separately from returned receipt")
			}
		})
	}
}

func TestReturnedCacheFullAcquireReplay(t *testing.T) {
	for _, cross := range []bool{false, true} {
		t.Run(map[bool]string{false: "self-return-control", true: "earlier-return-later-selected"}[cross], func(t *testing.T) {
			workspace := returnedTempDir(t)
			for _, name := range []string{"a.go", "z.go"} {
				if err := os.WriteFile(filepath.Join(workspace, name), []byte("func f() {}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			later := fileuri.FromPath(filepath.Join(workspace, "z.go"))
			prepare := func(uri string) []lsp.CallHierarchyItem {
				if cross && uri != later {
					return []lsp.CallHierarchyItem{returnedItem(later)}
				}
				span := lsp.Range{End: lsp.Position{Character: 10}}
				return []lsp.CallHierarchyItem{{Name: "f", Kind: 12, URI: uri, Range: span, SelectionRange: span}}
			}
			client, finish := returnedClient(t, []lsp.CallHierarchyItem{returnedItem(later)}, prepare)
			scope := Scope{Workspace: workspace, Roots: []string{"."}, DownDepth: 1, Context: ac.AcquisitionContext{ID: "controlled", SessionID: "controlled", Generation: 1, PositionEncoding: "utf-16"}}
			evidence, err := Acquire(context.Background(), client, scope)
			wire := finish()
			if err != nil {
				t.Errorf("Acquire failed: %v", err)
			}
			opened := map[string]bool{}
			for _, m := range wire {
				var p struct{ TextDocument lsp.TextDocumentIdentifier }
				_ = json.Unmarshal(m.Params, &p)
				if m.Method == "textDocument/didOpen" {
					opened[p.TextDocument.URI] = true
				}
				if m.Method == "textDocument/documentSymbol" && !opened[p.TextDocument.URI] {
					t.Error("Acquire queried selected file without DidOpen")
				}
			}
			if !opened[later] {
				t.Error("Acquire queried later selected file without DidOpen after earlier prepare returned it")
			}
			if err != nil {
				return
			}
			record, err := evidence.Record()
			if err != nil {
				t.Fatal(err)
			}
			if cross {
				found := false
				for _, ob := range record.Observations {
					if ob.Phase == "discovery" {
						for _, r := range ob.ReturnedSources {
							if r.Source != nil && r.Source.URI == later && r.Source.Kind == returnedSourceKind {
								found = true
							}
						}
					}
				}
				if !found {
					t.Fatal("earlier AFTER_RESULT descriptor lost")
				}
			}
			for _, failure := range []string{"", "controlled partial"} {
				r := returnedClone(t, record)
				r.Failure = failure
				if err := r.Validate(); err != nil {
					t.Fatalf("portable %q: %v", failure, err)
				}
				retained, objects := retainedReturned(t, r)
				if _, err := ValidateRetained(retained, objects); err != nil {
					t.Fatalf("retained %q: %v", failure, err)
				}
			}
		})
	}
}
