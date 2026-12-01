//go:build darwin || linux

package inventorysuccessor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	app "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"maps"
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

// This comparable tuple reproduces the old canonical diagnostic fields without
// constructing graph nodes. Tags and opaque Data were not identity fields in
// that contract. It is deliberately not an identity resolver or admission API.
type retainedV3DiagnosticIdentity struct {
	Name, Detail, URI     string
	Kind                  int
	Range, SelectionRange lsp.Range
}

func retainedV3Identity(i lsp.CallHierarchyItem) retainedV3DiagnosticIdentity {
	return retainedV3DiagnosticIdentity{Name: i.Name, Kind: i.Kind, Detail: i.Detail, URI: i.URI, Range: i.Range, SelectionRange: i.SelectionRange}
}

func retainedV3IdentityCounts(items []retainedV3DiagnosticIdentity) map[retainedV3DiagnosticIdentity]int {
	counts := map[retainedV3DiagnosticIdentity]int{}
	for _, i := range items {
		counts[i]++
	}
	return counts
}

func retainedV3EndpointDiagnostic(universe map[retainedV3DiagnosticIdentity]bool, endpoints []retainedV3DiagnosticIdentity, external bool) error {
	for _, endpoint := range endpoints {
		if external {
			if universe[endpoint] {
				return fmt.Errorf("external endpoint widened frozen supplied universe: %+v", endpoint)
			}
		} else if !universe[endpoint] {
			return fmt.Errorf("unreconciled exact endpoint identity: %+v", endpoint)
		}
	}
	return nil
}

// Compare against acquisition-time observations, never expectations copied from
// Inspect. Family references are a multiset; artifact bytes are deduplicated by ID.
func retainedV3HistoryReadback(data is.InventoryRetainedInspectionDataV1, want is.RetainedOriginalV3Facts) error {
	ev := data.Evidence
	if data.RunID != want.RunID || ev.RunID != want.RunID || ev.ParentHead != want.ParentHead || ev.BatchOrdinal != want.BatchOrdinal || !bytes.Equal(ev.ReservationClaim, want.Claim) {
		return fmt.Errorf("history batch attribution")
	}
	if !want.MatchesClaim(ev.ReservationClaim) {
		return fmt.Errorf("history claim/config attribution")
	}
	if len(ev.Families) != len(want.Families) || len(data.Artifacts) != len(want.RawOriginals) {
		return fmt.Errorf("history family/artifact cardinality")
	}
	families := map[is.InventoryRetainedFamilyV1]bool{}
	refs := map[string]bool{}
	for _, f := range want.Families {
		if families[f] || f.URI != want.URI || !f.Original.Valid() {
			return fmt.Errorf("history expected family duplicate/binding")
		}
		families[f] = true
		refs[f.Original.ID] = true
	}
	for _, f := range ev.Families {
		if !families[f] || f.URI != want.URI {
			return fmt.Errorf("history family attribution")
		}
		delete(families, f)
	}
	if len(refs) != len(want.RawOriginals) {
		return fmt.Errorf("history original reference cardinality")
	}
	for id, raw := range want.RawOriginals {
		got, present := data.Artifacts[id]
		if !refs[id] || !present || !bytes.Equal(got, raw) {
			return fmt.Errorf("history exact original bytes: %s", id)
		}
	}
	return nil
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
	// Freeze the universe from retained SYMBOLS only, never call endpoints.
	universe := map[retainedV3DiagnosticIdentity]bool{}
	sources := map[string][]byte{}
	var endpoints, wireEndpoints []retainedV3DiagnosticIdentity
	var capturedEndpoints []lsp.CallHierarchyItem
	sessions := map[string]bool{}
	cross, empties := 0, 0
	diagnosticCalls, diagnosticRefusals := 0, 0
	var lastDeadline time.Time
	var seenFixture [2]bool
	var batches []is.RetainedOriginalV3Facts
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
		batches = append(batches, facts)
		diagnosticCalls += facts.DiagnosticBuilderCalls
		diagnosticRefusals += facts.DiagnosticBuilderRefusals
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
		if len(facts.Sources) != 1 || !bytes.Equal(facts.Sources[m.URI], []byte(bodies[fixtureIndex])) {
			t.Fatal("exact retained SYMBOLS source bytes")
		}
		for uri, content := range facts.Sources {
			if _, duplicate := sources[uri]; duplicate {
				t.Fatal("duplicate retained SYMBOLS source")
			}
			sources[uri] = content
		}
		for _, symbol := range facts.Symbols {
			identity := retainedV3Identity(symbol)
			if universe[identity] {
				t.Fatal("duplicate exact canonical identity")
			}
			universe[identity] = true
		}
		for _, endpoint := range facts.WireEndpoints {
			wireEndpoints = append(wireEndpoints, retainedV3Identity(endpoint))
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
				capturedEndpoints = append(capturedEndpoints, c.From)
				endpoints = append(endpoints, retainedV3Identity(c.From))
				if c.From.URI != v.Request.URI {
					cross++
				}
			}
			for _, c := range out {
				capturedEndpoints = append(capturedEndpoints, c.To)
				endpoints = append(endpoints, retainedV3Identity(c.To))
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
	if diagnosticCalls != 4 || diagnosticRefusals != 0 {
		t.Fatal("diagnostic builder compatibility", diagnosticCalls, diagnosticRefusals)
	}
	t.Logf("DIAGNOSTIC_BUILDER calls=%d refusals=%d authority=unchanged", diagnosticCalls, diagnosticRefusals)
	if len(universe) != 4 || len(sources) != 2 || len(endpoints) != 2 || len(wireEndpoints) != 2 {
		t.Fatal("exact diagnostic denominator", len(universe), len(sources), len(endpoints), len(wireEndpoints))
	}
	if err := retainedV3EndpointDiagnostic(universe, endpoints, external); err != nil {
		t.Fatal(err)
	}
	if err := retainedV3EndpointDiagnostic(universe, wireEndpoints, external); err != nil {
		t.Fatal("pipe diagnostic", err)
	}
	if !maps.Equal(retainedV3IdentityCounts(endpoints), retainedV3IdentityCounts(wireEndpoints)) {
		t.Fatal("pipe/retained exact endpoint mismatch")
	}
	// Counterfactuals use copies of these actual retained-path diagnostics.
	// They do not alter stored evidence or exercise graph conversion/admission.
	if external {
		t.Run("external-universe-widening", func(t *testing.T) {
			widened := maps.Clone(universe)
			widened[endpoints[0]] = true
			if err := retainedV3EndpointDiagnostic(widened, endpoints, true); err == nil {
				t.Fatal("nonwidening guard accepted external endpoint")
			} else {
				t.Log("controlled rejection:", err)
			}
		})
	} else {
		for _, tc := range []struct {
			name   string
			change func(*lsp.CallHierarchyItem)
		}{
			{"name", func(i *lsp.CallHierarchyItem) { i.Name += "-changed" }},
			{"kind", func(i *lsp.CallHierarchyItem) { i.Kind++ }},
			{"detail", func(i *lsp.CallHierarchyItem) { i.Detail += "-changed" }},
			{"same-name-other-uri", func(i *lsp.CallHierarchyItem) { i.URI += ".other" }},
			{"same-name-other-range", func(i *lsp.CallHierarchyItem) { i.Range.End.Character++ }},
			{"same-name-other-selection", func(i *lsp.CallHierarchyItem) { i.SelectionRange.Start.Character++ }},
		} {
			t.Run("exact-identity/"+tc.name, func(t *testing.T) {
				// Mutate the decoded retained item before projection, so a
				// projection that drops an identity field cannot mask this case.
				item := capturedEndpoints[0]
				tc.change(&item)
				changed := append([]retainedV3DiagnosticIdentity(nil), endpoints...)
				changed[0] = retainedV3Identity(item)
				if err := retainedV3EndpointDiagnostic(universe, changed, false); err == nil {
					t.Fatal("exact identity guard accepted altered endpoint", tc.name)
				} else {
					t.Log("controlled rejection:", err)
				}
			})
		}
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
	if err := retainedV3HistoryReadback(data, batches[1]); err != nil {
		t.Fatal("latest readback", err)
	}
	if !data.Previous.Valid() || data.Previous == data.Record {
		t.Fatal("history previous record missing or repeated")
	}
	reopened, err := store.JobStatus(ctx, status.RunID)
	if err != nil || reopened.Acquisition.Inspections != 1 || reopened.Used <= status.Used || !reopened.Acquisition.Unknown || !reopened.Acquisition.Done {
		t.Fatal("P11 inspection charge", err)
	}
	// Repurpose the second already-funded inspection; no third reservation.
	again, err := store.InspectRetainedAcquisition(ctx, status.RunID, reopened.Head, data.Previous)
	if err != nil || again.Record != data.Previous || again.Previous != (publication.StoredObject{}) {
		t.Fatal("P11 previous funded inspection", err)
	}
	if err := retainedV3HistoryReadback(again, batches[0]); err != nil {
		t.Fatal("previous readback", err)
	}
	// Discriminators perturb independent expectations only, never stored history
	// or shared slices. They require no additional inspection or allocation grant.
	for index, observed := range []is.InventoryRetainedInspectionDataV1{again, data} {
		want := batches[index]
		t.Run(fmt.Sprintf("history-oracle/batch-%d", index), func(t *testing.T) {
			for id, raw := range want.RawOriginals {
				changed := want
				changed.RawOriginals = maps.Clone(want.RawOriginals)
				changed.RawOriginals[id] = append(bytes.Clone(raw), '\n')
				if err := retainedV3HistoryReadback(observed, changed); err == nil {
					t.Fatal("history byte oracle accepted changed framing", id)
				}
			}
			for _, field := range []string{"run", "head", "config", "ordinal", "URI", "family"} {
				changed := want
				switch field {
				case "run":
					changed.RunID += "-changed"
				case "head":
					changed.ParentHead += "-changed"
				case "config":
					changed.ConfigID += "-changed"
				case "ordinal":
					changed.BatchOrdinal++
				case "URI":
					changed.URI += "-changed"
				case "family":
					changed.Families = append([]is.InventoryRetainedFamilyV1(nil), want.Families...)
					changed.Families[0].Family = "CHANGED"
				}
				if err := retainedV3HistoryReadback(observed, changed); err == nil {
					t.Fatal("history attribution oracle accepted", field)
				}
			}
			if err := retainedV3HistoryReadback(observed, batches[1-index]); err == nil {
				t.Fatal("history oracle accepted latest/Previous substitution")
			}
			for _, mutation := range []string{"missing-family", "extra-family", "duplicate-family", "missing-artifact", "extra-artifact"} {
				changed := observed
				changed.Evidence.Families = append([]is.InventoryRetainedFamilyV1(nil), observed.Evidence.Families...)
				changed.Artifacts = maps.Clone(observed.Artifacts)
				switch mutation {
				case "missing-family":
					changed.Evidence.Families = changed.Evidence.Families[1:]
				case "extra-family":
					changed.Evidence.Families = append(changed.Evidence.Families, changed.Evidence.Families[0])
				case "duplicate-family":
					changed.Evidence.Families[1] = changed.Evidence.Families[0]
				case "missing-artifact":
					delete(changed.Artifacts, want.Families[0].Original.ID)
				case "extra-artifact":
					changed.Artifacts["unreferenced"] = []byte("extra")
				}
				if err := retainedV3HistoryReadback(changed, want); err == nil {
					t.Fatal("history membership oracle accepted", mutation)
				}
			}
			reordered := want
			reordered.Families = append([]is.InventoryRetainedFamilyV1(nil), want.Families...)
			reordered.Families[0], reordered.Families[1] = reordered.Families[1], reordered.Families[0]
			if err := retainedV3HistoryReadback(observed, reordered); err != nil {
				t.Fatal("history oracle overconstrained family ordering", err)
			}
			counts := map[string]int{}
			for _, family := range want.Families {
				counts[family.Family]++
			}
			t.Logf("history exact readback: families=%d unique_originals=%d ordinal=%d family_counts=%v", len(want.Families), len(want.RawOriginals), want.BatchOrdinal, counts)
		})
	}
	second, err := store.JobStatus(ctx, status.RunID)
	if err != nil || second.Acquisition.Inspections != 2 || second.Used <= reopened.Used || second.Acquisition.HistoryH <= reopened.Acquisition.HistoryH || !second.Acquisition.Done || !second.Acquisition.Unknown {
		t.Fatal("P11 repeated inspection uncharged", err)
	}
	if _, err = store.BeginLinuxPreparation(ctx, status.RunID, second.Head, time.Now().Add(5*time.Second)); err == nil {
		t.Fatal("P10 denominator reacquisition")
	}
	t.Log("completed retained SYMBOLS/source/endpoint diagnostics and post-expiry Done checks; see test-runner verdict")
	t.Logf("P13 observations: batches=2 origins=2 original_triplets=4 symbols=4 cross_reports=2 isolated=2 proofs=0 composites=0 expired_inspections=2 session_labels=%d external=%t", len(sessions), external)
}
