//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"testing"
	"time"
)

// This client tests the actual scheduling core only. It cannot create an opaque
// runtime original or InventoryRetainedResultV1, and is never passed to retention.
type retainedScheduleClient struct {
	calls       int
	refs        bool
	unavailable bool
}

func (c *retainedScheduleClient) Supply(context.Context, string, string) error { return nil }
func (c *retainedScheduleClient) SupportsDocumentSymbols() bool                { return true }
func (c *retainedScheduleClient) SupportsDefinitions() bool                    { return true }
func (c *retainedScheduleClient) SupportsReferences() bool                     { return c.refs }
func (c *retainedScheduleClient) SupportsCallHierarchy() bool                  { return true }
func (c *retainedScheduleClient) DocumentSymbols(context.Context, lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	c.calls++
	return []lsp.DocumentSymbol{{Kind: 5, Children: []lsp.DocumentSymbol{{Kind: 6, Range: lsp.Range{End: lsp.Position{Line: 3}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: 2, Character: 3}, End: lsp.Position{Line: 2, Character: 4}}}, {Kind: 12, Range: lsp.Range{End: lsp.Position{Line: 8}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: 7, Character: 1}, End: lsp.Position{Line: 7, Character: 2}}}}}}, nil
}
func (c *retainedScheduleClient) Definition(context.Context, string, lsp.Position) (json.RawMessage, error) {
	c.calls++
	if c.unavailable {
		return nil, errors.New("controlled unavailable")
	}
	return json.RawMessage("[]"), nil
}
func (c *retainedScheduleClient) References(context.Context, string, lsp.Position) ([]lsp.Location, error) {
	c.calls++
	return []lsp.Location{{URI: "file:///controlled/target.go"}}, nil
}
func (c *retainedScheduleClient) PrepareCallHierarchy(context.Context, lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	c.calls += 3
	return []lsp.CallHierarchyItem{{Name: "controlled"}}, nil
}

func TestRetainedConnectedSchedulePluralFourthAndDispositions(t *testing.T) {
	c := &retainedScheduleClient{refs: true}
	for _, uri := range []string{"file:///controlled/first.go", "file:///controlled/second.go"} {
		rows, e := is.ObserveRetainedQueriesV1(context.Background(), c, sessionruntime.PrivateDiscoveryMember{URI: uri, LanguageID: "go"}, 16)
		if e != nil || len(rows) != 13 {
			t.Fatal("nested plural scheduling", len(rows), e)
		}
		if rows[5].Family != "D" || rows[5].Position != (lsp.Position{Line: 2, Character: 3}) || rows[5].Disposition != "OBSERVED_EMPTY" {
			t.Fatal("selection range or observed empty lost", rows[5])
		}
		if rows[6].Family != "R" || rows[6].Disposition != "OBSERVED" || rows[9].Position.Line != 7 {
			t.Fatal("multiple returned symbol queries lost", rows)
		}
		if rows[1].Disposition != "UNSUPPORTED" {
			t.Fatal("unsupported kind mislabeled")
		}
	}
	if c.calls != 22 {
		t.Fatal("fourth funded query or second file did not progress", c.calls)
	}
	limited := &retainedScheduleClient{refs: false, unavailable: true}
	rows, e := is.ObserveRetainedQueriesV1(context.Background(), limited, sessionruntime.PrivateDiscoveryMember{URI: "file:///controlled/third.go", LanguageID: "go"}, 5)
	if e != nil {
		t.Fatal(e)
	}
	if rows[5].Disposition != "UNAVAILABLE" || rows[6].Disposition != "UNSUPPORTED" || rows[9].Disposition != "UNATTEMPTED" {
		t.Fatal("unavailable/unsupported/unattempted conflated", rows)
	}
	if limited.calls != 5 {
		t.Fatal("query bound exceeded", limited.calls)
	}
}

func TestRetainedNativePermitAndPreEffectBudget(t *testing.T) {
	ctx := context.Background()
	s := ownedTestStore(t)
	base := enumerationTestConfig(t, 2)
	_, allocation, ok := is.InventoryRetainedBatchQuoteV1(16)
	if !ok {
		t.Fatal("quote")
	}
	limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 2, Vector: allocation}
	for i := range limits.Vector {
		limits.Vector[i] *= 2
	}
	config, e := RetainedAcquisitionConfig(*base.Enumeration, 1<<30, limits)
	if e != nil {
		t.Fatal(e)
	}
	_, st := enumerationRun(t, s, config)
	before, _, e := s.headContext(ctx, st.RunID)
	if e != nil {
		t.Fatal(e)
	}
	for i, n := range allocation {
		if n == 0 {
			continue
		}
		limited := config
		v := *config.AcquisitionLimits
		v.Vector[i] = n - 1
		limited.AcquisitionLimits = &v
		_, _, err := retainedBatchFunding(before, limited)
		var short *InventoryBudgetShortfall
		if !errors.As(err, &short) || short.Budget.Currency != fmt.Sprintf("NATIVE_VECTOR_%02d", i) || short.Budget.Shortfall != 1 {
			t.Fatal("combined conversion currency underfunding accepted", i, err)
		}
	}
	if _, _, ok := is.InventoryRetainedBatchQuoteV1(^uint64(0)); ok {
		t.Fatal("overflowing/unbounded query quote accepted")
	}
	batch, e := s.NativeDiscoveryBatchV1(ctx, st.RunID, st.Head)
	if e != nil || !batch.Retained || len(batch.Members) != 1 || batch.MaxQueries != 16 {
		t.Fatal("connected batch unavailable", batch, e)
	}
	selected, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: batch.Workspace, Profile: "gopls", EnvironmentReference: "cli"})
	if e != nil {
		t.Fatal(e)
	}
	starts := 0
	end := time.Now().Add(10 * time.Second)
	construction := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: batch.Members, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/not-executed/provider", Dir: batch.Workspace}}, NewStarter: func() (sessionruntime.Starter, error) {
		starts++
		return nil, errors.New("execution forbidden in this test")
	}}
	wrong := construction
	wrong.CaptureCallDirections = 0
	if _, e := s.ReserveNativeDiscoveryV1(ctx, st.RunID, st.Head, wrong); e == nil {
		t.Fatal("unbound native direction policy accepted")
	}
	unchanged, e := s.JobStatus(ctx, st.RunID)
	if e != nil || unchanged.Head != st.Head {
		t.Fatal("refusal changed head", e)
	}
	permit, e := s.ReserveNativeDiscoveryV1(ctx, st.RunID, st.Head, construction)
	if e != nil || permit == (is.InventoryNativePermitV1{}) {
		t.Fatal("fresh independently verified permit unavailable", e)
	}
	if starts != 0 {
		t.Fatal("reservation executed provider")
	}
	// The independent opener retires even an invalid capture request. Both
	// rejections precede child initialization and provider construction.
	if _, e := is.OpenInventoryFundedDiscoveryV1(ctx, permit, wrong); e == nil {
		t.Fatal("independent capture mismatch accepted")
	}
	if _, e := is.OpenInventoryFundedDiscoveryV1(ctx, permit, construction); e == nil {
		t.Fatal("spent native permit replay accepted")
	}
	if _, e = s.ReserveNativeDiscoveryV1(ctx, st.RunID, st.Head, construction); e == nil {
		t.Fatal("stale predecessor accepted")
	}
	current, e := s.JobStatus(ctx, st.RunID)
	if e != nil || current.Acquisition == nil || current.Acquisition.Slot.Disposition != "UNCERTAIN_SPENT" || current.Admissions != 0 {
		t.Fatal("claim custody lost", current, e)
	}
	if _, e = s.CompleteRetainedAcquisition(ctx, st.RunID, current.Head, is.InventoryRetainedResultV1{}); e == nil {
		t.Fatal("DTO/zero result fabricated retained completion")
	}
	after, e := s.JobStatus(ctx, st.RunID)
	if e != nil || after.Head != current.Head {
		t.Fatal("invalid completion changed claimed prefix", e)
	}
	// Independent low-capacity job: no permit, starter invocation, or head change.
	small := ownedTestStore(t)
	low, e := RetainedAcquisitionConfig(*base.Enumeration, 64<<20, limits)
	if e != nil {
		t.Fatal(e)
	}
	_, paused := enumerationRun(t, small, low)
	_, e = small.NativeDiscoveryBatchV1(ctx, paused.RunID, paused.Head)
	var shortfall *InventoryBudgetShortfall
	if !errors.As(e, &shortfall) || shortfall.Budget.Shortfall == 0 {
		t.Fatal("unfunded acquisition did not pause", e)
	}
	again, e := small.JobStatus(ctx, paused.RunID)
	if e != nil || again.Head != paused.Head || starts != 0 {
		t.Fatal("budget refusal had effects", e)
	}
}
