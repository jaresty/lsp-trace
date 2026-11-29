//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"strings"
	"testing"
	"time"
)

// A stored-history adversary fixture, NOT a native completion receipt. It uses
// a no-original UNSUPPORTED disposition, actual canonical file CAS, and the real
// independent permit consumer. It never creates a live-original/result token.
func retainedHistoryFixture(t *testing.T, configure ...func(*OwnedInventoryConfig)) (DurableStore, durableInventoryHead, []byte) {
	t.Helper()
	ctx := context.Background()
	s := ownedTestStore(t)
	base := enumerationTestConfig(t, 3)
	limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 4}
	for i := range limits.Vector {
		limits.Vector[i] = 1 << 40
	}
	config, e := RetainedAcquisitionConfig(*base.Enumeration, 1<<40, limits)
	if e != nil {
		t.Fatal(e)
	}
	if len(configure) == 1 {
		configure[0](&config)
	}
	_, st := enumerationRun(t, s, config)
	h, old, e := s.headContext(ctx, st.RunID)
	if e != nil {
		t.Fatal(e)
	}
	next := historyClaim(t, s, h, old)
	raw, e := encodeInventoryHead(next)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, raw)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = is.InventoryNativePermitFromCommitV1(ctx, proof); e != nil {
		t.Fatal("first genuine permit", e)
	}
	a := *next.Acquisition
	evidence := is.InventoryRetainedBatchEvidenceV1{Schema: "lsp-trace.inventory-retained-batch.v1", RunID: h.RunID, ParentHead: cat.NativeDigestV3(raw), Denominator: a.Denominator, BatchOrdinal: 0, Unknown: true, ReservationBefore: old, ReservationClaim: raw, Families: []is.InventoryRetainedFamilyV1{{Family: "SYMBOLS", URI: a.Slot.URI, Disposition: "UNSUPPORTED", Ordinal: 0}}}
	record := retainedBatchRecord{Schema: "lsp-trace.inventory-retained-prefix.v1", RunID: h.RunID, Index: 0, Evidence: evidence}
	body, e := json.Marshal(record)
	if e != nil {
		t.Fatal(e)
	}
	ref, e := publication.StoreObject(s.Root, "inventory-retained-batch-", body)
	if e != nil {
		t.Fatal(e)
	}
	a.HistoryBytes, a.HistoryObjects, _ = is.InventoryRetainedRecordFootprintV1(ref.Bytes, evidence)
	a.Prefix = ref
	a.Retained = 1
	a.Next.Member++
	a.Next.Ordinal = 1
	a.Slot = nil
	a.Unknown = true
	next.Acquisition = &a
	next.Native = nil
	next.Status = "PARTIAL"
	next.Deadline = 0
	next.TaskID = ""
	terminal, e := encodeInventoryHead(next)
	if e != nil {
		t.Fatal(e)
	}
	if e = is.InventoryRetainedTerminalShapeV1(record, ref, terminal, 3); e != nil {
		t.Fatal("valid stored terminal shape only", e)
	}
	if _, e = s.change(ctx, raw, next); e != nil {
		t.Fatal("stored terminal fixture", e)
	}
	current, bytes, e := s.headContext(ctx, h.RunID)
	if e != nil {
		t.Fatal(e)
	}
	return s, current, bytes
}

// Deliberately bypass parent policy to test the independent boundary itself.
func historyClaim(t *testing.T, s DurableStore, h durableInventoryHead, old []byte) durableInventoryHead {
	t.Helper()
	ctx := context.Background()
	c, e := s.ownedConfig(h)
	if e != nil {
		t.Fatal(e)
	}
	a := InventoryRetainedAcquisition{Denominator: "sha256:" + h.Enumeration.Last, Next: InventoryAcquisitionCursor{Family: "SYMBOLS"}, BatchQueries: 16}
	if h.Acquisition != nil {
		a = *h.Acquisition
	}
	si, mi, m, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, s.Root, h.RunID, old, a.Next.Segment, a.Next.Member)
	if e != nil || !found {
		t.Fatal("fixture member", e)
	}
	selector, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: c.Scope, Profile: "gopls", EnvironmentReference: "cli"})
	if e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(10 * time.Second)
	construction := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{m}, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: deadline, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selector), LanguageID: "go", Deadline: deadline, Process: managedprocess.Spec{Path: "/never-executed/provider", Dir: c.Scope}}}
	members, runtime := is.PrivateDiscoveryConstructionIdentityV2(construction)
	budget, v, e := retainedBatchFunding(h, c)
	if e != nil {
		t.Fatal("fixture funding", e)
	}
	hq, hv, ok := is.InventoryRetainedHistoryQuoteV1(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects)
	if !ok {
		t.Fatal("history quote")
	}
	a.HistoryH += hq
	for i, n := range hv {
		a.HistoryVector[i] += n
	}
	index := int(a.Batches)
	parent := cat.NativeDigestV3(old)
	profile := is.NewInventoryNativeProfileV1()
	a.Next = InventoryAcquisitionCursor{Segment: si, Member: mi, Family: "SYMBOLS", Ordinal: a.Next.Ordinal}
	a.Slot = &InventoryAcquisitionSlot{Cursor: a.Next, ParentHead: parent, Denominator: a.Denominator, URI: m.URI, Disposition: "CLAIMED"}
	a.Batches++
	for i, n := range v {
		a.Charged[i] += n
	}
	binding := is.PrivateDiscoveryBindingV2{Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: cat.NativeDigestV3([]byte("inventory-retained-plan.v1/" + h.RunID + "/" + h.Enumeration.Last)), DenominatorDigest: a.Denominator, MemberDigest: members, Workspace: c.Scope, RuntimeFingerprint: runtime, Ordinal: index, Deadline: deadline, Limits: profile.Limits}
	h.Native = &is.InventoryNativeClaimV1{Schema: "lsp-trace.inventory-native-claim.v3", RunID: h.RunID, ParentHead: parent, ChildNamespace: is.InventoryNamespaceV1("native", h.RunID, index), Policy: h.Enumeration.Policy + "/" + h.State.ID, Ordinal: index, Binding: binding, Members: []sessionruntime.PrivateDiscoveryMember{m}, Profile: profile, Allocated: profile.Allocation, Outcome: "CLAIMED"}
	h.Acquisition = &a
	h.Phase = "RetainedAcquisition"
	h.Status = "CLAIMED"
	h.Deadline = deadline.UnixNano()
	h.TaskID, e = newDurableID()
	if e != nil {
		t.Fatal(e)
	}
	h.Used += budget.Required
	h.Work = h.Used * 32
	h.Packets++
	return h
}

func historyAppendUnsupported(t *testing.T, s DurableStore, h durableInventoryHead, old []byte) (durableInventoryHead, []byte) {
	t.Helper()
	ctx := context.Background()
	next := historyClaim(t, s, h, old)
	raw, e := encodeInventoryHead(next)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, raw)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = is.InventoryNativePermitFromCommitV1(ctx, proof); e != nil {
		t.Fatal("valid prefix before second fixture batch", e)
	}
	a := *next.Acquisition
	ev := is.InventoryRetainedBatchEvidenceV1{Schema: "lsp-trace.inventory-retained-batch.v1", RunID: h.RunID, ParentHead: cat.NativeDigestV3(raw), Denominator: a.Denominator, BatchOrdinal: int(a.Retained), Unknown: true, ReservationBefore: old, ReservationClaim: raw, Families: []is.InventoryRetainedFamilyV1{{Family: "SYMBOLS", URI: a.Slot.URI, Disposition: "UNSUPPORTED", Ordinal: a.Next.Ordinal}}}
	record := retainedBatchRecord{Schema: "lsp-trace.inventory-retained-prefix.v1", RunID: h.RunID, Index: a.Retained, Previous: a.Prefix, Evidence: ev}
	body, e := json.Marshal(record)
	if e != nil {
		t.Fatal(e)
	}
	ref, e := publication.StoreObject(s.Root, "inventory-retained-batch-", body)
	if e != nil {
		t.Fatal(e)
	}
	n, o, _ := is.InventoryRetainedRecordFootprintV1(ref.Bytes, ev)
	a.HistoryBytes += n
	a.HistoryObjects += o
	a.Prefix = ref
	a.Retained++
	a.Done = a.Retained == 3
	a.Next.Member++
	a.Next.Ordinal++
	a.Slot = nil
	a.Unknown = true
	next.Acquisition = &a
	next.Native = nil
	next.Status = "PARTIAL"
	next.Deadline = 0
	next.TaskID = ""
	terminal, e := encodeInventoryHead(next)
	if e != nil {
		t.Fatal(e)
	}
	if e = is.InventoryRetainedTerminalShapeV1(record, ref, terminal, 3); e != nil {
		t.Fatal("second terminal shape only", e)
	}
	if _, e = s.change(ctx, raw, next); e != nil {
		t.Fatal(e)
	}
	return next, terminal
}

// Actual canonical CAS intentionally bypasses owner validation. These are
// UNSUPPORTED stored-history fixtures, not minted native originals.
func TestRetainedInspectionAbsoluteOrigin(t *testing.T) {
	for _, kind := range []string{"valid", "shifted-H", "shifted-packets", "bad-work", "bad-limit", "bad-vector"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, h, old := retainedHistoryFixture(t)
			body, e := publication.ReadObject(s.Root, "inventory-retained-batch-", h.Acquisition.Prefix)
			if e != nil {
				t.Fatal(e)
			}
			var record retainedBatchRecord
			if json.Unmarshal(body, &record) != nil {
				t.Fatal("record")
			}
			var genesis, claim durableInventoryHead
			if decodeInventoryHead(record.Evidence.ReservationBefore, &genesis) != nil || decodeInventoryHead(record.Evidence.ReservationClaim, &claim) != nil {
				t.Fatal("fixture heads")
			}
			shift := func(v *durableInventoryHead) {
				switch kind {
				case "shifted-H":
					v.Used--
					v.Work = v.Used * 32
				case "shifted-packets":
					v.Packets--
				}
			}
			shift(&genesis)
			shift(&claim)
			shift(&h)
			record.Evidence.ReservationBefore, e = encodeInventoryHead(genesis)
			if e != nil {
				t.Fatal(e)
			}
			claim.Native.ParentHead = cat.NativeDigestV3(record.Evidence.ReservationBefore)
			claim.Acquisition.Slot.ParentHead = claim.Native.ParentHead
			record.Evidence.ReservationClaim, e = encodeInventoryHead(claim)
			if e != nil {
				t.Fatal(e)
			}
			record.Evidence.ParentHead = cat.NativeDigestV3(record.Evidence.ReservationClaim)
			body, e = json.Marshal(record)
			if e != nil {
				t.Fatal(e)
			}
			ref, e := publication.StoreObject(s.Root, "inventory-retained-batch-", body)
			if e != nil {
				t.Fatal(e)
			}
			a := *h.Acquisition
			a.Prefix = ref
			a.HistoryBytes, a.HistoryObjects, _ = is.InventoryRetainedRecordFootprintV1(ref.Bytes, record.Evidence)
			h.Acquisition = &a
			switch kind {
			case "bad-work":
				h.Work--
			case "bad-limit":
				h.Limit--
			case "bad-vector":
				a.Charged[1]--
			}
			if kind != "valid" && kind != "bad-limit" && h.completionValid() {
				t.Fatal("owner must reject adversarial predecessor")
			}
			before, e := encodeInventoryHead(h)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, before); e != nil {
				t.Fatal("publish forged predecessor", e)
			}
			q, v, ok := is.InventoryRetainedInspectionQuoteV1(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects)
			if !ok {
				t.Fatal("quote")
			}
			next := h
			b := a
			nonce, e := newDurableID()
			if e != nil {
				t.Fatal(e)
			}
			end := time.Now().Add(15 * time.Second)
			b.Inspection = &is.InventoryRetainedInspectionClaimV1{ParentHead: cat.NativeDigestV3(before), Nonce: nonce, Prefix: b.Prefix, Requested: ref, Deadline: end.UnixNano()}
			b.HistoryH += q
			for i, n := range v {
				b.HistoryVector[i] += n
				b.Charged[i] += n
			}
			next.Acquisition = &b
			next.Status = "INSPECTING"
			next.TaskID = nonce
			next.Deadline = end.UnixNano()
			next.Used += q
			next.Work = next.Used * 32
			next.Packets++
			after, e := encodeInventoryHead(next)
			if e != nil {
				t.Fatal(e)
			}
			proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), before, after)
			if e != nil {
				t.Fatal("fresh inspection CAS", e)
			}
			result, e := is.VerifyRetainedInspectionFromCommitV1(ctx, proof)
			if kind == "valid" {
				if e != nil {
					t.Fatal("valid independent inspection", e)
				}
				if _, _, e = result.Take(ctx, s.Root, after); e != nil {
					t.Fatal(e)
				}
			} else if e == nil {
				t.Fatal("independent inspection accepted invalid absolute origin", kind)
			}
			if _, e = is.VerifyRetainedInspectionFromCommitV1(ctx, proof); e == nil {
				t.Fatal("inspection proof replay")
			}
			persisted, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, s.Root, inventoryHeadName(h.RunID), int64(len(after)))
			if e != nil || string(persisted) != string(after) {
				t.Fatal("failure refunded/rewrote claim", e)
			}
		})
	}
}

func TestRetainedProductionInspection(t *testing.T) {
	s, h, old := retainedHistoryFixture(t)
	// Only UNSUPPORTED stored evidence: no original token is manufactured.
	body, e := publication.ReadObject(s.Root, "inventory-retained-batch-", h.Acquisition.Prefix)
	if e != nil {
		t.Fatal(e)
	}
	var record retainedBatchRecord
	if json.Unmarshal(body, &record) != nil {
		t.Fatal("fixture record")
	}
	var claim durableInventoryHead
	if decodeInventoryHead(record.Evidence.ReservationClaim, &claim) != nil {
		t.Fatal("fixture claim")
	}
	claim.Deadline = time.Now().Add(-time.Hour).UnixNano()
	claim.Native.Binding.Deadline = time.Unix(0, claim.Deadline)
	record.Evidence.ReservationClaim, e = encodeInventoryHead(claim)
	if e != nil {
		t.Fatal(e)
	}
	record.Evidence.ParentHead = cat.NativeDigestV3(record.Evidence.ReservationClaim)
	body, e = json.Marshal(record)
	if e != nil {
		t.Fatal(e)
	}
	ref, e := publication.StoreObject(s.Root, "inventory-retained-batch-", body)
	if e != nil {
		t.Fatal(e)
	}
	a := *h.Acquisition
	a.Prefix = ref
	a.HistoryBytes, a.HistoryObjects, _ = is.InventoryRetainedRecordFootprintV1(ref.Bytes, record.Evidence)
	h.Acquisition = &a
	if _, e = s.change(context.Background(), old, h); e != nil {
		t.Fatal(e)
	}
	if e = s.Root.Close(); e != nil {
		t.Fatal(e)
	}
	fresh, e := publication.OpenRoot(s.Directory)
	if e != nil {
		t.Fatal(e)
	}
	defer fresh.Close()
	s = DurableStore{Root: fresh, Directory: s.Directory}
	h, old, e = s.headContext(context.Background(), h.RunID)
	if e != nil {
		t.Fatal(e)
	}
	data, e := s.InspectRetainedAcquisition(context.Background(), h.RunID, cat.NativeDigestV3(old), h.Acquisition.Prefix)
	if e != nil {
		t.Fatal("funded production inspection unavailable", e)
	}
	next, raw, e := s.headContext(context.Background(), h.RunID)
	if e != nil || next.Acquisition.Next != h.Acquisition.Next || next.Sequence != 0 || next.Acquisition.Retained != h.Acquisition.Retained || next.Acquisition.Inspections != 1 || next.Used <= h.Used || data.Evidence.RunID != h.RunID || data.Record != h.Acquisition.Prefix {
		t.Fatal("inspection progression", e)
	}
	if _, e = s.InspectRetainedAcquisition(context.Background(), h.RunID, cat.NativeDigestV3(old), h.Acquisition.Prefix); e == nil {
		t.Fatal("stale processing head accepted")
	}
	if _, e = s.InspectRetainedAcquisition(context.Background(), h.RunID, cat.NativeDigestV3(raw), h.Acquisition.Prefix); e != nil {
		t.Fatal("second inspection cannot verify first inspection receipt", e)
	}
	next, raw, e = s.headContext(context.Background(), h.RunID)
	if e != nil {
		t.Fatal(e)
	}
	next, raw = historyAppendUnsupported(t, s, next, raw)
	next, raw = historyAppendUnsupported(t, s, next, raw)
	if !next.Acquisition.Done {
		t.Fatal("fixture not completed")
	}
	data, e = s.InspectRetainedAcquisition(context.Background(), h.RunID, cat.NativeDigestV3(raw), publication.StoredObject{})
	if e != nil || !data.Previous.Valid() {
		t.Fatal("completed prefix inspection", e)
	}
	st, e := s.JobStatus(context.Background(), h.RunID)
	if e != nil || st.InspectionBudget == nil || st.NextOperationBudget != nil {
		t.Fatal("completed prefix lacks inspection operation", e)
	}
}

func TestRetainedInspectionBudgetPausedPrefix(t *testing.T) {
	s, h, _ := retainedHistoryFixture(t, func(c *OwnedInventoryConfig) { c.AcquisitionLimits.MaxOperations = 1 })
	if e := s.Root.Close(); e != nil {
		t.Fatal(e)
	}
	root, e := publication.OpenRoot(s.Directory)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	s.Root = root
	st, e := s.JobStatus(context.Background(), h.RunID)
	if e != nil || st.NextOperationBudget == nil || st.NextOperationBudget.Shortfall == 0 || st.InspectionBudget == nil || st.InspectionBudget.Shortfall != 0 {
		t.Fatal("paused prefix not inspectable", e)
	}
	if _, e = s.InspectRetainedAcquisition(context.Background(), h.RunID, st.Head, publication.StoredObject{}); e != nil {
		t.Fatal("paused-prefix production inspection", e)
	}
}

func TestRetainedInspectionRefusalsRemainCharged(t *testing.T) {
	for _, name := range []string{"foreign-run", "stale-head", "foreign-record", "rollback-prefix"} {
		t.Run(name, func(t *testing.T) {
			s, h, old := retainedHistoryFixture(t)
			run, head, ref := h.RunID, cat.NativeDigestV3(old), h.Acquisition.Prefix
			switch name {
			case "foreign-run":
				run = strings.Repeat("0", 64)
			case "stale-head":
				head = "sha256:" + strings.Repeat("0", 64)
			case "foreign-record":
				ref.ID = strings.Repeat("0", 64)
			case "rollback-prefix":
				a := *h.Acquisition
				a.Next.Member = 0
				a.Next.Ordinal = 0
				h.Acquisition = &a
				// Canonical file CAS deliberately bypasses owner shape, as in the H1 cases.
				// Keep Ordinal structurally plausible so production admission reaches verifier.
				a.Next.Ordinal = 1
				raw, _ := encodeInventoryHead(h)
				if _, e := publication.CommitBoundFile(context.Background(), s.Root, inventoryHeadName(run), old, raw); e != nil {
					t.Fatal(e)
				}
				old = raw
				head = cat.NativeDigestV3(raw)
			}
			_, e := s.InspectRetainedAcquisition(context.Background(), run, head, ref)
			if e == nil {
				t.Fatal("invalid inspection admitted")
			}
			after, raw, e := s.headContext(context.Background(), h.RunID)
			if e != nil {
				t.Fatal(e)
			}
			if name == "foreign-run" || name == "stale-head" {
				if string(raw) != string(old) {
					t.Fatal("preflight changed head")
				}
			} else {
				if after.Used <= h.Used || after.Acquisition.Inspection == nil || after.Status != "INSPECTING" || after.Acquisition.Next != h.Acquisition.Next {
					t.Fatal("failed inspection refunded or advanced cursor")
				}
				st, e := s.JobStatus(context.Background(), h.RunID)
				if e != nil || st.Status != "PARTIAL_UNCERTAIN" {
					t.Fatal("failure not visibly uncertain-spent", e)
				}
			}
		})
	}
}
func TestRetainedInspectionBudgetBeforeEffects(t *testing.T) {
	for _, currency := range []int{-1, 0, 1, 2, 3, 4, 7, 8, 9, 13} {
		t.Run(fmt.Sprint(currency), func(t *testing.T) {
			s, h, old := retainedHistoryFixture(t, func(c *OwnedInventoryConfig) {
				q, v, _ := is.InventoryRetainedBatchQuoteV1(16)
				if currency >= 0 {
					c.AcquisitionLimits.Vector[currency] = v[currency]
				} else {
					for j := 0; j < 3; j++ {
						raw, _ := json.Marshal(c)
						base, _ := ownedCreationQuote(len(raw))
						c.BudgetBytes = base + enumerationFixed + scopejob.BatchBytes + q + 1
					}
				}
			})
			_, e := s.InspectRetainedAcquisition(context.Background(), h.RunID, cat.NativeDigestV3(old), h.Acquisition.Prefix)
			var short *InventoryBudgetShortfall
			if !errors.As(e, &short) {
				t.Fatal("missing pre-effect shortfall", e)
			}
			_, got, e := s.headContext(context.Background(), h.RunID)
			if e != nil || string(got) != string(old) {
				t.Fatal("unfunded inspection mutated head", e)
			}
		})
	}
}

func TestRetainedHistoryFundingAndInspectionRefusal(t *testing.T) {
	ctx := context.Background()
	s, h, old := retainedHistoryFixture(t)
	c, e := s.ownedConfig(h)
	if e != nil {
		t.Fatal(e)
	}
	hq, hv, ok := is.InventoryRetainedHistoryQuoteV1(h.Acquisition.Retained, h.Acquisition.HistoryBytes, h.Acquisition.HistoryObjects)
	if !ok || hq == 0 {
		t.Fatal("missing history quote")
	}
	q, v, _ := is.InventoryRetainedBatchQuoteV1(16)
	t.Logf("funded history footprint: records=%d bytes=%d objects=%d additional_H=%d vector=%v; native_conversion_H=%d", h.Acquisition.Retained, h.Acquisition.HistoryBytes, h.Acquisition.HistoryObjects, hq, hv, q)
	low := h
	low.Limit = h.Used + q
	_, _, e = retainedBatchFunding(low, c)
	var short *InventoryBudgetShortfall
	if !errors.As(e, &short) || short.Budget.Shortfall != hq || short.Budget.Currency != "H_LOGICAL_BYTES" {
		t.Fatal("history H borrowed from native capacity", e)
	}
	for i, n := range hv {
		if n == 0 {
			continue
		}
		limited := c
		limits := *c.AcquisitionLimits
		limits.Vector[i] = h.Acquisition.Charged[i] + v[i]
		limited.AcquisitionLimits = &limits
		_, _, e = retainedBatchFunding(h, limited)
		if !errors.As(e, &short) || short.Budget.Currency != fmt.Sprintf("NATIVE_VECTOR_%02d", i) || short.Budget.Shortfall != n {
			t.Fatal("history coordinate was free", i, e)
		}
	}
	for _, i := range []int{5, 6, 10, 11, 12, 13} {
		if hv[i] != 0 {
			t.Fatal("history granted provider/output authority", i)
		}
	}
	for _, tuple := range [][3]uint64{{0, 1, 1}, {1, 0, 1}, {1, ^uint64(0), 1}, {1, 1, ^uint64(0)}, {^uint64(0), 1, ^uint64(0)}} {
		if _, _, ok := is.InventoryRetainedHistoryQuoteV1(tuple[0], tuple[1], tuple[2]); ok {
			t.Fatal("invalid/overflow quote", tuple)
		}
	}
	status, e := s.JobStatus(ctx, h.RunID)
	if e != nil || status.Head != cat.NativeDigestV3(old) || status.AcquisitionVerification != "UNVERIFIED_REQUIRES_FUNDED_PREFIX_CHECK" {
		t.Fatal("status claimed uncharged verification", e)
	}
	if _, e = s.InspectRetainedAcquisition(ctx, h.RunID, "", h.Acquisition.Prefix); e == nil {
		t.Fatal("unfunded inspection admitted")
	}
	// A real fresh publication proof that omits only the history charge cannot
	// authorize a prefix read or provider. Encoding remains structurally valid.
	next := historyClaim(t, s, h, old)
	next.Used -= hq
	next.Work = next.Used * 32
	next.Acquisition.HistoryH -= hq
	for i, n := range hv {
		next.Acquisition.HistoryVector[i] -= n
		next.Acquisition.Charged[i] -= n
	}
	raw, e := encodeInventoryHead(next)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, raw)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = is.InventoryNativePermitFromCommitV1(ctx, proof); e == nil {
		t.Fatal("unfunded fresh-CAS history admitted")
	}
}

func TestRetainedHistoryImmutableGrantBeforeReads(t *testing.T) {
	ctx := context.Background()
	s, h, old := retainedHistoryFixture(t)
	next := historyClaim(t, s, h, old)
	c, e := s.ownedConfig(h)
	if e != nil {
		t.Fatal(e)
	}
	limits := *c.AcquisitionLimits
	limits.MaxOperations++
	c.AcquisitionLimits = &limits
	body, e := json.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	if len(body) != h.State.Bytes {
		t.Fatal("fixture must preserve accounting byte lengths")
	}
	ref, e := publication.StoreObject(s.Root, "inventory-owned-config-", body)
	if e != nil {
		t.Fatal(e)
	}
	next.State = ref
	en := *next.Enumeration
	en.Config = ref
	next.Enumeration = &en
	next.Native.Policy = en.Policy + "/" + ref.ID
	if !next.completionValid() {
		t.Fatal("counterexample must remain a structurally valid charged head")
	}
	raw, e := encodeInventoryHead(next)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, raw)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = is.InventoryNativePermitFromCommitV1(ctx, proof); e == nil {
		t.Fatal("fresh proof rebound immutable grant/config")
	}
}

func TestRetainedHistoryFreshCASAuthority(t *testing.T) {
	for _, name := range []string{"valid-next", "valid-two", "broken-continuity", "truncated-chain", "rollback", "skip", "missing-prefix", "wrong-run", "wrong-batch", "nonterminating-tail", "duplicate-family", "wrong-ordinal", "wrong-uri", "wrong-head", "forged-observed", "truncated-envelope", "declared-byte-underflow", "declared-byte-excess", "declared-object-excess", "original-request", "original-generation", "original-source", "original-session"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s, h, old := retainedHistoryFixture(t)
			if name == "valid-two" || name == "broken-continuity" || name == "truncated-chain" {
				h, old = historyAppendUnsupported(t, s, h, old)
			}
			valid := strings.HasPrefix(name, "valid")
			if !valid {
				switch name {
				case "declared-byte-underflow":
					h.Acquisition.HistoryBytes = uint64(h.Acquisition.Prefix.Bytes - 1)
				case "declared-byte-excess":
					h.Acquisition.HistoryBytes++
				case "declared-object-excess":
					h.Acquisition.HistoryObjects++
				case "rollback":
					h.Acquisition.Next.Member--
				case "skip":
					h.Acquisition.Next.Member++
				case "missing-prefix":
					h.Acquisition.Prefix.ID = cat.NativeDigestV3([]byte("missing retained object"))[7:]
				default:
					body, e := publication.ReadObject(s.Root, "inventory-retained-batch-", h.Acquisition.Prefix)
					if e != nil {
						t.Fatal(e)
					}
					var record retainedBatchRecord
					if json.Unmarshal(body, &record) != nil {
						t.Fatal("fixture record")
					}
					oldBytes, oldObjects, _ := is.InventoryRetainedRecordFootprintV1(len(body), record.Evidence)
					switch name {
					case "truncated-chain":
						record.Previous = publication.StoredObject{}
					case "broken-continuity":
						var before, claim durableInventoryHead
						if decodeInventoryHead(record.Evidence.ReservationBefore, &before) != nil || decodeInventoryHead(record.Evidence.ReservationClaim, &claim) != nil {
							t.Fatal("fixture headers")
						}
						before.Acquisition.Unknown = false
						record.Evidence.ReservationBefore, e = encodeInventoryHead(before)
						if e != nil {
							t.Fatal(e)
						}
						claim.Acquisition.Unknown = false
						claim.Native.ParentHead = cat.NativeDigestV3(record.Evidence.ReservationBefore)
						claim.Acquisition.Slot.ParentHead = claim.Native.ParentHead
						record.Evidence.ReservationClaim, e = encodeInventoryHead(claim)
						if e != nil {
							t.Fatal(e)
						}
						record.Evidence.ParentHead = cat.NativeDigestV3(record.Evidence.ReservationClaim)
					case "original-request", "original-generation", "original-source", "original-session":
						// Deliberately inconsistent stored bytes for negative validation only;
						// no native original/result token is manufactured or accepted.
						var claim durableInventoryHead
						if decodeInventoryHead(record.Evidence.ReservationClaim, &claim) != nil {
							t.Fatal("claim")
						}
						uri := record.Evidence.Families[0].URI
						supply := map[string]any{"URI": uri, "SessionID": "negative-fixture", "Generation": uint64(1), "DocumentVersion": 1, "Content": []byte{}}
						source := map[string]any{"URI": uri, "Version": 1, "SHA256": cat.NativeDigestV3(nil)}
						params, _ := json.Marshal(map[string]any{"textDocument": map[string]string{"uri": uri}})
						pair := map[string]any{"Method": "textDocument/documentSymbol", "SessionID": "negative-fixture", "Generation": uint64(1), "Key": map[string]uint64{"ID": 1, "Generation": 1}, "Source": source, "Params": json.RawMessage(params), "Result": json.RawMessage("[]")}
						if name == "original-source" {
							source["SHA256"] = cat.NativeDigestV3([]byte("wrong"))
						}
						if name == "original-session" {
							supply["SessionID"] = "wrong-session"
						}
						artifact, _ := json.Marshal(map[string]any{"Schema": "lsp-trace.retained-method-original.v1", "Workspace": claim.Native.Binding.Workspace, "Deadline": claim.Native.Binding.Deadline, "Metadata": map[string]any{}, "Supply": supply, "Pair": pair})
						original, e := publication.StoreObject(s.Root, "inventory-retained-original-", artifact)
						if e != nil {
							t.Fatal(e)
						}
						f := &record.Evidence.Families[0]
						f.Original = original
						f.Disposition = "OBSERVED_EMPTY"
						f.RequestID = 1
						f.Generation = 1
						if name == "original-request" {
							f.RequestID = 2
						}
						if name == "original-generation" {
							f.Generation = 2
						}
						record.Evidence.Unknown = false
						h.Acquisition.Unknown = false
					case "wrong-run":
						record.RunID = "wrong-run"
					case "wrong-batch":
						record.Index++
					case "nonterminating-tail":
						record.Previous = h.Acquisition.Prefix
					case "duplicate-family":
						f := record.Evidence.Families[0]
						f.Ordinal++
						record.Evidence.Families = append(record.Evidence.Families, f)
						h.Acquisition.Next.Ordinal++
					case "wrong-ordinal":
						record.Evidence.Families[0].Ordinal = 7
						h.Acquisition.Next.Ordinal = 8
					case "wrong-uri":
						record.Evidence.Families[0].URI = "file:///wrong.go"
					case "wrong-head":
						record.Evidence.ParentHead = cat.NativeDigestV3([]byte("wrong claimed head"))
					case "forged-observed":
						record.Evidence.Families[0].Disposition = "OBSERVED_EMPTY"
						record.Evidence.Unknown = false
					case "truncated-envelope":
						record.Evidence.ReservationBefore = nil
					}
					body, e = json.Marshal(record)
					if e != nil {
						t.Fatal(e)
					}
					ref, e := publication.StoreObject(s.Root, "inventory-retained-batch-", body)
					if e != nil {
						t.Fatal(e)
					}
					h.Acquisition.Prefix = ref
					n, o, _ := is.InventoryRetainedRecordFootprintV1(ref.Bytes, record.Evidence)
					h.Acquisition.HistoryBytes = h.Acquisition.HistoryBytes - oldBytes + n
					h.Acquisition.HistoryObjects = h.Acquisition.HistoryObjects - oldObjects + o
				}
				changed, e := encodeInventoryHead(h)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, changed); e != nil {
					t.Fatal(e)
				}
				old = changed
			}
			next := historyClaim(t, s, h, old)
			raw, e := encodeInventoryHead(next)
			if e != nil {
				t.Fatal(e)
			}
			proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, raw)
			if e != nil {
				t.Fatal(e)
			}
			permit, e := is.InventoryNativePermitFromCommitV1(ctx, proof)
			if valid {
				if e != nil || permit == (is.InventoryNativePermitV1{}) {
					t.Fatal("valid next rejected", e)
				}
			} else if e == nil {
				t.Fatal("fresh CAS authorized invalid retained prefix", name)
			}
			if !valid {
				spent, _, err := s.headContext(ctx, h.RunID)
				if err != nil || spent.Status != "CLAIMED" || spent.Acquisition.HistoryH == 0 || spent.Used != next.Used {
					t.Fatal("failed verification refunded or lost charged claim", err)
				}
				if _, err = is.InventoryNativePermitFromCommitV1(ctx, proof); err == nil {
					t.Fatal("consumed verification proof replayed")
				}
			}
		})
	}
}
