//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	product "lsp-trace/internal/privatehostproductv3"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"testing"
	"time"
)

func TestFirstFolderGroupDecisionNotLinked(t *testing.T) {
	provenanceEnv(t)
	ctx := context.Background()
	w := provenanceSource(t)
	dir := folderInventoryTemp(t)
	root, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	s := ai.DurableStore{Root: root, Directory: dir}
	sel, e := scopejob.FreezeSelection([]string{"go"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	_, v, _ := is.InventoryRetainedBatchQuoteV1(1)
	cfg, e := ai.RetainedAcquisitionConfig(scopejob.Config{Workspace: w, Roots: []string{"."}, Profile: "gopls", Language: "go", Selection: sel, Budget: scopejob.DefaultBudget()}, 64<<20, ai.InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: v})
	if e != nil {
		t.Fatal(e)
	}
	cfg, e = ai.OrdinaryEnumerationFunding(cfg, false, false)
	if e != nil {
		t.Fatal(e)
	}
	cfg.EnumerationRequireGoRoot = true
	cfg.AcquisitionLimits.FirstFolder = true
	cfg.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
	st, e := s.Create(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	st, e = s.Enumerate(ctx, st.RunID, st.Head)
	if e != nil {
		t.Fatal(e)
	}
	wire := newFolderInventoryWire(t, w)
	defer wire.Close()
	starts := 0
	o, e := parseCensusCLIOptions([]string{"census", w})
	if e != nil {
		t.Fatal(e)
	}
	o.DurableInventory = true
	var out, diag bytes.Buffer
	var first ai.DurableTask
	chosen, code := firstFolderWithController(ctx, o, s, st, func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
		rp, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: w, Profile: "gopls", EnvironmentReference: "cli"})
		return sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: b.Members, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(rp), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/never-executed/provider", Dir: w}}, NewStarter: func() (sessionruntime.Starter, error) { starts++; return terminalStarter{child: wire}, nil }}, e
	}, &out, &diag, func(ctx context.Context, o censusCLIOptions, _ product.InventoryNativeInputsV3, targets []product.InventoryTargetV3, leads []ai.Lead, out io.Writer, p is.DiscoveryProducer, c is.DiscoveryCompletion, issued *ai.DurableTask) error {
		e := startCensusDurableInventoryObserved(ctx, o, nil, targets, leads, out, p, c, issued)
		first = *issued
		return e
	})
	if !chosen || first.Phase != "GroupDecision" || first.Status != "PENDING" || starts != 1 {
		t.Fatalf("did not reach genuine group issuance: phase=%q starts=%d %s", first.Phase, starts, &diag)
	}
	current, e := s.JobStatus(ctx, st.RunID)
	if e != nil || code == 0 || out.Len() != 0 || current.FirstFolderLink != nil || current.Status != "PARTIAL_UNCERTAIN" || current.NextOperationBudget != nil {
		t.Fatalf("group.first_not_linked: phase=%s code=%d bytes=%d owner=%s err=%v", first.Phase, code, out.Len(), current.Status, e)
	}
}
