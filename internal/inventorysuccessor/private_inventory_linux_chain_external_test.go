//go:build darwin || linux

package inventorysuccessor_test

import (
	"context"
	app "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOrdinaryLinuxControlledRetainedChain(t *testing.T) {
	for _, variant := range []string{"valid", "absolute-linux", "config", "profile", "source-policy"} {
		t.Run(variant, func(t *testing.T) {
			ctx := context.Background()
			directory, e := filepath.EvalSymlinks(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			root, e := publication.OpenRoot(directory)
			if e != nil {
				t.Fatal(e)
			}
			defer root.Close()
			workspace, e := filepath.EvalSymlinks(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			bodies := []string{"package fixture\nfunc A() { B() }\nfunc C() { B() }\n", "package fixture\nfunc B() { A() }\nfunc D() { A() }\n"}
			for i, name := range []string{"a.go", "b.go"} {
				if e = os.WriteFile(filepath.Join(workspace, name), []byte(bodies[i]), 0600); e != nil {
					t.Fatal(e)
				}
			}
			limits := app.InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 2}
			for i := range limits.Vector {
				limits.Vector[i] = 1 << 40
			}
			policy := is.InventoryLinuxConfigV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, PreparationH: 8 << 20}
			config, e := app.RetainedLinuxAcquisitionConfig(scopejob.Config{Workspace: workspace, Roots: []string{"."}, Profile: "gopls", Language: "go", Budget: scopejob.DefaultBudget()}, 1<<40, limits, policy)
			if e != nil {
				t.Fatal(e)
			}
			store := app.DurableStore{Root: root, Directory: directory}
			status, e := store.Create(ctx, config)
			if e != nil {
				t.Fatal(e)
			}
			status, e = store.Enumerate(ctx, status.RunID, status.Head)
			if e != nil {
				t.Fatal(e)
			}
			selected, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: workspace, Profile: "gopls", EnvironmentReference: "cli"})
			if e != nil {
				t.Fatal(e)
			}
			var priorUsed uint64
			var lastOriginalDeadline time.Time
			var firstRecord publication.StoredObject
			for operation := 0; operation < 2; operation++ {
				raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "inventory-run-"+status.RunID+".json", 16384)
				if e != nil {
					t.Fatal(e)
				}
				segment, member := 0, 0
				if status.Acquisition != nil {
					segment = status.Acquisition.Next.Segment
					member = status.Acquisition.Next.Member
				}
				_, _, m, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, root, status.RunID, raw, segment, member)
				if e != nil || !found {
					t.Fatal("next member", e)
				}
				end := time.Now().Add(10 * time.Second)
				lastOriginalDeadline = end
				c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{m}, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "controlled-no-process", Dir: workspace, Env: []string{}}}}
				op, e := store.BeginLinuxPreparation(ctx, status.RunID, status.Head, end)
				if e != nil {
					t.Fatal("later preparation", operation, e)
				}
				c, e = op.Prepare(ctx, c, nil, func() []string { t.Fatal("explicit empty environment inherited"); return nil })
				if e != nil {
					t.Fatal(e)
				}
				permit, c, e := op.ReserveNative(ctx)
				if e != nil {
					t.Fatal("native permit", operation, e)
				}
				claim, e := store.JobStatus(ctx, status.RunID)
				if e != nil {
					t.Fatal(e)
				}
				other := "file://" + filepath.Join(workspace, "b.go")
				if operation == 1 {
					other = "file://" + filepath.Join(workspace, "a.go")
				}
				result := is.RetainedLinuxControlledForTest(t, ctx, permit, c, other)
				status, e = store.CompleteRetainedAcquisition(ctx, status.RunID, claim.Head, result)
				if e != nil {
					t.Fatal("retained completion", operation, e)
				}
				if status.Acquisition == nil || status.Acquisition.Retained != uint64(operation+1) || status.Linux.Preparations != uint64(operation+1) || status.Acquisition.Next.Ordinal != uint64(9*(operation+1)) || status.Used <= priorUsed {
					t.Fatal("lost cursor or cumulative funding", status)
				}
				priorUsed = status.Used
				if operation == 0 {
					firstRecord = status.Acquisition.Prefix
				}
				if _, _, e = op.ReserveNative(ctx); e == nil {
					t.Fatal("old operation reused")
				}
			}
			if !status.Acquisition.Done {
				t.Fatal("denominator not complete")
			}
			if variant != "valid" {
				is.RetainedLinuxHostileFreshInspectionForTest(t, root, directory, status.RunID, variant)
				return
			}
			// The top-level owner has no clock injection. Await the last ORIGINAL
			// lease event (not an arbitrary sleep), then obtain a distinct funded
			// processing claim. Neither acquisition lease is renewed.
			expired, cancelExpiry := context.WithDeadline(ctx, lastOriginalDeadline)
			<-expired.Done()
			cancelExpiry()
			inspected, e := store.InspectRetainedAcquisition(ctx, status.RunID, status.Head, firstRecord)
			if e != nil {
				t.Fatal("complete Linux history inspection", e)
			}
			if len(inspected.Evidence.Families) != 9 || len(inspected.Artifacts) == 0 {
				t.Fatal("missing retained originals", inspected)
			}
			for _, f := range inspected.Evidence.Families {
				if f.Original == (publication.StoredObject{}) {
					t.Fatal("original absent", f)
				}
				if (f.Family == "INCOMING" || f.Family == "OUTGOING") && (f.Proof == (publication.StoredObject{}) || f.Composite == (publication.StoredObject{})) {
					t.Fatal("native conversion absent", f)
				}
			}
			reopened, e := store.JobStatus(ctx, status.RunID)
			if e != nil || reopened.Acquisition == nil || reopened.Acquisition.Inspections != 1 || reopened.Linux.Preparations != 2 {
				t.Fatal("inspection/reopen", reopened, e)
			}
			if _, e = store.BeginLinuxPreparation(ctx, status.RunID, reopened.Head, time.Now().Add(10*time.Second)); e == nil {
				t.Fatal("completed denominator issued more authority")
			}
			is.RetainedLinuxExpiredHistoryForTest(t, root, status.RunID)
		})
	}
}
