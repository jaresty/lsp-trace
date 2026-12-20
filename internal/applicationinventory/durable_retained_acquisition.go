//go:build darwin || linux

package applicationinventory

import (
	"context"
	"fmt"
	dw "lsp-trace/internal/describeworker"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"net/url"
	"path/filepath"
	"reflect"
	"time"
)

// Acquisition progress belongs to the inventory head, not to semantic Sequence.
// This format deliberately has no migration from the fixed two-admission format.
const retainedAcquisitionHeadVersion = "lsp-trace.durable-inventory-retained-head.v1"
const retainedAcquisitionConfigVersion = "lsp-trace.inventory-retained-config.v1"

// InventoryAcquisitionLimits is explicit finite caller capacity, not authority.
// There is no default larger grant and no total query-count profile (3 or 17).
// Vector coordinates retain the native owner's existing 14-currency ordering.
type OrdinaryInputPolicy struct {
	ReaderBytes                uint64 `json:",omitempty"`
	Host                       string
	ResponseLimits             dw.SuppliedResponseLimits
	CallerBytes, EvidenceBytes uint64
}

func ordinaryInputPolicy() OrdinaryInputPolicy {
	return OrdinaryInputPolicy{ReaderBytes: 3 << 20, Host: "CALLER_SUPPLIED", ResponseLimits: dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}, CallerBytes: 4 << 20, EvidenceBytes: 128 << 10}
}

// OrdinaryProviderRoute is frozen in the owned config referenced by the run head.
// Environment entries are declarations, not resolved secret values.
type OrdinaryProviderRoute struct {
	Name, Executable    string
	IsolatedEnvironment bool `json:",omitempty"`
	Args, Environment   []string
}

type OrdinaryLanguageRoute struct {
	Provider  OrdinaryProviderRoute
	Languages []string
}

type InventoryAcquisitionLimits struct {
	PartitionCursorV2      bool                    `json:",omitempty"`
	FirstFolder            bool                    `json:",omitempty"` // Fresh omitted-control Darwin, default Go route only.
	DefaultUnit            string                  `json:",omitempty"`
	AttributedInventory    bool                    `json:",omitempty"`
	PortableInventory      bool                    `json:",omitempty"`
	LocalInventory         bool                    `json:",omitempty"` // frozen only on newly created ordinary paired jobs
	CallerReview           bool                    `json:",omitempty"`
	CallerGrouping         bool                    `json:",omitempty"` // frozen only for newly created ordinary paired runs
	LanguageRoutes         []OrdinaryLanguageRoute `json:",omitempty"`
	Provider               *OrdinaryProviderRoute  `json:",omitempty"`
	OrdinaryInput          *OrdinaryInputPolicy    `json:",omitempty"`
	SelectMixedPair        bool                    `json:",omitempty"`
	PrepareFirst           bool                    `json:",omitempty"`
	MaxQueriesPerOperation uint64
	MaxOperations          uint64
	Vector                 [14]uint64
}

func (l InventoryAcquisitionLimits) valid() bool {
	return l.MaxQueriesPerOperation > 0 && l.MaxQueriesPerOperation <= 128 &&
		l.MaxOperations > 0 && l.MaxOperations <= 1<<20 && l.Vector != ([14]uint64{})
}

// RetainedAcquisitionConfig explicitly selects retention rather than M/P/S.
// Enumeration keeps its existing finite allowance; total logical capacity must
// be supplied by the caller, and is never silently increased by this constructor.
func RetainedAcquisitionConfig(c scopejob.Config, logicalBytes uint64, limits InventoryAcquisitionLimits) (OwnedInventoryConfig, error) {
	base, err := EnumerationConfig(c)
	if err != nil || logicalBytes == 0 || logicalBytes > 1<<40 || !limits.valid() {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	base.Schema = retainedAcquisitionConfigVersion
	base.BudgetBytes = logicalBytes
	if limits.SelectMixedPair && !limits.PrepareFirst && limits.OrdinaryInput == nil {
		p := ordinaryInputPolicy()
		p.ReaderBytes = 0
		limits.OrdinaryInput = &p
	}
	if limits.PrepareFirst && limits.OrdinaryInput == nil {
		p := ordinaryInputPolicy()
		limits.OrdinaryInput = &p
	}
	if limits.SelectMixedPair && !limits.PrepareFirst && limits.MaxOperations == 2 && len(limits.LanguageRoutes) > 1 {
		base.MaxAdmissions = int(limits.MaxOperations)
	}
	base.AcquisitionLimits = &limits
	if !retainedAcquisitionConfigValid(base) {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	return base, nil
}

func retainedAcquisitionConfigValid(c OwnedInventoryConfig) bool {
	if c.Schema != retainedAcquisitionConfigVersion || c.AcquisitionLimits == nil || !c.AcquisitionLimits.valid() ||
		c.BudgetBytes == 0 || c.BudgetBytes > 1<<40 || c.Enumeration == nil || c.NativeProfile != nil ||
		c.SelectedProfile != nil || c.ResumeProfile != nil || c.SemanticPolicy != nil {
		return false
	}
	if c.AcquisitionLimits.PartitionCursorV2 && !c.AcquisitionLimits.FirstFolder {
		return false
	}
	if l := c.AcquisitionLimits; l.FirstFolder && (l.DefaultUnit != is.InventoryFirstUnitV1 || (l.Provider != nil && !l.Provider.IsolatedEnvironment) || len(l.LanguageRoutes) != 0 || c.LinuxPolicy != nil) {
		return false
	}
	if l := c.AcquisitionLimits; l.DefaultUnit != "" {
		h, v, ok := is.InventoryRetainedBatchQuoteV1(1)
		if !ok || l.DefaultUnit != is.InventoryFirstUnitV1 || !scopejob.InventorySplitLedger(c.ResourcePolicy) || c.AcquisitionBytesExplicit || c.BudgetBytes != 64<<20 || h > c.BudgetBytes || l.MaxOperations != 1 || l.MaxQueriesPerOperation != 1 || l.Vector != v || l.PrepareFirst || l.SelectMixedPair || c.LinuxPolicy != nil {
			return false
		}
	}
	if c.AcquisitionLimits.AttributedInventory && !c.AcquisitionLimits.PortableInventory {
		return false
	}
	if c.AcquisitionLimits.PortableInventory && !c.AcquisitionLimits.LocalInventory {
		return false
	}
	if c.AcquisitionLimits.LocalInventory && (c.MaxAdmissions != 2 || !c.AcquisitionLimits.CallerGrouping || !c.AcquisitionLimits.CallerReview) {
		return false
	}
	legacy := ordinaryInputPolicy()
	legacy.ReaderBytes = 0
	if p := c.AcquisitionLimits.OrdinaryInput; p != nil && !(c.AcquisitionLimits.PrepareFirst && (*p == ordinaryInputPolicy() || *p == legacy) || c.AcquisitionLimits.SelectMixedPair && !c.AcquisitionLimits.PrepareFirst && c.AcquisitionLimits.MaxOperations == 2 && *p == legacy) {
		return false
	}
	if c.MaxAdmissions == 2 {
		if !c.AcquisitionLimits.SelectMixedPair || c.AcquisitionLimits.PrepareFirst || c.AcquisitionLimits.MaxOperations != 2 || len(c.AcquisitionLimits.LanguageRoutes) < 2 || c.AcquisitionLimits.OrdinaryInput == nil {
			return false
		}
		c.MaxAdmissions = 1 /* underlying metadata-only enumeration contract */
	}
	folderTraversal := scopejob.FolderTraversalPolicy(c.ResourcePolicy)
	if c.ResourcePolicy == operationFundingPolicy || scopejob.InventorySplitLedger(c.ResourcePolicy) {
		if c.Enumeration.Selection == nil || c.EnumerationLifetime != nil && (*c.EnumerationLifetime == 0 || *c.EnumerationLifetime != c.Enumeration.Budget.LogicalBytes) {
			return false
		}
		if folderTraversal && (!c.AcquisitionLimits.FirstFolder || !c.AcquisitionLimits.PartitionCursorV2) {
			return false
		}
		// Validate the underlying frozen traversal separately from the funding version.
		c.ResourcePolicy = enumerationPolicy(*c.Enumeration)
		c.EnumerationLifetime = nil
		c.AcquisitionLifetime = nil
		c.PreparedOperationOnly = false
		c.AcquisitionBytesExplicit = false
	} else if c.EnumerationLifetime != nil || c.AcquisitionBytesExplicit {
		return false
	}
	c.Schema, c.AcquisitionLimits = ownedConfigVersion, nil
	c.BudgetBytes = c.Enumeration.Budget.LogicalBytes
	return ownedConfigValidWithFolderTraversal(c, folderTraversal)
}

func retainedAcquisitionHeadValid(h durableInventoryHead) bool {
	if c := h.Candidate; c != nil {
		if (c.SealSpent && !c.Handoff.Valid()) || (c.Handoff.Valid() && (!c.Join || !c.Spent || c.Handoff.Bytes > 32768)) || h.Phase != "FirstFolderPartitionsV2" || (h.Status != "CLAIMED" && !(h.Status == "LINKED" && c.SealSpent && h.FirstFolderLink != nil)) || h.NativePrep != nil || h.TwoRange != nil || len(c.Cursor) != 71 || c.Deadline <= 0 || len(c.Options) == 0 || len(c.Options) > 8192 || (c.Debit < candidateControl || c.Debit%candidateControl != 0) || h.Used < c.Debit {
			return false
		}
		h.Used -= c.Debit
		h.Work = h.Used * 32
		h.Candidate = nil
	}
	wantsWindows := h.FolderIndexBytes != 0 && h.Enumeration != nil && h.Enumeration.Policy == scopejob.InventoryReadbackFunding
	if wantsWindows != (h.IndexWindows != nil) || wantsWindows && !h.IndexWindows.Valid(h.FolderIndexBytes, h.Enumeration.Claims) {
		return false
	}
	if h.FolderIndexBytes != 0 && (h.Phase != "FirstFolderPartitionsV2" || h.Enumeration == nil || !scopejob.ExtensionTraversal(h.Enumeration.Policy) || h.Enumeration.MetadataBytes != h.FolderIndexBytes) {
		return false
	}
	if h.Enumeration != nil && (h.Enumeration.Policy == operationFundingPolicy || scopejob.InventorySplitLedger(h.Enumeration.Policy)) && (!h.acquisitionFunded() || h.Limit > 1<<40 || h.Work != h.Used*32) {
		return false
	}
	if h.TerminalHandoff != nil {
		live := h.NativePrep == nil && h.PreparedAudit == nil && h.TerminalReceipt == nil && h.Candidate == nil && h.Phase == "FirstFolderPartitionsV2" && (h.Status == "CLAIMED" || h.Status == "LINKED") && h.TerminalHandoffEnd == 0
		if !h.TerminalHandoff.Valid() || h.TerminalHandoff.Bytes > 32768 || !live && (h.TerminalReceipt == nil || (h.TerminalHandoffEnd <= 0 && (h.NativePrep == nil || !h.NativePrep.OperationOnly || h.TerminalHandoffEnd != is.PreparedDescribeUntimedEnd && (h.TerminalHandoffEnd != 0 || h.NativePrep.Deadline != 0 || h.NativePrep.InitialClaimDeadline != 0 || h.NativePrep.OperationWindow != 0)))) || h.Status == "LINKED" && !h.TerminalHandoffSpent {
			return false
		}
		h.TerminalHandoff = nil
	} else if h.TerminalHandoffSpent || h.TerminalHandoffEnd != 0 {
		return false
	}
	h.TerminalHandoffSpent = false
	h.TerminalHandoffEnd = 0
	if a := h.PreparedAudit; a != nil {
		x, q := h.NativePrep, h.PreparedPeer
		if x == nil || q == nil || !x.Cursor.RangePricing || q.Price == nil || x.Plan.Ranges <= is.PreparedRouteThreshold() || q.Next+1 != x.Plan.Ranges || !a.Valid(x.Plan.Ranges, x.Plan.Members, x.Plan.SourceDebit) || a.Debit > h.Used || q.Spent && (a.Spent || a.Remaining != 0) {
			return false
		}
		h.Used -= a.Debit
		h.Work = h.Used * 32
		h.PreparedAudit = nil
		if r := h.TerminalReceipt; r != nil {
			if !q.Spent || q.Price.Looking || !r.Valid() || r.Bytes > is.FolderRangePrefixMax || q.Price.Source != x.Plan.SourceDebit {
				return false
			}
			h.TerminalReceipt = nil
		}
	} else if h.TerminalReceipt != nil {
		return false
	}
	if q := h.PreparedPeer; q != nil {
		x := h.NativePrep
		if x == nil || (q.Price != nil) != x.Cursor.RangePricing || x.Stage != "PREPARED" || len(x.Options) == 0 || !q.Valid(x.Plan.Ranges, x.Plan.SourceDebit) || q.Debit > h.Used {
			return false
		}
		h.Used -= q.Debit
		h.Work = h.Used * 32
		h.PreparedPeer = nil
	}
	if x := h.NativePrep; x != nil {
		if h.Enumeration == nil || !x.accounting(h.Enumeration.Config.Bytes) || h.TwoRange != nil || h.Phase != "FirstFolderPartitionsV2" || (h.Status != "CLAIMED" && !(h.Status == "LINKED" && h.FirstFolderLink != nil)) || h.IndexWindows == nil || x.Plan.Ranges <= is.PreparedRouteThreshold() || !x.validDeadlines() || x.Plan.SourceDebit > x.Debit || x.Debit > h.Used || x.Cursor.Rows > x.Plan.Regular || x.Cursor.SourceSpend > x.Plan.SourceDebit || (x.Stage != "READY" && x.Stage != "SPENT" && x.Stage != "PREPARED") || ((x.Stage == "PREPARED") != (x.Cursor.Rows == x.Plan.Regular)) {
			return false
		}
		h.Used -= x.Debit
		h.Work = 32 * h.Used
		h.NativePrep = nil
	}
	if h.TwoRange != nil {
		x := h.TwoRange
		if h.Phase != "FirstFolderPartitionsV2" || !x.valid() || h.Used < x.Debit {
			return false
		}
		if x.Audit != nil {
			if h.Used-x.Debit < x.Audit.Spend {
				return false
			}
			h.Used -= x.Audit.Spend
		}
		h.Used -= x.Debit
		h.Work = h.Used * 32
		h.TwoRange = nil
	}
	if h.Phase == "FirstFolderPartitionsV2" {
		if l := h.FirstFolderLink; l != nil {
			if h.Status != "LINKED" || h.Packets < 2 || !validDurableID(l.RunID) || !validDurableID(l.TaskID) || len(l.Producer) != 71 || len(l.ControllerHead) != 71 || l.ControllerCharge[2] == 0 {
				return false
			}
			h.Packets--
			h.FirstFolderLink = nil
			h.Status = "CLAIMED"
		}
		if h.Enumeration == nil {
			return false
		}
		debit, ok := is.FolderPartitionDebit(h.Enumeration.Policy, h.Enumeration.MetadataBytes)
		if h.FolderIndexBytes != 0 {
			debit, ok = is.IndexedOwnerDebit(h.Enumeration.Policy, h.Enumeration.Claims, h.Enumeration.ReadbackReserved, h.FolderIndexBytes)
			debit, ok = h.IndexWindows.AddPageDebit(debit, ok)
			h.FolderIndexBytes = 0
			h.IndexWindows = nil
		}
		if !ok || h.Status != "CLAIMED" || !validDurableID(h.TaskID) || h.Packets == 0 || h.Used < debit {
			return false
		}
		pred := h.TaskID
		h.Status = "READY"
		h.TaskID = ""
		h.Phase = "ReadyForAcquisition"
		h.Packets--
		h.Used -= debit
		h.Work = h.Used * 32
		b, e := encodeInventoryHead(h)
		return e == nil && cat.NativeDigestV3(b) == "sha256:"+pred && retainedAcquisitionHeadValid(h)
	}
	if h.Phase == "FirstFolderDiscovery" {
		return firstFolderHeadValid(h)
	}
	if h.FirstFolderLink != nil {
		return false
	}
	if h.MixedDescribe != nil {
		return mixedDescribeValid(h)
	}
	if h.RetainedInput != nil {
		return retainedPreparerHeadValid(h)
	}
	if m := h.MixedAdmission; m != nil {
		paid, _, ok := m.Charges()
		if !ok || h.Schema != retainedAcquisitionHeadVersion || h.Phase != "RetainedAcquisition" || h.OrdinaryReader != nil || h.RetainedInput != nil || h.Sequence != 1 || h.Input != m.Admission || h.OutputBytes != m.EvidenceBytes || h.Work != 32*h.Used || h.Used < paid || h.Packets < 2 || h.Acquisition == nil || h.Acquisition.Batches > 2 || h.Acquisition.Retained < 1 || h.Acquisition.Inspections != 0 || h.Acquisition.Inspection != nil {
			return false
		}
		var prior durableInventoryHead
		if decodeInventoryHead(m.Before, &prior) != nil || prior.MixedAdmission != nil || prior.RetainedInput != nil || prior.RunID != h.RunID || prior.State != h.State || prior.Acquisition == nil || prior.Acquisition.Prefix != m.Claim.Prefix || prior.Acquisition.Retained != 1 || prior.Acquisition.Done || prior.Acquisition.Batches != 1 || !retainedAcquisitionHeadValid(prior) || m.Claim.RunID != h.RunID || m.Claim.Denominator != prior.Acquisition.Denominator || m.Claim.Ordinal >= prior.Acquisition.Next.Ordinal {
			return false
		}
		// Reconstruct the exact admitted boundary from the frozen terminal and
		// recorded stage debits. Its digest, not the pre-admission terminal's
		// digest, must fund the second native claim.
		prior.MixedAdmission, prior.Input, prior.Sequence, prior.OutputBytes = m, m.Admission, 1, m.EvidenceBytes
		prior.Used += paid
		prior.Work, prior.Packets = 32*prior.Used, prior.Packets+2
		if h.Acquisition.Batches == 1 && !reflect.DeepEqual(h, prior) {
			return false
		}
		if h.Native != nil {
			boundary, err := encodeInventoryHead(prior)
			if err != nil || h.Native.Ordinal != 1 || h.Native.ParentHead != cat.NativeDigestV3(boundary) {
				return false
			}
		}
		h.MixedAdmission = nil
		h.Input = publication.StoredObject{}
		h.OutputBytes = 0
		h.Sequence = 0
		h.Used -= paid
		h.Work = 32 * h.Used
		h.Packets -= 2
	}
	if h.Schema != retainedAcquisitionHeadVersion {
		return false
	}
	if h.Phase == "Creating" {
		return ownedCreationValid(h)
	}
	if h.Creation != nil || h.Enumeration == nil || !enumerationHeadValid(h) || !validDurableID(h.RunID) ||
		!h.State.Valid() || h.State.Bytes > ownedConfigMaxBytes || h.Issued <= 0 || h.Limit == 0 ||
		h.Limit > 1<<40 || h.Used < ownedCreateMinimum || h.acquisitionUsed() > h.Limit || h.Work != h.Used*32 ||
		h.Packets == 0 || h.Packets > 1<<20 {
		return false
	}
	switch h.Phase {
	case "Enumerating", "EnumerationPartial", "ReadyForAcquisition":
		if h.Acquisition != nil {
			return false
		}
	case "RetainedAcquisition":
		if h.Acquisition == nil || !h.Acquisition.valid() || h.Acquisition.Denominator != "sha256:"+h.Enumeration.Last {
			return false
		}
		if h.Status != "PARTIAL" && h.Status != "CLAIMED" && h.Status != "INSPECTING" {
			return false
		}
		if (h.Status == "CLAIMED") != (h.Acquisition.Slot != nil && h.Acquisition.Slot.Disposition == "CLAIMED") {
			return false
		}
	default:
		return false
	}
	if h.Acquisition != nil && ((h.Status == "INSPECTING") != (h.Acquisition.Inspection != nil)) {
		return false
	}
	if h.Status == "CLAIMED" || h.Status == "INSPECTING" {
		if !validDurableID(h.TaskID) || h.Deadline < 0 || h.Deadline == 0 && h.Phase != "Enumerating" {
			return false
		}
	} else if h.TaskID != "" || h.Deadline != 0 {
		return false
	}
	baseUsed, err := ownedCreationQuote(h.State.Bytes)
	if err != nil {
		return false
	}
	basePackets := uint64(1) + uint64(h.Enumeration.Claims)*2
	if h.Enumeration.Claims != 0 {
		baseUsed += enumerationFixed + uint64(h.Enumeration.Claims)*scopejob.InventoryBatchBytes(h.Enumeration.Policy)
		basePackets++
	}
	if h.Acquisition != nil {
		a := h.Acquisition
		profile := is.NewInventoryRetentionProfileV1()
		if a.Operations+a.Batches == 0 || a.Operations > 1<<20 || a.Operations > (^uint64(0)-baseUsed)/profile.ControlBytes {
			return false
		}
		baseUsed += a.Operations * profile.ControlBytes
		basePackets += a.Operations
		if a.Inspections > ^uint64(0)-basePackets {
			return false
		}
		basePackets += a.Inspections
		if a.Inspection != nil {
			if basePackets == ^uint64(0) || a.Slot != nil || h.Native != nil || a.Inspection.Deadline != h.Deadline || a.Inspection.Nonce != h.TaskID || a.Inspection.Prefix != a.Prefix || !inventoryAcquisitionDigest(a.Inspection.ParentHead) {
				return false
			}
			basePackets++
		}
		var batchVector [14]uint64
		if a.Batches != 0 {
			q, v, ok := is.InventoryRetainedBatchQuoteV1(a.BatchQueries)
			if !ok || a.Batches > 1<<20 || a.Batches > (^uint64(0)-baseUsed)/q {
				return false
			}
			baseUsed += a.Batches * q
			basePackets += a.Batches
			for i, cost := range v {
				if cost != 0 && a.Batches > ^uint64(0)/cost {
					return false
				}
				batchVector[i] = a.Batches * cost
			}
		} else if a.BatchQueries != 0 {
			return false
		}
		chargeBase := scopejob.InventoryAcquisitionUsed(h.Enumeration.Policy, h.State.Bytes, h.Enumeration.Claims, baseUsed)
		if a.HistoryH > h.Limit || chargeBase > h.Limit-a.HistoryH || a.HistoryH > ^uint64(0)-baseUsed {
			return false
		}
		baseUsed += a.HistoryH
		for i, n := range a.HistoryVector {
			if n > ^uint64(0)-batchVector[i] {
				return false
			}
			batchVector[i] += n
		}
		for i, cost := range profile.Allocation {
			if cost != 0 && a.Operations > (^uint64(0)-batchVector[i])/cost || a.Charged[i] != a.Operations*cost+batchVector[i] {
				return false
			}
		}
	}
	if h.Used != baseUsed || h.Packets != basePackets {
		return false
	}
	// Whitelist the entire head: semantic state, Native/Selected tokens, Sequence
	// and publication state must remain zero instead of being projected away.
	expected := durableInventoryHead{Schema: h.Schema, RunID: h.RunID, TaskID: h.TaskID,
		Phase: h.Phase, Status: h.Status, State: h.State, Issued: h.Issued, Deadline: h.Deadline,
		Used: h.Used, Work: h.Work, Packets: h.Packets, Limit: h.Limit,
		Enumeration: h.Enumeration, Acquisition: h.Acquisition, Native: h.Native}
	if h.Native != nil {
		if h.Status != "CLAIMED" || h.Acquisition == nil || h.Acquisition.Batches == 0 || !h.Native.Valid() || h.Native.Schema != "lsp-trace.inventory-native-claim.v3" || h.Native.Ordinal != int(h.Acquisition.Batches-1) || h.Native.Outcome != "CLAIMED" || h.Native.Binding.Deadline.UnixNano() != h.Deadline || h.Native.RunID != h.RunID || h.Native.ParentHead != h.Acquisition.Slot.ParentHead {
			return false
		}
	}
	return reflect.DeepEqual(h, expected)
}

// InventoryAcquisitionCursor identifies the next slot in the frozen enumeration.
// Segment/Member address enumeration records (including excluded records), while
// Symbol addresses the deterministic preorder of returned DocumentSymbols.
// Family is SYMBOLS, D, R, INCOMING or OUTGOING; ordinal never resets at a file
// boundary and is independent of the number of semantic admissions.
type InventoryAcquisitionCursor struct {
	Segment, Member, Symbol int
	Family                  string
	Ordinal                 uint64
}

func (c InventoryAcquisitionCursor) valid() bool {
	if c.Segment < 0 || c.Member < 0 || c.Symbol < 0 {
		return false
	}
	switch c.Family {
	case "SYMBOLS":
		return c.Symbol == 0
	case "D", "R", "INCOMING", "OUTGOING":
		return true
	default:
		return false
	}
}

// InventoryRetainedOriginal is a reference to immutable original evidence, not a
// reconstructed issuance token. Request and source objects must be read back by
// the retention owner before committing this reference. A selector alone never
// authorizes conversion, another provider request, or semantic admission.
type InventoryRetainedOriginal struct {
	Request, Source, Evidence publication.StoredObject
	Query, URI, Generation    string
	RequestID                 uint64
	Cursor                    InventoryAcquisitionCursor
}

func (r InventoryRetainedOriginal) valid() bool {
	return r.Cursor.valid() && r.Query != "" && len(r.Query) <= 256 &&
		r.URI != "" && len(r.URI) <= 8192 && r.Generation != "" && len(r.Generation) <= 256 &&
		r.RequestID != 0 && r.Request.Valid() && r.Source.Valid() && r.Evidence.Valid()
}

// InventoryAcquisitionSlot is persisted before effects. CLAIMED is never a
// resumable capability: a reopening observer reports UNCERTAIN_SPENT and cannot
// issue this slot again. Empty is observed evidence, not an absent reference.
type InventoryAcquisitionSlot struct {
	Cursor                  InventoryAcquisitionCursor
	ParentHead, Denominator string
	URI, Generation         string
	Disposition             string
	Original                *InventoryRetainedOriginal `json:",omitempty"`
}

func (s InventoryAcquisitionSlot) valid() bool {
	if !s.Cursor.valid() || !inventoryAcquisitionDigest(s.ParentHead) ||
		!inventoryAcquisitionDigest(s.Denominator) || s.URI == "" || len(s.URI) > 8192 ||
		len(s.Generation) > 256 {
		return false
	}
	switch s.Disposition {
	case "CLAIMED", "UNCERTAIN_SPENT", "UNSUPPORTED", "UNAVAILABLE":
		return s.Original == nil
	case "OBSERVED", "OBSERVED_EMPTY":
		return s.Original != nil && s.Original.valid() && s.Original.Cursor == s.Cursor &&
			s.Original.URI == s.URI && s.Original.Generation == s.Generation
	default:
		// UNATTEMPTED is represented by Next, never by a completed slot.
		return false
	}
}

func inventoryAcquisitionDigest(s string) bool {
	return len(s) == 71 && s[:7] == "sha256:" && validDurableID(s[7:])
}

// InventoryRetainedAcquisition is the acquisition portion of the existing head.
// Prefix references immutable retained records in the owned object store. It is
// not another journal: only the inventory head CAS publishes a new prefix.
// The in-flight slot and prefix coexist so interruption cannot erase prior work.
type InventoryRetainedAcquisition struct {
	Denominator                            string
	Next                                   InventoryAcquisitionCursor
	Prefix                                 publication.StoredObject
	Retained                               uint64
	Operations                             uint64
	Charged                                [14]uint64
	Slot                                   *InventoryAcquisitionSlot `json:",omitempty"`
	Batches, BatchQueries                  uint64
	Unknown, Done                          bool
	HistoryBytes, HistoryObjects, HistoryH uint64
	HistoryVector                          [14]uint64
	Inspections                            uint64                                 `json:",omitempty"`
	Inspection                             *is.InventoryRetainedInspectionClaimV1 `json:",omitempty"`
}

// Shape only, not cursor authority. Status/preflight do not replay history for
// free. The fresh-CAS successor must charge and reconstruct the retained chain
// before this stored Next can authorize provider effects.
func (a InventoryRetainedAcquisition) valid() bool {
	if !inventoryAcquisitionDigest(a.Denominator) || !a.Next.valid() ||
		(a.Retained == 0) != (a.Prefix == (publication.StoredObject{})) ||
		a.Retained > a.Next.Ordinal || a.Inspections > ^uint64(0)-a.Retained {
		return false
	}
	if a.Retained != 0 && !a.Prefix.Valid() {
		return false
	}
	if a.Slot == nil {
		return true
	}
	return a.Slot.valid() && a.Slot.Denominator == a.Denominator &&
		a.Slot.Cursor == a.Next
}

// prepareRetainedClaim is the effect-free transition shared by the durable owner
// and its focused accounting guards. Quotes are owner-selected, never supplied
// by the CLI. The returned proof of publication (not this value) will fund the
// original converter. All currencies are checked before any state is changed.
func prepareRetainedClaim(h durableInventoryHead, c OwnedInventoryConfig, expected string, slot InventoryAcquisitionSlot, task string, deadline int64) (durableInventoryHead, error) {
	bad := func() (durableInventoryHead, error) { return durableInventoryHead{}, ErrDurableInventory }
	if !retainedAcquisitionHeadValid(h) || !retainedAcquisitionConfigValid(c) || h.Limit != c.BudgetBytes ||
		(h.Phase != "ReadyForAcquisition" && h.Phase != "RetainedAcquisition") ||
		(h.Status != "READY" && h.Status != "PARTIAL") || !inventoryAcquisitionDigest(expected) ||
		!validDurableID(task) || deadline <= 0 || slot.ParentHead != expected || slot.Disposition != "CLAIMED" ||
		slot.Original != nil || !slot.valid() || slot.Denominator != "sha256:"+h.Enumeration.Last {
		return bad()
	}
	a := InventoryRetainedAcquisition{Denominator: slot.Denominator, Next: slot.Cursor}
	if h.Acquisition == nil && (slot.Cursor.Ordinal != 0 || slot.Cursor.Symbol != 0 || slot.Cursor.Family != "SYMBOLS") {
		return bad()
	}
	if h.Acquisition != nil {
		a = *h.Acquisition
	}
	if a.Slot != nil || a.Next != slot.Cursor || a.Operations >= c.AcquisitionLimits.MaxOperations {
		return bad()
	}
	profile := is.NewInventoryRetentionProfileV1()
	q, ok := quoteInventoryOperation("retain-original", "H_LOGICAL_BYTES", h.acquisitionUsed(), h.Limit, profile.ControlBytes)
	if !ok {
		return bad()
	}
	if err := q.requireFunding(); err != nil {
		return durableInventoryHead{}, err
	}
	charged := a.Charged
	for i, cost := range profile.Allocation {
		q, ok := quoteInventoryOperation("retain-original", fmt.Sprintf("NATIVE_VECTOR_%02d", i), charged[i], c.AcquisitionLimits.Vector[i], cost)
		if !ok {
			return bad()
		}
		if err := q.requireFunding(); err != nil {
			return durableInventoryHead{}, err
		}
		charged[i] += cost // checked above, including no wrap at the limit
	}
	if h.Packets == 1<<20 {
		return bad()
	}
	a.Operations++
	a.Charged = charged
	copy := slot
	a.Slot = &copy
	h.Acquisition = &a
	h.Phase, h.Status, h.TaskID, h.Deadline = "RetainedAcquisition", "CLAIMED", task, deadline
	h.Used += profile.ControlBytes
	h.Work = h.Used * 32
	h.Packets++
	if !retainedAcquisitionHeadValid(h) {
		return bad()
	}
	return h, nil
}

// reserveRetainedOriginal persists the spent slot in the existing head before
// conversion. It does not mint runtime originals. Its fresh one-shot CAS proof
// must be consumed by the original-retention owner; reopening the stored head
// never recreates that proof. A lost proof leaves the slot uncertain-spent.
func (s DurableStore) reserveRetainedOriginal(ctx context.Context, run, expected string, slot InventoryAcquisitionSlot, deadline time.Time) (publication.BoundFileCommit, error) {
	if ctx == nil || ctx.Err() != nil || !time.Now().Before(deadline) || time.Until(deadline) > 15*time.Second {
		return publication.BoundFileCommit{}, ErrDurableInventory
	}
	h, old, err := s.headContext(ctx, run)
	if err != nil || cat.NativeDigestV3(old) != expected {
		return publication.BoundFileCommit{}, ErrDurableInventory
	}
	c, err := s.ownedConfig(h)
	if err != nil {
		return publication.BoundFileCommit{}, err
	}
	if _, err := s.inspectEnumeration(ctx, h); err != nil {
		return publication.BoundFileCommit{}, err
	}
	start := InventoryAcquisitionCursor{Family: "SYMBOLS"}
	if h.Acquisition != nil {
		start = h.Acquisition.Next
	}
	cursor, uri, err := s.retainedEnumerationMember(ctx, h, c, start)
	if err != nil || cursor != slot.Cursor || uri != slot.URI {
		return publication.BoundFileCommit{}, ErrDurableInventory
	}
	task, err := newDurableID()
	if err != nil {
		return publication.BoundFileCommit{}, err
	}
	next, err := prepareRetainedClaim(h, c, expected, slot, task, deadline.UnixNano())
	if err != nil {
		return publication.BoundFileCommit{}, err
	}
	raw, err := encodeInventoryHead(next)
	if err != nil || len(raw) > inventoryHeadLimit(next) {
		return publication.BoundFileCommit{}, ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	return publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), old, raw)
}

// Reconstruct from frozen segments, never from current directory contents. The
// existing enumeration bounds limit this read; excluded/unknown records remain
// in the denominator and are not converted into successful empty observations.
func (s DurableStore) retainedEnumerationMember(ctx context.Context, h durableInventoryHead, c OwnedInventoryConfig, start InventoryAcquisitionCursor) (InventoryAcquisitionCursor, string, error) {
	if h.Enumeration == nil || !h.Enumeration.Closed || c.Enumeration == nil || !start.valid() {
		return InventoryAcquisitionCursor{}, "", ErrDurableInventory
	}
	previous, uri := "", ""
	cursor := start
	for i := 0; i < h.Enumeration.Batches; i++ {
		raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, s.Root, enumerationName(h.RunID, i), int64(scopejob.SegmentBytes))
		var segment inventoryScopeSegment
		if err != nil || strictInventory(raw, &segment) != nil || segment.Schema != enumerationSegmentSchema(*c.Enumeration, c.ResourcePolicy) || segment.RunID != h.RunID || segment.Index != i || segment.Previous != previous {
			return InventoryAcquisitionCursor{}, "", ErrDurableInventory
		}
		previous = cat.NativeDigestV3(raw)[7:]
		for j, record := range segment.Batch.Records {
			if uri != "" || i < start.Segment || i == start.Segment && j < start.Member || record.Role != "SUPPORTED_UNACQUIRED" {
				continue
			}
			if !filepath.IsLocal(record.Path) {
				return InventoryAcquisitionCursor{}, "", ErrDurableInventory
			}
			cursor.Segment, cursor.Member = i, j
			uri = (&url.URL{Scheme: "file", Path: filepath.Join(c.Scope, record.Path)}).String()
		}
	}
	if previous != h.Enumeration.Last || uri == "" {
		return InventoryAcquisitionCursor{}, "", ErrDurableInventory
	}
	return cursor, uri, nil
}
