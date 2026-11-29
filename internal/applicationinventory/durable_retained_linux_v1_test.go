//go:build darwin || linux

package applicationinventory

import (
	"context"
	"errors"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func linuxPreparationFixture(t *testing.T, configure func(*OwnedInventoryConfig), windows ...time.Duration) (DurableStore, InventoryJobStatus, LinuxPreparationOperation, sessionruntime.PrivateDiscoveryConstruction) {
	t.Helper()
	ctx := context.Background()
	s := ownedTestStore(t)
	base := enumerationTestConfig(t, 2)
	limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 2}
	for i := range limits.Vector {
		limits.Vector[i] = 1 << 40
	}
	policy := is.InventoryLinuxConfigV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, PreparationH: 8 << 20}
	config, e := RetainedLinuxAcquisitionConfig(*base.Enumeration, 1<<30, limits, policy)
	if e != nil {
		t.Fatal(e)
	}
	if configure != nil {
		configure(&config)
	}
	_, st := enumerationRun(t, s, config)
	_, raw, e := s.headContext(ctx, st.RunID)
	if e != nil {
		t.Fatal(e)
	}
	_, _, member, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, s.Root, st.RunID, raw, 0, 0)
	if e != nil || !found {
		t.Fatal(e)
	}
	selected, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: config.Scope, Profile: "gopls", EnvironmentReference: "cli"})
	if e != nil {
		t.Fatal(e)
	}
	window := 10 * time.Second
	if len(windows) == 1 {
		window = windows[0]
	}
	end := time.Now().Add(window)
	c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{member}, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/not-executed/provider", Dir: config.Scope, Env: []string{}}}, NewStarter: func() (sessionruntime.Starter, error) {
		t.Fatal("provider factory invoked")
		return nil, errors.New("forbidden")
	}}
	op, e := s.BeginLinuxPreparation(ctx, st.RunID, st.Head, end)
	if e != nil {
		t.Fatal("begin", e)
	}
	return s, st, op, c
}

func TestRetainedLinuxFreshProofOriginalDeadline(t *testing.T) {
	ctx := context.Background()
	s, st, op, c := linuxPreparationFixture(t, nil, 3*time.Second)
	c, e := op.Prepare(ctx, c, nil, nil)
	if e != nil {
		t.Fatal(e)
	}
	proof, _, e := op.reserveNativeClaim(ctx)
	if e != nil {
		t.Fatal("fresh original claim", e)
	}
	names := func() []string {
		entries, e := os.ReadDir(s.Directory)
		if e != nil {
			t.Fatal(e)
		}
		var out []string
		for _, entry := range entries {
			out = append(out, entry.Name())
		}
		return out
	}
	before := names()
	// This issuer has no clock injection. Await the ORIGINAL lease boundary,
	// not an arbitrary sleep, a renewed deadline, or a forged expired receipt.
	expired, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	<-expired.Done()
	if _, e = is.InventoryLinuxNativePermitFromCommitV1(ctx, proof, op.state.permit); e == nil {
		t.Fatal("expired original operation issued native authority")
	}
	if !reflect.DeepEqual(before, names()) {
		t.Fatal("expired proof created child namespace")
	}
	status, e := s.JobStatus(ctx, st.RunID)
	if e != nil || status.Status != "PARTIAL_UNCERTAIN" || status.Native == nil {
		t.Fatal("expired spent claim lost inspection", status, e)
	}
}

func TestRetainedLinuxConfigurationRefusals(t *testing.T) {
	base := enumerationTestConfig(t, 1)
	limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 2}
	for i := range limits.Vector {
		limits.Vector[i] = 1 << 40
	}
	valid := is.InventoryLinuxConfigV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, PreparationH: 8 << 20}
	for _, name := range []string{"legacy-policy", "backend", "arm64", "zero-export", "control-short", "overflow"} {
		t.Run(name, func(t *testing.T) {
			p := valid
			switch name {
			case "legacy-policy":
				p.Version = "legacy"
			case "backend":
				p.Backend = "darwin"
			case "arm64":
				p.Target = "linux/arm64"
			case "zero-export":
				p.ExportAttempts = 0
			case "control-short":
				p.PreparationH = is.InventoryLinuxPreparationControlH - 1
			case "overflow":
				p.PreparationH = ^uint64(0)
			}
			if _, e := RetainedLinuxAcquisitionConfig(*base.Enumeration, 1<<30, limits, p); e == nil {
				t.Fatal("invalid configuration admitted")
			}
		})
	}
}

func TestRetainedLinuxPreparationRejectsUnattestedReceipt(t *testing.T) {
	for _, consume := range []string{"never", "account-only", "failed-consume"} {
		t.Run(consume, func(t *testing.T) {
			ctx := context.Background()
			s, _, op, c := linuxPreparationFixture(t, nil)
			if consume != "never" {
				use := ctx
				if consume == "failed-consume" {
					cancelled, cancel := context.WithCancel(ctx)
					cancel()
					use = cancelled
				}
				_, err := op.state.permit.Consume(use)
				if (err != nil) != (consume == "failed-consume") {
					t.Fatal(err)
				}
			}
			// Forge a syntactically valid PREPARED receipt and real store CAS, but never
			// invoke the funded freeze owned by the independent preparation permit.
			q, ok := is.OrdinaryLinuxConstructionQuoteV1(c, 1, managedprocess.PrivateProviderStderrReadLimit)
			if !ok {
				t.Fatal("quote")
			}
			c.OrdinaryLinuxPolicy = q
			m, runtime := is.PrivateDiscoveryConstructionIdentityV2(c)
			source, e := publication.StoreObject(s.Root, "inventory-linux-preparation-", op.state.raw)
			if e != nil {
				t.Fatal(e)
			}
			h := op.state.head
			l := *h.Linux
			r := *l.Preparation
			r.Stage = "PREPARED"
			r.Source = source
			r.MemberDigest = m
			r.RuntimeFingerprint = runtime
			r.Quote = q
			l.Preparation = &r
			h.Linux = &l
			h.Packets++
			raw, e := s.change(ctx, op.state.raw, h)
			if e != nil {
				t.Fatal("syntactically valid forged receipt", e)
			}
			op.state.head, op.state.raw, op.state.construction = h, raw, c
			op.state.prepared.Store(true)
			permit, _, e := op.ReserveNative(ctx)
			if e == nil || permit != (is.InventoryNativePermitV1{}) {
				t.Fatal("stored receipt replaced funded live freeze", e)
			}
		})
	}
}

func TestRetainedLinuxPreparationConcurrent(t *testing.T) {
	ctx := context.Background()
	s, st, op, c := linuxPreparationFixture(t, nil)
	c.Start.Process.Env = nil
	var wg sync.WaitGroup
	var prepares, natives, ambient atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := op.Prepare(ctx, c, nil, func() []string { ambient.Add(1); return []string{"FROZEN=yes"} }); e == nil {
				prepares.Add(1)
			}
		}()
	}
	wg.Wait()
	if prepares.Load() != 1 || ambient.Load() != 1 {
		t.Fatal("preparation duplicated", prepares.Load(), ambient.Load())
	}
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, e := op.ReserveNative(ctx); e == nil {
				natives.Add(1)
			}
		}()
	}
	wg.Wait()
	if natives.Load() != 1 {
		t.Fatal("native permit count", natives.Load())
	}
	status, e := s.JobStatus(ctx, st.RunID)
	if e != nil || status.Linux == nil || status.Linux.Preparation.Stage != "NATIVE" || status.Acquisition == nil || status.Acquisition.Slot.Disposition != "UNCERTAIN_SPENT" || status.Status != "PARTIAL_UNCERTAIN" {
		t.Fatal("inspect native claim", status, e)
	}
}

func TestRetainedLinuxPreparationSubstitution(t *testing.T) {
	for _, name := range []string{"environment", "quote", "receipt"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s, _, op, c := linuxPreparationFixture(t, nil)
			c.Start.Process.Env = []string{"FROZEN=before"}
			c, e := op.Prepare(ctx, c, nil, nil)
			if e != nil {
				t.Fatal(e)
			}
			h := op.state.head
			l := *h.Linux
			r := *l.Preparation
			switch name {
			case "environment":
				c.Start.Process.Env = []string{"FROZEN=after"}
				q, ok := is.OrdinaryLinuxConstructionQuoteV1(c, 1, managedprocess.PrivateProviderStderrReadLimit)
				if !ok {
					t.Fatal("quote")
				}
				c.OrdinaryLinuxPolicy = q
				r.Quote = q
				r.MemberDigest, r.RuntimeFingerprint = is.PrivateDiscoveryConstructionIdentityV2(c)
			case "quote":
				q, ok := is.OrdinaryLinuxConstructionQuoteV1(c, 2, managedprocess.PrivateProviderStderrReadLimit)
				if !ok {
					t.Fatal("quote")
				}
				c.OrdinaryLinuxPolicy = q
				r.Quote = q
				r.MemberDigest, r.RuntimeFingerprint = is.PrivateDiscoveryConstructionIdentityV2(c)
			case "receipt":
				source, err := publication.StoreObject(s.Root, "inventory-linux-preparation-", []byte("not the committed preparation"))
				if err != nil {
					t.Fatal(err)
				}
				r.Source = source
			}
			l.Preparation = &r
			h.Linux = &l
			raw, e := s.change(ctx, op.state.raw, h)
			if e != nil {
				t.Fatal("syntactically valid substitution", e)
			}
			op.state.head, op.state.raw, op.state.construction = h, raw, c
			permit, _, e := op.ReserveNative(ctx)
			if e == nil || permit != (is.InventoryNativePermitV1{}) {
				t.Fatal("substitution issued native authority", e)
			}
		})
	}
}

func TestRetainedLinuxPreparationPreEffectRefusals(t *testing.T) {
	for _, name := range []string{"arguments", "environment", "profile", "deadline", "wrong-policy", "cancelled", "expired-context", "identity-underfunded"} {
		t.Run(name, func(t *testing.T) {
			configure := func(c *OwnedInventoryConfig) {
				if name == "identity-underfunded" {
					c.LinuxPolicy.PreparationH = is.InventoryLinuxPreparationControlH
				}
			}
			s, st, op, c := linuxPreparationFixture(t, configure)
			ctx := context.Background()
			profile := []string(nil)
			switch name {
			case "arguments":
				c.Start.Process.Args = make([]string, 129)
			case "environment":
				c.Start.Process.Env = make([]string, 257)
			case "profile":
				profile = make([]string, 257)
			case "deadline":
				c.Deadline = c.Deadline.Add(time.Second)
			case "wrong-policy":
				c.OrdinaryLinuxPolicy.Request.Version = "legacy"
			case "expired-context":
				expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
				ctx = expired
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			_, before, e := s.headContext(context.Background(), st.RunID)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = op.Prepare(ctx, c, profile, func() []string { t.Fatal("ambient on explicit environment or invalid shape"); return nil }); e == nil {
				t.Fatal("invalid preparation accepted")
			}
			if _, _, e = op.ReserveNative(context.Background()); e == nil {
				t.Fatal("failed preparation became native authority")
			}
			_, after, e := s.headContext(context.Background(), st.RunID)
			if e != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("refusal changed committed debit", e)
			}
		})
	}
}

func TestRetainedLinuxNativeUnderfundingPreservesPreparation(t *testing.T) {
	_, allocation, ok := is.InventoryRetainedBatchQuoteV1(16)
	if !ok {
		t.Fatal("quote")
	}
	for i, n := range allocation {
		if n == 0 {
			continue
		}
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			s, st, op, c := linuxPreparationFixture(t, func(c *OwnedInventoryConfig) {
				pv, _ := is.InventoryLinuxPreparationVectorV1(c.LinuxPolicy.PreparationH)
				c.AcquisitionLimits.Vector[i] = pv[i] + n - 1
			})
			ctx := context.Background()
			if _, e := op.Prepare(ctx, c, nil, nil); e != nil {
				t.Fatal("prepare", e)
			}
			_, before, e := s.headContext(ctx, st.RunID)
			if e != nil {
				t.Fatal(e)
			}
			_, _, e = op.ReserveNative(ctx)
			var short *InventoryBudgetShortfall
			if !errors.As(e, &short) || short.Budget.Currency != fmt.Sprintf("NATIVE_VECTOR_%02d", i) {
				t.Fatal("missing explicit shortfall", e)
			}
			_, after, e := s.headContext(ctx, st.RunID)
			if e != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("underfunding changed head", e)
			}
		})
	}
}

// No process, pipe, FIFO or provider executes: only temporary owned-store files.
func TestRetainedLinuxPreparationCommittedPermit(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "inherit", true: "empty"}[explicit], func(t *testing.T) {
			ctx := context.Background()
			s := ownedTestStore(t)
			base := enumerationTestConfig(t, 2)
			limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 2}
			for i := range limits.Vector {
				limits.Vector[i] = 1 << 40
			}
			policy := is.InventoryLinuxConfigV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, PreparationH: 8 << 20}
			config, e := RetainedLinuxAcquisitionConfig(*base.Enumeration, 1<<30, limits, policy)
			if e != nil {
				t.Fatal("config", e)
			}
			_, st := enumerationRun(t, s, config)
			h, raw, e := s.headContext(ctx, st.RunID)
			if e != nil {
				t.Fatal(e)
			}
			_, _, member, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, s.Root, st.RunID, raw, 0, 0)
			if e != nil || !found {
				t.Fatal("member", e)
			}
			selected, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: config.Scope, Profile: "gopls", EnvironmentReference: "cli"})
			if e != nil {
				t.Fatal(e)
			}
			end := time.Now().Add(10 * time.Second)
			factories, ambientCalls := 0, 0
			c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{member}, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/not-executed/provider", Dir: config.Scope}}, NewStarter: func() (sessionruntime.Starter, error) { factories++; return nil, errors.New("factory forbidden") }}
			if explicit {
				c.Start.Process.Env = []string{}
			}
			ambient := []string{"FROZEN=before"}
			op, e := s.BeginLinuxPreparation(ctx, st.RunID, st.Head, end)
			if e != nil {
				t.Fatal("begin", e)
			}
			claimed, claimedRaw, e := s.headContext(ctx, st.RunID)
			if e != nil || claimed.Used != h.Used+policy.PreparationH || claimed.Packets != h.Packets+1 {
				t.Fatal("committed debit", claimed, e)
			}
			if _, e = s.BeginLinuxPreparation(ctx, st.RunID, st.Head, end); e == nil {
				t.Fatal("stale preparation accepted")
			}
			frozen, e := op.Prepare(ctx, c, []string{"PROFILE=last"}, func() []string {
				ambientCalls++
				current, currentRaw, err := s.headContext(ctx, st.RunID)
				if err != nil || current.Used != claimed.Used || !reflect.DeepEqual(currentRaw, claimedRaw) {
					t.Fatal("ambient before committed funding", err)
				}
				return ambient
			})
			if e != nil {
				t.Fatal("prepare", e)
			}
			want := []string{"FROZEN=before", "PROFILE=last"}
			wantCalls := 1
			if explicit {
				want = []string{"PROFILE=last"}
				wantCalls = 0
			}
			ambient[0] = "FROZEN=after"
			if !reflect.DeepEqual(frozen.Start.Process.Env, want) || ambientCalls != wantCalls {
				t.Fatal("environment not frozen", frozen.Start.Process.Env, ambientCalls)
			}
			preparedStatus, e := s.JobStatus(ctx, st.RunID)
			if e != nil || preparedStatus.Linux == nil || preparedStatus.Linux.Preparation.Stage != "PREPARED" || preparedStatus.Enumeration == nil || !preparedStatus.Enumeration.DenominatorComplete || preparedStatus.NextOperationBudget == nil {
				t.Fatal("prepared inspection unavailable", preparedStatus, e)
			}
			if _, e = op.Prepare(ctx, c, nil, func() []string { t.Fatal("replayed ambient"); return nil }); e == nil {
				t.Fatal("prepare replay")
			}
			permit, actual, e := op.ReserveNative(ctx)
			if e != nil || permit == (is.InventoryNativePermitV1{}) {
				t.Fatal("independent native permit", e)
			}
			if !reflect.DeepEqual(actual.Start.Process.Env, want) || factories != 0 {
				t.Fatal("factory or environment changed", factories)
			}
			after, afterRaw, e := s.headContext(ctx, st.RunID)
			if e != nil {
				t.Fatal("native head", e)
			}
			batch, _, ok := is.InventoryRetainedBatchQuoteV1(16)
			if !ok || after.Used != h.Used+policy.PreparationH+batch+actual.OrdinaryLinuxPolicy.H || after.Packets != h.Packets+3 {
				t.Fatal("absolute debit", after.Used, after.Packets)
			}
			entriesBefore, e := os.ReadDir(s.Root.Path())
			if e != nil {
				t.Fatal(e)
			}
			wrong := actual
			wrong.Start.Process.Env = []string{"SUBSTITUTED=yes"}
			if _, e = is.OpenInventoryFundedDiscoveryV1(ctx, permit, wrong); e == nil {
				t.Fatal("substituted construction opened child")
			}
			if _, e = is.OpenInventoryFundedDiscoveryV1(ctx, permit, actual); e == nil {
				t.Fatal("consumed permit reopened child")
			}
			entriesAfter, e := os.ReadDir(s.Root.Path())
			if e != nil || len(entriesAfter) != len(entriesBefore) {
				t.Fatal("child namespace effect", e)
			}
			for i := range entriesBefore {
				if entriesBefore[i].Name() != entriesAfter[i].Name() {
					t.Fatal("child namespace changed")
				}
			}
			if _, _, e = op.ReserveNative(ctx); e == nil {
				t.Fatal("native replay")
			}
			_, unchanged, e := s.headContext(ctx, st.RunID)
			if e != nil || !reflect.DeepEqual(afterRaw, unchanged) || factories != 0 {
				t.Fatal("replay effects", e)
			}
		})
	}
}
