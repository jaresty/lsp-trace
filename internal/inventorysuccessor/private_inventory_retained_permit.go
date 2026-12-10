//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"net/url"
	"path/filepath"
	"reflect"
	"time"
)

type retainedCursorV1 struct {
	Segment, Member, Symbol int
	Family                  string
	Ordinal                 uint64
}
type retainedSlotV1 struct {
	Cursor                                                retainedCursorV1
	ParentHead, Denominator, URI, Generation, Disposition string
	Original                                              json.RawMessage `json:",omitempty"`
}
type retainedProgressV1 struct {
	Denominator                            string
	Next                                   retainedCursorV1
	Prefix                                 publication.StoredObject
	Retained, Operations                   uint64
	Charged                                [14]uint64
	Slot                                   *retainedSlotV1 `json:",omitempty"`
	Batches, BatchQueries                  uint64
	Unknown, Done                          bool
	HistoryBytes, HistoryObjects, HistoryH uint64
	HistoryVector                          [14]uint64
	Inspections                            uint64                              `json:",omitempty"`
	Inspection                             *InventoryRetainedInspectionClaimV1 `json:",omitempty"`
}

// InventoryFirstUnitV1 identifies the omitted-control Darwin owner's single funded query.
const InventoryFirstUnitV1 = "lsp-trace.ordinary-first-retained-unit.v1"

type retainedConfigV1 struct {
	PreparedOperationOnly         bool    `json:",omitempty"`
	AcquisitionLifetime           *uint64 `json:",omitempty"`
	EnumerationRequireGoRoot      bool    `json:",omitempty"`
	EnumerationLifetime           *uint64 `json:",omitempty"`
	AcquisitionBytesExplicit      bool    `json:",omitempty"`
	MaxAdmissions                 int
	LinuxPolicy                   *InventoryLinuxConfigV1 `json:",omitempty"`
	Schema, Scope, ResourcePolicy string
	BudgetBytes                   uint64
	Enumeration                   *scopejob.Config
	AcquisitionLimits             *struct {
		PartitionCursorV2                     bool            `json:",omitempty"`
		FirstFolder                           bool            `json:",omitempty"`
		LanguageRoutes                        json.RawMessage `json:",omitempty"`
		Provider                              json.RawMessage `json:",omitempty"`
		DefaultUnit                           string          `json:",omitempty"`
		OrdinaryInput                         json.RawMessage `json:",omitempty"`
		SelectMixedPair                       bool            `json:",omitempty"`
		PrepareFirst                          bool            `json:",omitempty"`
		MaxQueriesPerOperation, MaxOperations uint64
		Vector                                [14]uint64
	}
}
type retainedEnumerationV1 struct {
	AcquisitionLifetime              *uint64 `json:",omitempty"`
	ReadbackReserved                 uint64  `json:",omitempty"`
	Policy                           string
	Config                           publication.StoredObject
	Claims, Batches                  int
	Steps, PolicyWork, MetadataBytes uint64
	Last                             string
	Closed                           bool
	Reason                           string
}

// VerifyRetainedEnumerationMemberV1 replays the frozen metadata chain. It never
// enumerates the workspace or reads source. The independent permit verifier and
// parent owner both call this with their separately decoded persisted bindings.
type retainedEnumeratedMemberV1 struct {
	Segment, Member int
	Value           sessionruntime.PrivateDiscoveryMember
}

func retainedEnumerationFundingValid(c retainedConfigV1, en retainedEnumerationV1, configBytes int) bool {
	if !scopejob.ReadbackReserveValid(en.Policy, en.Claims, en.ReadbackReserved) {
		return false
	}
	if scopejob.FolderTraversalPolicy(c.ResourcePolicy) && (c.AcquisitionLimits == nil || !c.AcquisitionLimits.FirstFolder || !c.AcquisitionLimits.PartitionCursorV2 || c.AcquisitionLimits.DefaultUnit != InventoryFirstUnitV1 || !c.EnumerationRequireGoRoot) {
		return false
	}
	if l := c.AcquisitionLimits; l != nil && l.DefaultUnit != "" {
		h, v, ok := InventoryRetainedBatchQuoteV1(1)
		if !ok || l.DefaultUnit != InventoryFirstUnitV1 || c.Schema != InventoryRetainedConfigVersionV1 || !scopejob.InventorySplitLedger(c.ResourcePolicy) || c.LinuxPolicy != nil || c.AcquisitionBytesExplicit || c.BudgetBytes != 64<<20 || h > c.BudgetBytes || l.MaxOperations != 1 || l.MaxQueriesPerOperation != 1 || l.Vector != v || l.PrepareFirst || l.SelectMixedPair {
			return false
		}
	}
	if !reflect.DeepEqual(c.AcquisitionLifetime, en.AcquisitionLifetime) || c.AcquisitionLifetime != nil && (c.ResourcePolicy != scopejob.InventoryReadbackFunding || *c.AcquisitionLifetime > ^uint64(0)/32) {
		return false
	}
	if configBytes < 1 || configBytes > 65536 || c.Enumeration == nil || en.Policy != c.ResourcePolicy || en.Claims < 1 || en.Claims > scopejob.InventoryClaimBound(c.ResourcePolicy) {
		return false
	}
	base := uint64(32*(65536+16384)+32768) + 8*uint64(configBytes) + 4*(scopejob.HeadBytes+scopejob.StopBytes) + uint64(en.Claims)*scopejob.InventoryBatchBytes(en.Policy)
	if !scopejob.InventorySplitLedger(c.ResourcePolicy) && base > c.BudgetBytes || !scopejob.InventoryClaimsFit(c.ResourcePolicy, c.Enumeration.Budget, en.Claims) {
		return false
	}
	if c.ResourcePolicy != scopejob.InventoryOperationFunding && !scopejob.InventorySplitLedger(c.ResourcePolicy) {
		return !c.AcquisitionBytesExplicit && c.EnumerationLifetime == nil && base <= 64<<20
	}
	return c.Enumeration.Selection != nil && (c.EnumerationLifetime == nil || *c.EnumerationLifetime == c.Enumeration.Budget.LogicalBytes && base <= *c.EnumerationLifetime)
}

func VerifyRetainedEnumerationMemberV1(ctx context.Context, root *publication.Root, run string, rawHead []byte, startSegment, startMember int) (int, int, sessionruntime.PrivateDiscoveryMember, bool, error) {
	members, e := retainedEnumerationMembersV1(ctx, root, run, rawHead)
	if startSegment < 0 || startMember < 0 {
		e = ErrPrivateDiscoveryOperationV2
	}
	if e != nil {
		return 0, 0, sessionruntime.PrivateDiscoveryMember{}, false, e
	}
	for _, m := range members {
		if m.Segment > startSegment || m.Segment == startSegment && m.Member >= startMember {
			return m.Segment, m.Member, m.Value, true, nil
		}
	}
	return 0, 0, sessionruntime.PrivateDiscoveryMember{}, false, nil
}
func retainedEnumerationMembersV1(ctx context.Context, root *publication.Root, run string, rawHead []byte) ([]retainedEnumeratedMemberV1, error) {
	return replayRetainedMembersV1(ctx, root, run, rawHead, nil)
}

// FrozenFolderFileV1 retains the original segment ordinal, including regular
// NOT_SOURCE records that belong to historical discovery but not source counts.
type FrozenFolderFileV1 struct {
	Size                      int64
	Segment, Record           int
	Path, URI, Language, Role string
}

type folderReplayEnvelope struct {
	supplement    uint64
	partitioned   bool // explicitly versioned v2 preview only; v1 limits unchanged
	files         []FrozenFolderFileV1
	budget        *folderControlBudget
	segmentDigest string
	counts        scopejob.Counts
}

// FrozenFolderProjectionV1 describes metadata, never a permit. In particular,
// neither the supplied head bytes nor this return value establish a current CAS.
// Callers must obtain the head from their verified store; an issuer must repeat
// the check against the predecessor from its consumed commit proof.
type FrozenFolderProjectionV1 struct {
	Files       []FrozenFolderFileV1
	Denominator string
	Counts      scopejob.Counts
	Members     []sessionruntime.PrivateDiscoveryMember
}

func VerifyFrozenFolderProjectionV1(ctx context.Context, root *publication.Root, run string, rawHead []byte) (FrozenFolderProjectionV1, error) {
	return verifyFolderProjection(ctx, root, run, rawHead, false)
}
func verifyFolderProjection(ctx context.Context, root *publication.Root, run string, rawHead []byte, partitioned bool) (FrozenFolderProjectionV1, error) {
	return fundedFolderProjection(ctx, root, run, rawHead, partitioned, 0)
}
func fundedFolderProjection(ctx context.Context, root *publication.Root, run string, rawHead []byte, partitioned bool, supplement uint64) (FrozenFolderProjectionV1, error) {
	budget := newFolderControlBudget()
	envelope := folderReplayEnvelope{budget: &budget, partitioned: partitioned, supplement: supplement}
	members, err := replayRetainedMembersV1(ctx, root, run, rawHead, &envelope)
	if err != nil {
		return FrozenFolderProjectionV1{}, err
	}
	p := FrozenFolderProjectionV1{Files: envelope.files, Denominator: "sha256:" + envelope.segmentDigest, Counts: envelope.counts}
	for _, m := range members {
		p.Members = append(p.Members, m.Value)
	}
	return p, nil
}

func replayRetainedMembersV1(ctx context.Context, root *publication.Root, run string, rawHead []byte, envelope *folderReplayEnvelope) ([]retainedEnumeratedMemberV1, error) {
	bad := func() ([]retainedEnumeratedMemberV1, error) { return nil, ErrPrivateDiscoveryOperationV2 }
	if envelope != nil && (envelope.budget == nil || len(rawHead) > 16384 || !takeControl(&envelope.budget.head, 32, uint64(len(rawHead)))) {
		return bad()
	}
	h, fields, e := inventoryParentDecodeV1(rawHead)
	if e != nil || (h.Schema != InventoryRetainedHeadVersionV1 && h.Schema != InventoryLinuxHeadVersionV1) || h.RunID != run {
		return bad()
	}
	configLimit := 65536
	if envelope != nil {
		configLimit = 32768
		if h.Schema != InventoryRetainedHeadVersionV1 || h.State.Bytes < 1 || h.State.Bytes > configLimit || !takeControl(&envelope.budget.config, 8, uint64(h.State.Bytes)) {
			return bad()
		}
	}
	raw, e := retainedReadContextV1(ctx, root, "inventory-owned-config-", h.State, configLimit)
	var c retainedConfigV1
	var en retainedEnumerationV1
	if e != nil || retainedDecodeContextV1(ctx, raw, &c, false) != nil || !inventoryRetainedConfigMatchesHeadV1(h.Schema, c) || c.Enumeration == nil || c.Scope != c.Enumeration.Workspace || c.BudgetBytes != h.Limit || retainedDecodeContextV1(ctx, fields["Enumeration"], &en, true) != nil || !en.Closed || en.Config != h.State || en.Claims != en.Batches || en.Batches < 1 || en.Batches > scopejob.InventoryClaimBound(c.ResourcePolicy) || en.Reason != "" {
		return bad()
	}
	canonical, e := scopejob.Canonical(*c.Enumeration)
	if e != nil || !reflect.DeepEqual(canonical, *c.Enumeration) || c.Enumeration.JobDeadline != nil || c.Enumeration.Budget.LogicalBytes > 64<<20 {
		return bad()
	}
	schema := scopejob.InventorySegmentSchema(c.ResourcePolicy, c.Enumeration.Selection != nil)
	if schema == "" || en.Policy != c.ResourcePolicy || !retainedEnumerationFundingValid(c, en, len(raw)) || h.acquisitionUsed() > h.Limit || h.Limit > 1<<40 || h.Work != h.Used*32 {
		return bad()
	}
	segmentLimit := scopejob.SegmentBytes
	if envelope != nil {
		if en.MetadataBytes == 0 || !envelope.partitioned && (en.MetadataBytes > scopejob.SegmentBytes && !scopejob.ExtensionTraversal(en.Policy) || en.Batches != 1 && !scopejob.FolderTraversalPolicy(en.Policy)) || envelope.partitioned && (c.AcquisitionLimits == nil || !c.AcquisitionLimits.PartitionCursorV2) {
			return bad()
		}
		first := min(en.MetadataBytes, envelope.budget.segment/2)
		if !takeControl(&envelope.budget.segment, 2, first) {
			return bad()
		}
		if rest := en.MetadataBytes - first; rest != 0 {
			if !envelope.partitioned || !scopejob.ExtensionTraversal(en.Policy) || !takeControl(&envelope.supplement, 2, rest) {
				return bad()
			}
		}
		if envelope.supplement != 0 {
			return bad()
		}
		segmentLimit = min(en.MetadataBytes, scopejob.SegmentBytes)
	}
	var replay scopejob.EnumerationReplay
	var steps, work, total uint64
	previous := ""
	var members []retainedEnumeratedMemberV1
	seen := map[string]bool{}
	for i := 0; i < en.Batches; i++ {
		// The complete two-pass envelope is prepaid above, not renewed for
		// each segment. A corrupt early length cannot spend a later prefix's
		// bytes: bound the underlying read *before* decoding or running DFS.
		if total >= en.MetadataBytes {
			return bad()
		}
		readLimit := min(segmentLimit, en.MetadataBytes-total)
		b, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, fmt.Sprintf("inventory-scope-%s/segment-%08d.json", run, i), int64(readLimit))
		var seg struct {
			Schema, RunID, Previous string
			Index                   int
			Steps                   uint64
			Batch                   scopejob.EnumerationBatch
		}
		if e != nil || retainedDecodeContextV1(ctx, b, &seg, true) != nil || seg.Schema != schema || seg.RunID != run || seg.Previous != previous || seg.Index != i || steps >= c.Enumeration.Budget.Steps || seg.Steps != min(scopejob.BatchSteps, c.Enumeration.Budget.Steps-steps) || replay.Apply(ctx, *c.Enumeration, seg.Batch, seg.Steps) != nil || seg.Batch.Done != (i == en.Batches-1) || seg.Batch.Reason != "" {
			return bad()
		}
		w, ok := scopejob.InventoryEnumerationWork(c.ResourcePolicy, *c.Enumeration, seg.Steps)
		if !ok {
			return bad()
		}
		steps += seg.Steps
		work += w
		total += uint64(len(b))
		previous = cat.NativeDigestV3(b)[7:]
		for j, r := range seg.Batch.Records {
			if envelope != nil && r.Kind != "DIRECTORY" {
				if r.Kind != "REGULAR_FILE" || (r.Role != "SUPPORTED_UNACQUIRED" && r.Role != "NOT_SOURCE") || !filepath.IsLocal(r.Path) || r.UnknownDescendants || !r.MetadataObserved {
					return bad()
				}
				path := filepath.Join(c.Scope, r.Path)
				uri := (&url.URL{Scheme: "file", Path: path}).String()
				lang := r.LanguageID
				if c.Enumeration.Selection == nil && r.Role == "SUPPORTED_UNACQUIRED" {
					lang = c.Enumeration.Language
				}
				if !takeControl(&envelope.budget.descriptor, 1, uint64(64+len(path)+len(uri)+len(r.Role)+len(lang))) {
					return bad()
				}
				envelope.files = append(envelope.files, FrozenFolderFileV1{r.Size, i, j, r.Path, uri, lang, r.Role})
			}
			if r.Role != "SUPPORTED_UNACQUIRED" {
				continue
			}
			language := r.LanguageID
			if c.Enumeration.Selection == nil {
				language = c.Enumeration.Language
			}
			if !filepath.IsLocal(r.Path) || language == "" {
				return bad()
			}
			path := filepath.Join(c.Scope, r.Path)
			member := sessionruntime.PrivateDiscoveryMember{Path: path, URI: (&url.URL{Scheme: "file", Path: path}).String(), LanguageID: language}
			if seen[member.URI] {
				return bad()
			}
			if envelope != nil && !envelope.partitioned && len(members) >= 16 {
				return bad()
			}
			seen[member.URI] = true
			members = append(members, retainedEnumeratedMemberV1{i, j, member})
		}
	}
	if previous != en.Last || steps != en.Steps || work != en.PolicyWork || total != en.MetadataBytes {
		return bad()
	}
	if envelope != nil {
		if len(members) == 0 || replay.Counts().Selected != uint64(len(members)) {
			return bad()
		}
		envelope.segmentDigest = previous
		envelope.counts = replay.Counts()
	}
	return members, nil
}

func inventoryRetainedNativePermitV1(ctx context.Context, root *publication.Root, selector string, before, after []byte, old, h inventoryParentViewV1, oldFields, fields map[string]json.RawMessage) (InventoryNativePermitV1, error) {
	bad := func() (InventoryNativePermitV1, error) {
		return InventoryNativePermitV1{}, ErrPrivateDiscoveryOperationV2
	}
	seq := 0
	absolute := old
	if m := old.MixedAdmission; m != nil {
		if len(before) > 16384 || !m.predecessor(ctx, old, oldFields) {
			return bad()
		}
		seq = 1
		var err error
		absolute, _, err = inventoryParentDecodeContextV1(ctx, m.Before)
		if err != nil {
			return bad()
		}
	}
	if ctx == nil || ctx.Err() != nil || old.Schema != h.Schema || old.Native != nil || h.Native == nil || !h.Native.Valid() || h.Native.Schema != "lsp-trace.inventory-native-claim.v3" || h.Native.Outcome != "CLAIMED" || h.Native.RunID != h.RunID || h.RunID != old.RunID || h.Native.ParentHead != cat.NativeDigestV3(before) || selector != "inventory-run-"+h.RunID+".json" || old.Selected != nil || h.Selected != nil || h.Sequence != seq || old.Sequence != seq || h.RunDeadline != 0 || old.Deadline != 0 || old.TaskID != "" || h.Phase != "RetainedAcquisition" || h.Status != "CLAIMED" || (old.Phase != "ReadyForAcquisition" && old.Phase != "RetainedAcquisition") || (old.Status != "READY" && old.Status != "PARTIAL") || !hashV2("sha256:"+h.TaskID) || h.Deadline != h.Native.Binding.Deadline.UnixNano() || !time.Now().Before(h.Native.Binding.Deadline) || time.Until(h.Native.Binding.Deadline) > 15*time.Second {
		return bad()
	}
	ctx, cancel := retainedVerificationContextV1(ctx, h.Native.Binding.Deadline)
	defer cancel()
	// Immutable grant/config/denominator fields must agree BEFORE any variable
	// verification read, not merely before returning provider authority.
	stable := func(src map[string]json.RawMessage) map[string]json.RawMessage {
		out := make(map[string]json.RawMessage, len(src))
		for k, v := range src {
			switch k {
			case "Native", "Acquisition", "Phase", "Status", "TaskID", "Deadline", "Used", "Work", "Packets":
			default:
				out[k] = v
			}
		}
		return out
	}
	if !retainedFieldsEqualV1(stable(oldFields), stable(fields)) {
		return bad()
	}
	raw, e := retainedReadContextV1(ctx, root, "inventory-owned-config-", h.State, 65536)
	var c retainedConfigV1
	if e != nil || retainedDecodeContextV1(ctx, raw, &c, false) != nil || c.Schema != InventoryRetainedConfigVersionV1 || c.AcquisitionLimits == nil || c.BudgetBytes != h.Limit || h.Limit > 1<<40 || c.AcquisitionLimits.MaxOperations == 0 || c.AcquisitionLimits.MaxOperations > 1<<20 {
		return bad()
	}
	var a, b retainedProgressV1
	if v := oldFields["Acquisition"]; len(v) != 0 {
		if cat.DecodeNativeV3(v, &a) != nil {
			return bad()
		}
	}
	if cat.DecodeNativeV3(fields["Acquisition"], &b) != nil || b.Slot == nil || a.Slot != nil || a.Inspection != nil || b.Inspection != nil || b.Inspections != a.Inspections || a.Inspections > ^uint64(0)-a.Retained || b.BatchQueries != c.AcquisitionLimits.MaxQueriesPerOperation || b.Batches != a.Batches+1 || b.Batches > c.AcquisitionLimits.MaxOperations || h.Native.Ordinal != int(a.Batches) || b.Operations != a.Operations || b.Prefix != a.Prefix || b.Retained != a.Retained || b.Unknown != a.Unknown || a.Done || b.Done {
		return bad()
	}
	q, allocation, ok := InventoryRetainedBatchQuoteForPolicyV3(b.BatchQueries, c.LinuxPolicy)
	hq, hv, valid := InventoryRetainedHistoryQuoteForPolicyV3(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects, c.LinuxPolicy)
	if !ok || !valid || hq > ^uint64(0)-q || hq > ^uint64(0)-a.HistoryH || b.HistoryH != a.HistoryH+hq || b.HistoryBytes != a.HistoryBytes || b.HistoryObjects != a.HistoryObjects {
		return bad()
	}
	q += hq
	for i, n := range hv {
		if n > ^uint64(0)-allocation[i] || n > ^uint64(0)-a.HistoryVector[i] || b.HistoryVector[i] != a.HistoryVector[i]+n {
			return bad()
		}
		allocation[i] += n
	}
	if !ok || old.acquisitionUsed() > h.Limit || q > old.acquisitionRemaining() || h.Used != old.Used+q || h.Work != h.Used*32 || h.Packets != old.Packets+1 {
		return bad()
	}
	for i, v := range allocation {
		if a.Charged[i] > c.AcquisitionLimits.Vector[i] || v > c.AcquisitionLimits.Vector[i]-a.Charged[i] || b.Charged[i] != a.Charged[i]+v {
			return bad()
		}
	}
	start := a.Next
	if a.Batches == 0 && a.Operations == 0 {
		start = retainedCursorV1{Family: "SYMBOLS"}
	}
	members, e := retainedEnumerationMembersV1(ctx, root, h.RunID, before)
	si, mi, member, found := 0, 0, sessionruntime.PrivateDiscoveryMember{}, false
	for _, m := range members {
		if m.Segment > start.Segment || m.Segment == start.Segment && m.Member >= start.Member {
			si, mi, member, found = m.Segment, m.Member, m.Value, true
			break
		}
	}
	if e != nil || !found || !reflect.DeepEqual(h.Native.Members, []sessionruntime.PrivateDiscoveryMember{member}) || b.Next != (retainedCursorV1{Segment: si, Member: mi, Family: "SYMBOLS", Ordinal: start.Ordinal}) || b.Slot.Cursor != b.Next || b.Slot.URI != member.URI || b.Slot.ParentHead != cat.NativeDigestV3(before) || b.Slot.Disposition != "CLAIMED" || len(b.Slot.Original) != 0 || b.Slot.Generation != "" || b.Denominator != h.Native.Binding.DenominatorDigest || b.Slot.Denominator != b.Denominator {
		return bad()
	}
	var en retainedEnumerationV1
	if cat.DecodeNativeV3(fields["Enumeration"], &en) != nil || b.Denominator != "sha256:"+en.Last || h.Native.Policy != en.Policy+"/"+h.State.ID || h.Native.Binding.Workspace != c.Scope || h.Native.Binding.PlanIdentity != hashLabelV2("inventory-retained-plan.v1/"+h.RunID+"/"+en.Last) {
		return bad()
	}
	// Reconstruct prior spending independently, not merely a positive balance.
	// The ordinary batch path cannot borrow a legacy standalone conversion claim.
	if a.Operations != 0 || a.Retained != a.Batches || (a.Retained == 0) != (a.Prefix == (publication.StoredObject{})) || a.Retained > 0 && !a.Prefix.Valid() || a.Batches > 0 && a.BatchQueries != b.BatchQueries {
		return bad()
	}
	if m := old.MixedAdmission; m != nil {
		if !c.AcquisitionLimits.SelectMixedPair || len(c.AcquisitionLimits.OrdinaryInput) == 0 || c.AcquisitionLimits.MaxOperations != 2 || len(members) != 2 || members[0].Value.LanguageID == members[1].Value.LanguageID {
			return bad()
		}
		for i, n := range m.Claim.Allocation {
			if b.Charged[i] > c.AcquisitionLimits.Vector[i] || n > c.AcquisitionLimits.Vector[i]-b.Charged[i] {
				return bad()
			}
		}
	}
	if !retainedAbsolutePredecessorV1(absolute, a, en, c, len(raw)) {
		return bad()
	}
	// The fresh CAS has already paid the exact declared traversal ceiling.
	// No prefix object is opened until all H/vector checks above succeed.
	if a.Retained > 0 {
		current, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, selector, int64(len(after)))
		if e != nil || !bytes.Equal(current, after) || !time.Now().Before(h.Native.Binding.Deadline) {
			return bad()
		}
	}
	if verifyRetainedHistoryV1(ctx, root, before, c, members) != nil {
		return bad()
	}
	current, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, selector, int64(len(after)))
	if e != nil || !bytes.Equal(current, after) || ctx.Err() != nil || !time.Now().Before(h.Native.Binding.Deadline) {
		return bad()
	}
	single := c.AcquisitionLimits.PrepareFirst && len(members) == 1 && h.Native.Ordinal == 0
	mixed := c.AcquisitionLimits.SelectMixedPair && c.AcquisitionLimits.MaxOperations == 2 && len(members) == 2 && members[0].Value.LanguageID != members[1].Value.LanguageID
	return InventoryNativePermitV1{&inventoryNativePermitV1{root: root, selector: selector, schema: h.Schema, claimed: bytes.Clone(after), before: bytes.Clone(before), retainedMembers: len(members), selectLivePair: single || mixed, stageMixed: mixed && (h.Native.Ordinal == 0 || c.MaxAdmissions == 2 && old.MixedAdmission != nil) && len(c.AcquisitionLimits.OrdinaryInput) > 0 && string(c.AcquisitionLimits.OrdinaryInput) != "null", claim: *h.Native}}, nil
}

// Pure absolute origin for BOTH independent consumers. Fresh CAS is not owner
// validation. Relative history charges cannot establish the creation/enumeration
// baseline. No IO, authority creation, new currency, or additional allowance.
func retainedAbsolutePredecessorV1(p inventoryParentViewV1, a retainedProgressV1, en retainedEnumerationV1, c retainedConfigV1, configBytes int) bool {
	if (c.ResourcePolicy == scopejob.InventoryOperationFunding || scopejob.InventorySplitLedger(c.ResourcePolicy)) && (p.acquisitionUsed() > p.Limit || p.Limit > 1<<40 || p.Work != 32*p.Used) {
		return false
	}
	if p.Schema == InventoryLinuxHeadVersionV1 {
		if !linuxAggregateFitsV1(p, a, c) {
			return false
		}
		if p.Linux == nil {
			if a.Batches != 0 {
				return false
			}
		} else if p.Linux.Preparations != a.Batches || p.Linux.Preparation.Stage != "NATIVE" {
			return false
		}
		extra, packets, _, ok := InventoryLinuxTotalsV1(p.Linux)
		if !ok || extra > p.Used || packets > p.Packets {
			return false
		}
		p.Used -= extra
		p.Work = 32 * p.Used
		p.Packets -= packets
		p.Schema = InventoryRetainedHeadVersionV1
		p.Linux = nil
		c = linuxLegacyConfigV1(c)
	}
	if c.AcquisitionLimits == nil || c.Schema != InventoryRetainedConfigVersionV1 || c.BudgetBytes == 0 || c.BudgetBytes > 1<<40 || p.Limit != c.BudgetBytes || p.acquisitionUsed() > p.Limit || p.Work != p.Used*32 || p.Packets == 0 || p.Packets > 1<<20 || !p.State.Valid() || configBytes != p.State.Bytes || configBytes > 65536 || en.Config != p.State || !en.Closed || en.Claims < 1 || en.Claims > scopejob.InventoryClaimBound(c.ResourcePolicy) || en.Batches != en.Claims || en.Reason != "" {
		return false
	}
	limits := c.AcquisitionLimits
	if limits.MaxOperations == 0 || limits.MaxOperations > 1<<20 || a.Batches > limits.MaxOperations || a.Operations != 0 || a.Retained != a.Batches || a.Slot != nil || a.Inspection != nil || (a.Retained == 0) != (a.Prefix == (publication.StoredObject{})) || a.Retained > 0 && !a.Prefix.Valid() || a.Batches > 0 && a.BatchQueries != limits.MaxQueriesPerOperation || a.Batches == 0 && a.BatchQueries != 0 {
		return false
	}
	q, v, ok := InventoryRetainedBatchQuoteForPolicyV3(limits.MaxQueriesPerOperation, c.LinuxPolicy)
	if !ok {
		return false
	}
	base := uint64(32*(65536+16384)+32768) + 8*uint64(configBytes) + 4*(scopejob.HeadBytes+scopejob.StopBytes) + uint64(en.Claims)*scopejob.InventoryBatchBytes(en.Policy)
	chargeBase := base
	if scopejob.InventorySplitLedger(c.ResourcePolicy) {
		if p.scopePolicy != en.Policy || p.scopeClaims != en.Claims {
			return false
		}
		chargeBase = 0
	}
	if !retainedEnumerationFundingValid(c, en, configBytes) || a.HistoryH > p.Limit || chargeBase > p.Limit-a.HistoryH {
		return false
	}
	base += a.HistoryH
	if a.Batches > (p.Limit-chargeBase-a.HistoryH)/q || p.Used != base+a.Batches*q {
		return false
	}
	packets := uint64(2) + 2*uint64(en.Claims)
	if a.Batches > ^uint64(0)-packets {
		return false
	}
	packets += a.Batches
	if a.Inspections > ^uint64(0)-packets || p.Packets != packets+a.Inspections {
		return false
	}
	for i, n := range v {
		if n != 0 && a.Batches > (^uint64(0)-a.HistoryVector[i])/n || a.Charged[i] != a.Batches*n+a.HistoryVector[i] || a.Charged[i] > limits.Vector[i] {
			return false
		}
	}
	return true
}
