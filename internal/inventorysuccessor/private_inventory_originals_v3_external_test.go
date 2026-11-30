//go:build darwin || linux

package inventorysuccessor_test

import (
	"bytes"
	"context"
	"encoding/json"
	app "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRetainedOriginalV3CrossBatchPure(t *testing.T) {
	for _, external := range []bool{false, true} {
		name := "cross-file"
		if external {
			name = "unsupplied-endpoint"
		}
		t.Run(name, func(t *testing.T) { retainedOriginalV3CrossBatch(t, external) })
	}
}
func TestRetainedOriginalV3ReverseMemberOrderPure(t *testing.T) {
	for _, external := range []bool{false, true} {
		name := "cross-file"
		if external {
			name = "unsupplied-endpoint"
		}
		t.Run(name, func(t *testing.T) { retainedOriginalV3CrossBatch(t, external, true) })
	}
}

func retainedOriginalV3CrossBatch(t *testing.T, external bool, reverse ...bool) {
	ctx := context.Background()
	directory := controlledRetainedChainDirectory(t, t.TempDir())
	root, err := publication.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"a.go", "b.go"}
	if len(reverse) == 1 && reverse[0] {
		// Explicit file roots canonically order B before A on either OS.
		names = []string{"z/a.go", "a/b.go"}
	}
	bodies := []string{"package fixture\nfunc A() { B() }\nfunc C() {}\n", "package fixture\nfunc B() {}\nfunc D() {}\n"}
	for i, n := range names {
		if err = os.MkdirAll(filepath.Dir(filepath.Join(workspace, n)), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(workspace, n), []byte(bodies[i]), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := controlledRetainedChainConfig(t, workspace)
	cfg.LinuxPolicy.OriginalRetention = is.InventoryOriginalRetentionPolicyV3
	if len(reverse) == 1 && reverse[0] {
		enumeration := *cfg.Enumeration
		enumeration.Roots = append([]string(nil), names...)
		cfg, err = app.RetainedLinuxAcquisitionConfig(enumeration, cfg.BudgetBytes, *cfg.AcquisitionLimits, *cfg.LinuxPolicy)
		if err != nil {
			t.Fatal("reversed fixture configuration", err)
		}
	}
	store := app.DurableStore{Root: root, Directory: directory}
	status, err := store.Create(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	status, err = store.Enumerate(ctx, status.RunID, status.Head)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: workspace, Profile: "gopls", EnvironmentReference: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	origins := map[string]bool{}
	originals := map[string]bool{}
	symbols := map[string]bool{}
	sessions := map[string]bool{}
	cross, empties := 0, 0
	var lastDeadline time.Time
	var seenFixture [2]bool
	for operation := 0; operation < 2; operation++ {
		raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "inventory-run-"+status.RunID+".json", 16384)
		if err != nil {
			t.Fatal(err)
		}
		segment, member := 0, 0
		if status.Acquisition != nil {
			segment, member = status.Acquisition.Next.Segment, status.Acquisition.Next.Member
		}
		_, _, m, found, err := is.VerifyRetainedEnumerationMemberV1(ctx, root, status.RunID, raw, segment, member)
		if err != nil || !found {
			t.Fatal("member", err)
		}
		// Enumeration chooses the member; an operation ordinal is not file identity.
		fixtureIndex := -1
		for index, name := range names {
			if m.URI == "file://"+filepath.Join(workspace, name) {
				fixtureIndex = index
			}
		}
		if fixtureIndex < 0 || seenFixture[fixtureIndex] {
			t.Fatal("unknown or repeated fixture member")
		}
		if len(reverse) == 1 && reverse[0] && fixtureIndex != 1-operation {
			t.Fatal("reversed fixture did not select B then A")
		}
		seenFixture[fixtureIndex] = true
		end := time.Now().Add(5 * time.Second)
		lastDeadline = end
		c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{m}, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "controlled-no-process", Dir: workspace, Env: []string{}}}}
		op, err := store.BeginLinuxPreparation(ctx, status.RunID, status.Head, end)
		if err != nil {
			t.Fatal(err)
		}
		c, err = op.Prepare(ctx, c, nil, func() []string { t.Fatal("ambient environment"); return nil })
		if err != nil {
			t.Fatal(err)
		}
		permit, c, err := op.ReserveNative(ctx)
		if err != nil {
			t.Fatal(err)
		}
		claim, err := store.JobStatus(ctx, status.RunID)
		if err != nil {
			t.Fatal(err)
		}
		other := "file://" + filepath.Join(workspace, names[1-fixtureIndex])
		if external {
			other = "file:///not-supplied/external.go"
		}
		result, facts := is.RetainedOriginalV3ControlledForTest(t, ctx, permit, c, other)
		if origins[claim.Head] {
			t.Fatal("P4 reused claim")
		}
		origins[claim.Head] = true
		status, err = store.CompleteRetainedAcquisition(ctx, status.RunID, claim.Head, result)
		if err != nil {
			t.Fatal("P13 terminal", err)
		}
		if len(facts.Families) != 9 || len(facts.Views) != 2 {
			t.Fatal("four-family denominator")
		}
		for i, v := range facts.Views {
			if originals[facts.OriginalIDs[i]] {
				t.Fatal("P4 original reused")
			}
			originals[facts.OriginalIDs[i]] = true
			sessions[v.Session.SessionID] = true
			if !bytes.Equal(v.Supply.Content, []byte(bodies[fixtureIndex])) || !v.Request.Deadline.Equal(end) {
				t.Fatalf("P4 captured source/deadline source_equal=%t deadline_equal=%t", bytes.Equal(v.Supply.Content, []byte(bodies[fixtureIndex])), v.Request.Deadline.Equal(end))
			}
			var prepared []lsp.CallHierarchyItem
			if json.Unmarshal(v.Requests[0].Result, &prepared) != nil || len(prepared) != 1 {
				t.Fatal("derived prepare")
			}
			symbols[prepared[0].Name] = true
			var in []lsp.CallHierarchyIncomingCall
			var out []lsp.CallHierarchyOutgoingCall
			if json.Unmarshal(v.Requests[1].Result, &in) != nil || json.Unmarshal(v.Requests[2].Result, &out) != nil {
				t.Fatal("derived calls")
			}
			for _, c := range in {
				if c.From.URI != v.Request.URI {
					cross++
				}
			}
			for _, c := range out {
				if c.To.URI != v.Request.URI {
					cross++
				}
			}
			if prepared[0].Name == "C" || prepared[0].Name == "D" {
				if len(in) != 0 || len(out) != 0 {
					t.Fatal("isolated symbol not empty")
				}
				empties++
			}
		}
	}
	if len(origins) != 2 || len(originals) != 4 || len(symbols) != 4 || len(sessions) == 0 || cross != 2 || empties != 2 || !status.Acquisition.Done || !status.Acquisition.Unknown || status.Acquisition.Retained != 2 {
		t.Fatal("P13 complete retained denominator", len(origins), len(originals), len(symbols), len(sessions), cross, empties)
	}
	// Wait only for the original deadline event. Inspection has its own funded
	// reservation and cannot renew original acquisition or execute the provider.
	expired, cancel := context.WithDeadline(ctx, lastDeadline)
	<-expired.Done()
	cancel()
	data, err := store.InspectRetainedAcquisition(ctx, status.RunID, status.Head, publication.StoredObject{})
	if err != nil || len(data.Evidence.Families) != 9 {
		t.Fatal("P10 funded expired-original inspection", err)
	}
	reopened, err := store.JobStatus(ctx, status.RunID)
	if err != nil || reopened.Acquisition.Inspections != 1 || reopened.Used <= status.Used || !reopened.Acquisition.Unknown {
		t.Fatal("P11 inspection charge", err)
	}
	again, err := store.InspectRetainedAcquisition(ctx, status.RunID, reopened.Head, publication.StoredObject{})
	if err != nil || len(again.Evidence.Families) != len(data.Evidence.Families) {
		t.Fatal("P11 repeated funded inspection", err)
	}
	for i, f := range again.Evidence.Families {
		if f.Original != data.Evidence.Families[i].Original || f.OriginalEncoding != data.Evidence.Families[i].OriginalEncoding {
			t.Fatal("P4 historical originals changed")
		}
	}
	second, err := store.JobStatus(ctx, status.RunID)
	if err != nil || second.Acquisition.Inspections != 2 || second.Used <= reopened.Used || second.Acquisition.HistoryH <= reopened.Acquisition.HistoryH {
		t.Fatal("P11 repeated inspection uncharged", err)
	}
	if _, err = store.BeginLinuxPreparation(ctx, status.RunID, second.Head, time.Now().Add(5*time.Second)); err == nil {
		t.Fatal("P10 denominator reacquisition")
	}
	t.Logf("P13 PASS: batches=2 origins=2 original_triplets=4 symbols=4 cross_reports=2 isolated=2 proofs=0 composites=0 expired_inspections=2 session_labels=%d external=%t", len(sessions), external)
}
