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

// Retention acceptance only. The unchanged historical probe continues to test
// V1 refusal. No retained original here grants graph or conversion authority.
func TestRetainedOriginalsV2CrossBatchPure(t *testing.T) {
	for _, external := range []bool{false, true} {
		name := "cross-file"
		if external {
			name = "external-endpoint"
		}
		t.Run(name, func(t *testing.T) { retainedOriginalsV2Pilot(t, external) })
	}
}

func retainedOriginalsV2Pilot(t *testing.T, external bool) {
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
	for i, name := range names {
		if e = os.WriteFile(filepath.Join(workspace, name), []byte(bodies[i]), 0600); e != nil {
			t.Fatal(e)
		}
	}
	store := app.DurableStore{Root: root, Directory: directory}
	cfg := controlledRetainedChainConfig(t, workspace)
	cfg.LinuxPolicy.OriginalRetention = is.InventoryOriginalRetentionPolicyV2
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
		other := "file://" + filepath.Join(workspace, names[1-operation])
		if external {
			other = "file:///not-supplied/external.go"
		}
		result, f := is.RetainedOriginalsProbeForTest(t, ctx, permit, c, other)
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
		t.Fatal("lost denominator/source/cross-file observation", len(nodes), len(sources), cross)
	}
	for _, f := range facts {
		for _, n := range append(f.CallEndpoints, f.WireEndpoints...) {
			canonical, ok := nodes[n.ID]
			if external {
				if ok {
					t.Fatal("external endpoint widened the frozen node universe")
				}
			} else if !ok || !graph.SameNodeIdentity(n, canonical) {
				t.Fatal("unreconciled exact endpoint", n.Name)
			}
		}
	}
	t.Logf("COMPATIBILITY retained_batches=2 canonical_nodes=%d source_frames=%d retained_cross_reports=%d wire_cross_reports=%d wire_endpoint_match=%t external_endpoint=%t views=%d view_refusals=%d proof_replays=%d missing_originals=%d conversion_unavailable_families=%d same_session=%t unknown=%t", len(nodes), len(sources), cross, wireCross, !external, external, views, refused, proofs, missing, unavailable, facts[0].Session == facts[1].Session, status.Acquisition.Unknown)
	if unavailable != 4 || proofs != 2 || views != 4 || refused != 0 || missing != 0 || cross != 2 || !status.Acquisition.Unknown || len(origins) != 2 {
		t.Fatal("retention acceptance failed")
	}
	for _, f := range facts {
		for _, family := range f.Families {
			if family.Family != "INCOMING" && family.Family != "OUTGOING" {
				continue
			}
			if family.Symbol == 0 {
				if family.RetentionDisposition != is.OriginalRetainedUnconvertedV2 || !family.ConversionUnavailable || !family.Original.Valid() || family.Proof.Valid() || family.Composite.Valid() {
					t.Fatal("cross-file original missing or falsely converted")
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
	t.Log("RETENTION VERIFIED: full history inspectable after original expiry; cross-file originals retained unconverted, not graph-complete")
}
