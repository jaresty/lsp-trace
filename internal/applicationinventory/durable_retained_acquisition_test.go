//go:build darwin || linux

package applicationinventory

import (
	"context"
	"errors"
	is "lsp-trace/internal/inventorysuccessor"
	"reflect"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/publication"
)

func TestRetainedAcquisitionCursorAndOriginalBindings(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	ref := publication.StoredObject{ID: strings.Repeat("b", 64), Bytes: 10}
	cursor := InventoryAcquisitionCursor{Segment: 1, Member: 7, Symbol: 2, Family: "OUTGOING", Ordinal: 4}
	original := InventoryRetainedOriginal{Request: ref, Source: ref, Evidence: ref, Query: "callHierarchy/outgoingCalls", URI: "file:///work/second.go", Generation: "generation-2", RequestID: 17, Cursor: cursor}
	slot := InventoryAcquisitionSlot{Cursor: cursor, ParentHead: digest, Denominator: digest, URI: original.URI, Generation: original.Generation, Disposition: "OBSERVED", Original: &original}
	if !slot.valid() {
		t.Fatal("fourth ordinal with second-segment original bindings rejected")
	}
	for _, name := range []string{"request", "source", "evidence", "generation", "ordinal", "uri"} {
		t.Run(name, func(t *testing.T) {
			broken := original
			s := slot
			s.Original = &broken
			switch name {
			case "request":
				broken.Request = publication.StoredObject{}
			case "source":
				broken.Source = publication.StoredObject{}
			case "evidence":
				broken.Evidence = publication.StoredObject{}
			case "generation":
				broken.Generation = "another-generation"
			case "ordinal":
				broken.Cursor.Ordinal++
			case "uri":
				broken.URI = "file:///work/other.go"
			}
			if s.valid() {
				t.Fatal("mismatched or absent original binding accepted")
			}
		})
	}
	for _, disposition := range []string{"CLAIMED", "UNCERTAIN_SPENT", "UNSUPPORTED", "UNAVAILABLE"} {
		s := slot
		s.Disposition, s.Original = disposition, nil
		if !s.valid() {
			t.Fatalf("terminal/no-evidence disposition %s rejected", disposition)
		}
		s.Original = &original
		if s.valid() {
			t.Fatalf("invented evidence accepted for %s", disposition)
		}
	}
	for _, disposition := range []string{"OBSERVED", "OBSERVED_EMPTY"} {
		s := slot
		s.Disposition, s.Original = disposition, nil
		if s.valid() {
			t.Fatalf("%s without original evidence accepted", disposition)
		}
	}
	slot.Disposition, slot.Original = "UNATTEMPTED", nil
	if slot.valid() {
		t.Fatal("unattempted slot presented as a terminal observation")
	}
}

func TestFirstRetainedUnitFunding(t *testing.T) {
	h, v, ok := is.InventoryRetainedBatchQuoteV1(1)
	if !ok {
		t.Fatal("quote")
	}
	for i := -2; i < len(v); i++ {
		l := InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: v}
		head := durableInventoryHead{Limit: h}
		if i == -1 {
			head.Limit--
		} else if i >= 0 {
			l.Vector[i]--
		}
		_, charged, err := retainedBatchFunding(head, OwnedInventoryConfig{AcquisitionLimits: &l})
		if i == -2 {
			if err != nil || charged != v {
				t.Fatal("exact fit", err)
			}
			continue
		}
		var short *InventoryBudgetShortfall
		if !errors.As(err, &short) || short.Budget.Shortfall != 1 {
			t.Fatalf("coordinate %d: %v", i, err)
		}
	}
}

func TestRetainedAcquisitionReservationCustodyAndBudget(t *testing.T) {
	ctx := context.Background()
	s := ownedTestStore(t)
	base := enumerationTestConfig(t, 2)
	limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 100}
	for i := range limits.Vector {
		limits.Vector[i] = 1 << 40
	} // explicit controlled allowance, not production default
	c, err := RetainedAcquisitionConfig(*base.Enumeration, 1<<30, limits)
	if err != nil {
		t.Fatal(err)
	}
	_, st := enumerationRun(t, s, c)
	h, _, err := s.headContext(ctx, st.RunID)
	if err != nil || !retainedAcquisitionHeadValid(h) {
		t.Fatal("retention head did not survive creation and enumeration", err)
	}
	semantic := h
	semantic.Sequence = 1
	if retainedAcquisitionHeadValid(semantic) {
		t.Fatal("nonzero semantic Sequence accepted")
	}
	cursor, uri, err := s.retainedEnumerationMember(ctx, h, c, InventoryAcquisitionCursor{Family: "SYMBOLS"})
	if err != nil {
		t.Fatal(err)
	}
	slot := InventoryAcquisitionSlot{Cursor: cursor, ParentHead: st.Head, Denominator: "sha256:" + h.Enumeration.Last, URI: uri, Disposition: "CLAIMED"}
	task := strings.Repeat("d", 64)
	end := time.Now().Add(10 * time.Second)
	profile := is.NewInventoryRetentionProfileV1()
	for i := -1; i < 14; i++ {
		if i >= 0 && profile.Allocation[i] == 0 {
			continue
		}
		shortHead, shortConfig := h, c
		copyLimits := *c.AcquisitionLimits
		shortConfig.AcquisitionLimits = &copyLimits
		if i == -1 {
			shortHead.Limit = h.Used + profile.ControlBytes - 1
			shortConfig.BudgetBytes = shortHead.Limit
		} else {
			copyLimits.Vector[i] = profile.Allocation[i] - 1
		}
		before := shortHead
		_, e := prepareRetainedClaim(shortHead, shortConfig, st.Head, slot, task, end.UnixNano())
		var shortfall *InventoryBudgetShortfall
		if !errors.As(e, &shortfall) || shortfall.Budget.Shortfall != 1 {
			t.Fatalf("coordinate %d did not report exact shortfall: %v", i, e)
		}
		if !reflect.DeepEqual(before, shortHead) {
			t.Fatal("budget refusal mutated predecessor")
		}
	}
	wrongSource := slot
	wrongSource.URI = "file:///outside-frozen-selection.go"
	if _, err := s.reserveRetainedOriginal(ctx, st.RunID, st.Head, wrongSource, end); err == nil {
		t.Fatal("source outside frozen enumeration accepted")
	}
	unchanged, err := s.JobStatus(ctx, st.RunID)
	if err != nil || unchanged.Head != st.Head {
		t.Fatal("source-binding refusal changed head", err)
	}
	_, err = s.reserveRetainedOriginal(ctx, st.RunID, st.Head, slot, end)
	if err != nil {
		t.Fatal("funded reservation refused", err)
	}
	claimed, err := s.JobStatus(ctx, st.RunID)
	if err != nil || claimed.Status != "PARTIAL_UNCERTAIN" || claimed.Admissions != 0 || claimed.Acquisition == nil || claimed.Acquisition.Slot.Disposition != "UNCERTAIN_SPENT" {
		t.Fatal("claimed slot did not persist uncertainty without admission", claimed, err)
	}
	if _, err = s.reserveRetainedOriginal(ctx, st.RunID, st.Head, slot, end); err == nil {
		t.Fatal("stale head reused")
	}
	slot.ParentHead = claimed.Head
	if _, err = s.reserveRetainedOriginal(ctx, st.RunID, claimed.Head, slot, end); err == nil {
		t.Fatal("spent slot reacquired from reopened head")
	}
	after, err := s.JobStatus(ctx, st.RunID)
	if err != nil || after.Head != claimed.Head {
		t.Fatal("refused reuse changed retained head", err)
	}
}

func TestRetainedAcquisitionFrozenSecondSegment(t *testing.T) {
	ctx := context.Background()
	s := ownedTestStore(t)
	base := enumerationTestConfig(t, 140)
	limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 100}
	for i := range limits.Vector {
		limits.Vector[i] = 1 << 40
	}
	c, err := RetainedAcquisitionConfig(*base.Enumeration, 1<<30, limits)
	if err != nil {
		t.Fatal(err)
	}
	_, st := enumerationRun(t, s, c)
	h, _, err := s.headContext(ctx, st.RunID)
	if err != nil || h.Enumeration.Batches != 2 || !h.Enumeration.Closed {
		t.Fatal("controlled enumeration did not close across two segments", h.Enumeration, err)
	}
	first, firstURI, err := s.retainedEnumerationMember(ctx, h, c, InventoryAcquisitionCursor{Family: "SYMBOLS"})
	if err != nil {
		t.Fatal(err)
	}
	second, secondURI, err := s.retainedEnumerationMember(ctx, h, c, InventoryAcquisitionCursor{Segment: 1, Family: "SYMBOLS", Ordinal: 4})
	if err != nil || first.Segment != 0 || second.Segment != 1 || firstURI == secondURI || second.Ordinal != 4 {
		t.Fatal("frozen cursor collapsed the second segment or ordinal", first, second, err)
	}
	after, err := s.JobStatus(ctx, st.RunID)
	if err != nil || after.Head != st.Head || !reflect.DeepEqual(after.Enumeration, st.Enumeration) {
		t.Fatal("frozen selection inspection changed denominator", err)
	}
}

func TestRetainedAcquisitionRejectsLegacyAndSemanticState(t *testing.T) {
	a := &InventoryRetainedAcquisition{Denominator: "sha256:" + strings.Repeat("c", 64), Next: InventoryAcquisitionCursor{Family: "SYMBOLS"}}
	if !a.valid() {
		t.Fatal("initial acquisition cursor rejected")
	}
	h := durableInventoryHead{Schema: ownedHeadVersion, Acquisition: a}
	if ownedHeadValid(h) {
		t.Fatal("legacy head accepted acquisition state")
	}
	raw, err := encodeInventoryHead(h)
	if err != nil {
		t.Fatal(err)
	}
	var decoded durableInventoryHead
	if decodeInventoryHead(raw, &decoded) == nil {
		t.Fatal("legacy decoder accepted acquisition state")
	}
	h.Schema, h.Sequence = retainedAcquisitionHeadVersion, 1
	if retainedAcquisitionHeadValid(h) {
		t.Fatal("semantic admission sequence accepted in acquisition head")
	}
	a.Next.Ordinal = 3
	a.Retained = 4
	if a.valid() {
		t.Fatal("retained count ahead of spent ordinal accepted")
	}
}
