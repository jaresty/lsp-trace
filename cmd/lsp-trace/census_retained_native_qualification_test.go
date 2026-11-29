//go:build (darwin || linux) && lsp_trace_retained_native

package main

// HOSTED QUALIFICATION ONLY. Compile locally; do not execute under the restricted
// pure-test assignment. This fixture uses the ordinary external gopls boundary,
// never SELF, an in-process provider, a reconstructed original or a pipe fixture.
import (
	"bytes"
	"context"
	"encoding/json"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestHostedRetainedOrdinaryOriginalsAcrossFiles(t *testing.T) {
	if runtime.GOOS == "linux" && (runtime.GOARCH != "amd64" || !filepath.IsAbs(os.Getenv("LSP_TRACE_RETAINED_GOPLS"))) {
		t.Fatal("hosted Linux/amd64 pinned gopls prerequisite required")
	}
	workspace, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	sources := map[string][]byte{"a.go": []byte("package retained\nfunc One() {}\nfunc Two() {}\n"), "b.go": []byte("package retained\nfunc Three() {}\nfunc Four() {}\n")}
	for name, body := range sources {
		if e := os.WriteFile(filepath.Join(workspace, name), body, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module retained.test\n\ngo 1.26\n"), 0600); e != nil {
		t.Fatal(e)
	}
	var out, diagnostic bytes.Buffer
	options := hostedRetainedFixtureOptions(t, workspace)
	assertHostedRetainedFixtureRoot(t, options.PublicationRoot, workspace)
	if code := runCensusOwnerStart(options, &out, &diagnostic); code != 0 {
		t.Fatal("ordinary start", code, diagnostic.String())
	}
	var view censusOwnerView
	if e := json.Unmarshal(out.Bytes(), &view); e != nil {
		t.Fatal(e)
	}
	root, e := publication.OpenRoot(view.Store)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = root.Close() })
	store := ai.DurableStore{Root: root, Directory: view.Store}
	ctx := context.Background()
	var originalDeadline time.Time
	construction := func(batch ai.InventoryNativeBatchV1, end time.Time, account *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
		originalDeadline = end
		return censusProductionInventoryConstruction(batch, end, account)
	}
	for i := 0; i < 2; i++ {
		status, e := store.JobStatus(ctx, view.RunID)
		if e != nil {
			t.Fatal(e)
		}
		if e := censusAcquireInventoryBatch(ctx, store, view.RunID, status.Head, construction); e != nil {
			t.Fatal("ordinary acquire", i, e)
		}
	}
	status, e := store.JobStatus(ctx, view.RunID)
	if e != nil || status.Acquisition == nil || !status.Acquisition.Done || status.Acquisition.Retained != 2 || status.Admissions != 0 {
		t.Fatal("retained-only terminal status", status, e)
	}
	// Expiry is bounded by the actual deadline supplied to the ordinary constructor.
	// No test-only artifact allowance or direct publication.ReadObject bypass.
	if originalDeadline.IsZero() {
		t.Fatal("missing acquisition deadline")
	}
	if e = root.Close(); e != nil {
		t.Fatal(e)
	}
	store = ai.DurableStore{}
	expired, cancelExpiry := context.WithDeadline(ctx, originalDeadline)
	<-expired.Done()
	cancelExpiry()
	root, e = publication.OpenRoot(view.Store)
	if e != nil {
		t.Fatal(e)
	}
	store = ai.DurableStore{Root: root, Directory: view.Store}
	status, e = store.JobStatus(ctx, view.RunID)
	if e != nil || !time.Now().After(originalDeadline) || status.Acquisition == nil || !status.Acquisition.Done {
		t.Fatal("fresh expired-lease reopen", e)
	}
	ref := status.Acquisition.Prefix
	counts := map[string]int{}
	for i := 0; i < 2; i++ {
		data, err := store.InspectRetainedAcquisition(ctx, status.RunID, status.Head, ref)
		if err != nil || data.Evidence.RunID != status.RunID || data.Evidence.BatchOrdinal != 1-i {
			t.Fatal("production reopened inspection", err)
		}
		status.Head = data.Head
		evidence, previous := data.Evidence, data.Previous
		for _, f := range evidence.Families {
			if f.Disposition != "OBSERVED" && f.Disposition != "OBSERVED_EMPTY" {
				t.Fatalf("unexpected gap for controlled independent functions: %+v", f)
			}
			raw, ok := data.Artifacts[f.Original.ID]
			if !ok || len(raw) != f.Original.Bytes {
				t.Fatal("production readback omitted original")
			}
			for _, artifact := range []publication.StoredObject{f.Proof, f.Composite} {
				if artifact != (publication.StoredObject{}) {
					if b, ok := data.Artifacts[artifact.ID]; !ok || len(b) != artifact.Bytes {
						t.Fatal("production readback omitted proof/composite")
					}
				}
			}
			counts[f.Family]++
			if f.Family == "INCOMING" || f.Family == "OUTGOING" {
				if !f.Proof.Valid() || !f.Composite.Valid() || f.ConversionUnavailable {
					t.Fatal("native proof/composite missing", f.Family)
				}
				var original sessionruntime.PrivateDirectionalEvidenceViewV2
				if json.Unmarshal(raw, &original) != nil || len(original.Requests) != 3 || original.Session.Generation != f.Generation || original.Request.URI != f.URI {
					t.Fatal("native original identity absent")
				}
				ordinal := 1
				if f.Family == "OUTGOING" {
					ordinal = 2
				}
				if original.Requests[ordinal].RequestID != f.RequestID || original.Requests[ordinal].Ordinal != ordinal || len(original.Requests[ordinal].RequestFrame) == 0 || len(original.Requests[ordinal].ResponseFrames) == 0 {
					t.Fatal("original native wire/ordinal binding absent")
				}
				matched := false
				for _, body := range sources {
					matched = matched || bytes.Equal(original.Supply.Content, body)
				}
				if !matched {
					t.Fatal("actual supplied native source missing")
				}
			} else {
				var original struct {
					Pair   sessionruntime.OwnedMethodPair
					Supply sessionruntime.DocumentSupply
				}
				if json.Unmarshal(raw, &original) != nil || original.Pair.Key.ID != f.RequestID || original.Pair.Generation != f.Generation || original.Pair.Source == nil || original.Pair.Source.URI != f.URI || len(original.Pair.Params) == 0 || len(original.Pair.Result) == 0 {
					t.Fatal("original D/R/SYMBOLS identity absent")
				}
				matched := false
				for _, body := range sources {
					matched = matched || bytes.Equal(original.Supply.Content, body)
				}
				if !matched {
					t.Fatal("actual supplied source missing")
				}
			}
		}
		ref = previous
	}
	if ref != (publication.StoredObject{}) || counts["D"] != 4 || counts["R"] != 4 || counts["INCOMING"] != 4 || counts["OUTGOING"] != 4 {
		t.Fatal("plural full-family/fourth-query retention missing", counts)
	}
}
