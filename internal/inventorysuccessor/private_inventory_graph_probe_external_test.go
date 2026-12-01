//go:build darwin || linux

package inventorysuccessor_test

import (
	"bytes"
	"context"
	app "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/graph"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// This is a refusal regression, NOT acceptance of a cross-batch graph stage.
// The failed compatibility assertion/source is retained in the external probe.
func TestRetainedGraphCrossBatchSourceBoundaryPure(t *testing.T) {
	for _, order := range []string{"filesystem", "A-then-B", "B-then-A"} {
		t.Run(order, func(t *testing.T) { retainedGraphCrossBatchSourceBoundary(t, order) })
	}
}

func retainedGraphCrossBatchSourceBoundary(t *testing.T, order string) {
	t.Helper()
	ctx := context.Background()
	directory := controlledRetainedChainDirectory(t, t.TempDir())
	root, e := publication.OpenRoot(directory)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	workspace, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	bodies := []string{"package fixture\nfunc A() { B() }\nfunc C() {}\n", "package fixture\nfunc B() {}\nfunc D() {}\n"}
	names := []string{"a.go", "b.go"}
	if order == "B-then-A" {
		// Explicit file roots canonically order B before A on either OS.
		names = []string{"z/a.go", "a/b.go"}
	}
	for i, name := range names {
		if e = os.MkdirAll(filepath.Dir(filepath.Join(workspace, name)), 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(workspace, name), []byte(bodies[i]), 0600); e != nil {
			t.Fatal(e)
		}
	}
	cfg := controlledRetainedChainConfig(t, workspace)
	if order != "filesystem" {
		enumeration := *cfg.Enumeration
		enumeration.Roots = append([]string(nil), names...)
		cfg, e = app.RetainedLinuxAcquisitionConfig(enumeration, cfg.BudgetBytes, *cfg.AcquisitionLimits, *cfg.LinuxPolicy)
		if e != nil {
			t.Fatal("ordered fixture configuration", e)
		}
	}
	store := app.DurableStore{Root: root, Directory: directory}
	status, e := store.Create(ctx, cfg)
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
	var facts []is.RetainedGraphProbeFacts
	var lastDeadline time.Time
	origins := map[string]bool{}
	var seenFixture [2]bool
	for operation := 0; operation < 2; operation++ {
		raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "inventory-run-"+status.RunID+".json", 16384)
		if e != nil {
			t.Fatal(e)
		}
		segment, member := 0, 0
		if status.Acquisition != nil {
			segment, member = status.Acquisition.Next.Segment, status.Acquisition.Next.Member
		}
		_, _, m, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, root, status.RunID, raw, segment, member)
		if e != nil || !found {
			t.Fatal("member", e)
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
		seenFixture[fixtureIndex] = true
		if order != "filesystem" {
			want := operation
			if order == "B-then-A" {
				want = 1 - operation
			}
			if m.URI != "file://"+filepath.Join(workspace, names[want]) {
				t.Fatalf("fixture order=%s operation=%d member=%q", order, operation, m.URI)
			}
		}
		end := time.Now().Add(10 * time.Second)
		lastDeadline = end
		c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{m}, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "controlled-no-process", Dir: workspace, Env: []string{}}}}
		op, e := store.BeginLinuxPreparation(ctx, status.RunID, status.Head, end)
		if e != nil {
			t.Fatal(e)
		}
		c, e = op.Prepare(ctx, c, nil, func() []string { t.Fatal("ambient env"); return nil })
		if e != nil {
			t.Fatal(e)
		}
		permit, c, e := op.ReserveNative(ctx)
		if e != nil {
			t.Fatal(e)
		}
		claim, e := store.JobStatus(ctx, status.RunID)
		if e != nil {
			t.Fatal(e)
		}
		other := "file://" + filepath.Join(workspace, names[1-fixtureIndex])
		t.Logf("FIXTURE order=%s operation=%d member=%q other=%q", order, operation, m.URI, other)
		result, f := is.RetainedGraphProbeForTest(t, ctx, permit, c, other)
		for _, endpoint := range f.WireEndpoints {
			t.Logf("WIRE operation=%d member=%q endpoint=%q name=%s", operation, m.URI, endpoint.URI, endpoint.Name)
		}
		if origins[claim.Head] {
			t.Fatal("reused batch origin")
		}
		origins[claim.Head] = true
		status, e = store.CompleteRetainedAcquisition(ctx, status.RunID, claim.Head, result)
		if e != nil {
			t.Fatal("terminal", e)
		}
		facts = append(facts, f)
	}
	if !status.Acquisition.Done || status.Acquisition.Retained != 2 {
		t.Fatal("frozen denominator incomplete")
	}
	nodes := map[string]graph.Node{}
	sources := map[string][]byte{}
	cross, proofs, views, refused, unavailable := 0, 0, 0, 0, 0
	wireCross, missing := 0, 0
	for _, f := range facts {
		for _, n := range f.Nodes {
			if _, duplicate := nodes[n.ID]; duplicate {
				t.Fatal("duplicate canonical identity")
			}
			nodes[n.ID] = n
		}
		for uri, b := range f.Sources {
			sources[uri] = b
		}
		cross += f.CrossFileObservations
		wireCross += f.WireCrossReports
		missing += f.MissingOriginals
		proofs += f.ProofReplays
		views += f.DirectionalViews
		refused += f.DirectionalViewRefusals
		for _, family := range f.Families {
			if family.ConversionUnavailable {
				unavailable++
			}
			t.Logf("family=%s symbol=%d disposition=%s conversion_unavailable=%t original=%t proof=%t composite=%t", family.Family, family.Symbol, family.Disposition, family.ConversionUnavailable, family.Original.Valid(), family.Proof.Valid(), family.Composite.Valid())
		}
	}
	for i, name := range names {
		if !bytes.Equal(sources["file://"+filepath.Join(workspace, name)], []byte(bodies[i])) {
			t.Fatal("source frame mismatch")
		}
	}
	if len(nodes) != 4 || len(sources) != 2 || wireCross != 2 {
		t.Fatalf("lost denominator/source/cross-file observation nodes=%d sources=%d wireCross=%d cross=%d", len(nodes), len(sources), wireCross, cross)
	}
	for _, f := range facts {
		for _, n := range append(f.CallEndpoints, f.WireEndpoints...) {
			canonical, ok := nodes[n.ID]
			if !ok || !graph.SameNodeIdentity(n, canonical) {
				t.Fatal("unreconciled exact endpoint", n.Name)
			}
		}
	}
	t.Logf("COMPATIBILITY retained_batches=2 canonical_nodes=%d source_frames=%d retained_cross_reports=%d wire_cross_reports=%d wire_endpoint_match=true views=%d view_refusals=%d proof_replays=%d missing_originals=%d conversion_unavailable_families=%d same_session=%t unknown=%t", len(nodes), len(sources), cross, wireCross, views, refused, proofs, missing, unavailable, facts[0].Session == facts[1].Session, status.Acquisition.Unknown)
	if unavailable != 0 || proofs != 2 || views != 2 || refused != 0 || missing != 4 || cross != 0 || !status.Acquisition.Unknown || len(origins) != 2 {
		t.Fatal("source-custody boundary changed; re-evaluate cross-batch compatibility")
	}
	for _, f := range facts {
		for _, family := range f.Families {
			if family.Family != "INCOMING" && family.Family != "OUTGOING" {
				continue
			}
			if family.Symbol == 0 {
				if family.Disposition != "UNCERTAIN_SPENT" || family.Original.Valid() || family.Proof.Valid() || family.Composite.Valid() {
					t.Fatal("cross-file evidence falsely retained")
				}
			} else if family.Disposition != "OBSERVED_EMPTY" || !family.Original.Valid() || !family.Proof.Valid() || !family.Composite.Valid() {
				t.Fatal("isolated-node empty evidence lost")
			}
		}
	}
	// One existing funded full-history traversal, not N one-record inspections.
	// Wait on the original lease event; never renew provider permission.
	expired, stop := context.WithDeadline(ctx, lastDeadline)
	<-expired.Done()
	stop()
	data, e := store.InspectRetainedAcquisition(ctx, status.RunID, status.Head, publication.StoredObject{})
	if e != nil || len(data.Evidence.Families) != 9 {
		t.Fatal("funded history readback", e)
	}
	reopened, e := store.JobStatus(ctx, status.RunID)
	if e != nil || !reopened.Acquisition.Done || !reopened.Acquisition.Unknown || reopened.Acquisition.Inspections != 1 || reopened.Used <= status.Used {
		t.Fatal("lost denominator/spending/unknown on readback", e)
	}
	if _, e = store.BeginLinuxPreparation(ctx, status.RunID, reopened.Head, time.Now().Add(10*time.Second)); e == nil {
		t.Fatal("terminal denominator issued new provider authority")
	}
	t.Log("BOUNDARY VERIFIED: full history inspectable after original expiry; cross-file originals absent, not graph-complete")
}
