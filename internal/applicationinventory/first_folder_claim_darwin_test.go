package applicationinventory

import (
	"context"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two holders of the same plan race before any provider construction. Losing
// the race, or interrupting the winner after commit, cannot mint a retry.
func TestFirstFolderClaimRaceAndSpent(t *testing.T) {
	ctx := context.Background()
	s := ownedTestStore(t)
	base := enumerationTestConfig(t, 2)
	ec := base.Enumeration
	var e error
	ec.Selection, e = scopejob.FreezeSelection([]string{"go"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(ec.Workspace, "go.mod"), []byte("module example\n"), 0600); e != nil {
		t.Fatal(e)
	}
	_, vec, _ := is.InventoryRetainedBatchQuoteV1(1)
	cfg, e := RetainedAcquisitionConfig(*ec, 64<<20, InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: vec})
	if e != nil {
		t.Fatal(e)
	}
	cfg, e = OrdinaryEnumerationFunding(cfg, false, false)
	if e != nil {
		t.Fatal(e)
	}
	cfg.EnumerationRequireGoRoot = true
	cfg.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
	cfg.AcquisitionLimits.FirstFolder = true
	_, st := enumerationRun(t, s, cfg)
	p, e := s.FirstFolderPreview(ctx, st.RunID, st.Head)
	if e != nil {
		t.Fatal("preview", e)
	}
	sel, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "synthetic", Workspace: ec.Workspace, Profile: "gopls", EnvironmentReference: "offline"})
	if e != nil {
		t.Fatal(e)
	}
	end := time.Now().Add(10 * time.Second)
	c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(sel), Deadline: end, LanguageID: "go"}, Members: p.Members(), Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end}
	bad := c
	bad.Members = bad.Members[:1]
	if _, e = s.ReserveFirstFolder(ctx, st.RunID, st.Head, p, bad); e == nil {
		t.Fatal("truncated plan accepted")
	}
	type result struct {
		p is.FirstFolderPermit
		e error
	}
	ch := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() { p, e := s.ReserveFirstFolder(ctx, st.RunID, st.Head, p, c); ch <- result{p, e} }()
	}
	wins := 0
	var winner is.FirstFolderPermit
	for i := 0; i < 2; i++ {
		r := <-ch
		if r.e == nil {
			wins++
			winner = r.p
		}
	}
	if wins != 1 {
		t.Fatal("CAS winners", wins)
	}
	st2, e := s.JobStatus(ctx, st.RunID)
	if e != nil || st2.Status != "PARTIAL_UNCERTAIN" || st2.Used != st.Used+2*is.InventoryNativeControlBytesV1 || st2.NextOperationBudget != nil {
		t.Fatal("missing spent claim", st2, e)
	}
	interrupted, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, e = winner.Open(interrupted, c); e == nil {
		t.Fatal("interrupted open succeeded")
	}
	if _, _, e = winner.Open(ctx, c); e == nil {
		t.Fatal("spent permit replay")
	}
	if _, e = s.ReserveNativeDiscoveryV1(ctx, st.RunID, st2.Head, c); e == nil {
		t.Fatal("spent fell through to retained")
	}
	if _, e = s.ReserveFirstFolder(ctx, st.RunID, st2.Head, p, c); e == nil {
		t.Fatal("reissued after interruption")
	}
	t.Log("one winner; full-plan substitution refused; cancelled take spent; no retained fallback")
}
