//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"reflect"
	"sync/atomic"
	"time"
)

type retainedPreparationInput struct {
	methodIndex int
	ordinal     uint64
	terminal    atomic.Value
	method      sessionruntime.RetainedGroupingTransfer
	native      PrivateRetainedNativeCallsV1
	used        atomic.Bool
}

// Identity indexes an existing immutable prefix. It is provenance, never an
// execution handle. No reader of a reopened record can populate the opaque input.
type RetainedPreparerClaim struct {
	Batch                                    int    `json:",omitempty"`
	Mixed                                    bool   `json:",omitempty"`
	CallerBytes                              uint64 `json:",omitempty"`
	H                                        uint64
	Allocation                               [14]uint64
	RunID, Parent, NativeParent, Denominator string
	Prefix                                   publication.StoredObject
	Ordinal                                  uint64
	Deadline                                 int64
	Output                                   publication.StoredObject `json:",omitempty"`
}

// Reserve the historical selected child and its bootstrap at the existing
// profile ceiling. The extra bounded wave covers the parent output object,
// encoding, CAS and readbacks. No host, future task or provider is authorized.
func RetainedPreparerQuote() (uint64, [14]uint64) {
	p := NewInventorySelectedProfileV1()
	const b = 1 << 20
	// Four content-addressed original/proof readbacks at the 8 MiB object
	// bound, plus the <=1 MiB receipt and parent control objects.
	const verify = 4 * 8 * b
	extra := countersV2{LogicalBytes: 32*b + verify, ReadHashBytes: 32*b + 4*verify, WriteBytes: 8 * b, Records: 24, ParserBytes: 32 * b, Work: 32*b + 4*verify, Calls: 80, OutputBytes: 2 * b}
	v, e := addCountersV2(countersFromV2(p.Allocation), extra)
	if e != nil {
		panic(e)
	}
	return p.ControlBytes + extra.LogicalBytes, v.vector()
}
func (r InventoryRetainedResultV1) HasRetainedPreparerInput() bool {
	// Only the one-member parent owns the existing staging transition. A live
	// mixed pair alone cannot be spent against that parent or imply admission.
	return r.state != nil && r.state.totalMembers == 1 && r.state.selection != nil && r.state.selection.native.state != nil && r.state.selection.method != (sessionruntime.RetainedGroupingTransfer{})
}
func (r InventoryRetainedResultV1) HasMixedPreparerInput() bool {
	s := r.state
	return s != nil && s.stageMixed && s.totalMembers == 2 && s.selection != nil && s.selection.native.state != nil && s.selection.method != (sessionruntime.RetainedGroupingTransfer{})
}
func (r InventoryRetainedResultV1) PreparerClaim(ctx context.Context, root *publication.Root, raw []byte) (RetainedPreparerClaim, bool) {
	return r.preparerClaim(ctx, root, raw, false)
}
func (r InventoryRetainedResultV1) MixedPreparerClaim(ctx context.Context, root *publication.Root, raw []byte) (RetainedPreparerClaim, bool) {
	return r.preparerClaim(ctx, root, raw, true)
}
func (r InventoryRetainedResultV1) preparerClaim(ctx context.Context, root *publication.Root, raw []byte, mixed bool) (RetainedPreparerClaim, bool) {
	s := r.state
	if (!mixed && !r.HasRetainedPreparerInput() || mixed && !r.HasMixedPreparerInput()) || !s.terminalTaken.Load() || s.root != root || ctx == nil || ctx.Err() != nil || !time.Now().Before(s.deadline) {
		return RetainedPreparerClaim{}, false
	}
	h, f, e := inventoryParentDecodeV1(raw)
	var a retainedProgressV1
	if e != nil || h.Schema != InventoryRetainedHeadVersionV1 || h.RunID != s.evidence.RunID || h.Status != "PARTIAL" || json.Unmarshal(f["Acquisition"], &a) != nil || (!mixed && (!a.Done || a.Retained != 1)) || (mixed && (s.evidence.BatchOrdinal < 0 || s.evidence.BatchOrdinal > 1 || a.Retained != uint64(s.evidence.BatchOrdinal+1) || (s.evidence.BatchOrdinal == 1) != (h.MixedAdmission != nil) || a.Done != (s.evidence.BatchOrdinal == 1) || a.Slot != nil || a.Inspection != nil)) {
		return RetainedPreparerClaim{}, false
	}
	if s.selection.terminal.Load() != hashLabelV2(string(raw)) {
		return RetainedPreparerClaim{}, false
	}
	cost, v := RetainedPreparerQuote()
	return RetainedPreparerClaim{Batch: s.evidence.BatchOrdinal, Mixed: mixed, H: cost, Allocation: v, RunID: h.RunID, Parent: hashLabelV2(string(raw)), NativeParent: s.evidence.ParentHead, Denominator: s.evidence.Denominator, Prefix: a.Prefix, Ordinal: s.selection.ordinal, Deadline: s.deadline.UnixNano()}, true
}

// StagePreparerInput takes a real parent CAS and consumes live custody exactly
// once. The result is an input for historical preparation, NOT an admission.
func (r InventoryRetainedResultV1) StagePreparerInput(ctx context.Context, proof publication.BoundFileCommit, consume func(context.Context, PrivateSelectedSourceOperationV2, string) error) (publication.StoredObject, error) {
	bad := func() (publication.StoredObject, error) {
		return publication.StoredObject{}, ErrPrivateDiscoveryOperationV2
	}
	root, selector, before, after, e := proof.Take(ctx)
	if e != nil {
		return bad()
	}
	want, ok := r.preparerClaim(ctx, root, before, r.HasMixedPreparerInput())
	if !ok {
		return bad()
	}
	old, oldf, e := inventoryParentDecodeV1(before)
	if e != nil {
		return bad()
	}
	h, f, e := inventoryParentDecodeV1(after)
	var g RetainedPreparerClaim
	cost, v := RetainedPreparerQuote()
	if e != nil || selector != "inventory-run-"+want.RunID+".json" || json.Unmarshal(f["RetainedInput"], &g) != nil || g != want || h.Phase != "RetainedPreparation" || h.Status != "CLAIMED" || h.Deadline != g.Deadline || h.Used != old.Used+cost || cost > old.acquisitionRemaining() || h.Packets != old.Packets+1 || h.Work != 32*h.Used || !hashV2("sha256:"+h.TaskID) {
		return bad()
	}
	var a retainedProgressV1
	if json.Unmarshal(oldf["Acquisition"], &a) != nil {
		return bad()
	}
	for _, k := range []string{"Phase", "Status", "Deadline", "TaskID", "Used", "Work", "Packets", "RetainedInput"} {
		delete(f, k)
		delete(oldf, k)
	}
	if !reflect.DeepEqual(f, oldf) {
		return bad()
	}
	raw, e := publication.ReadObject(root, "inventory-owned-config-", h.State)
	var cfg struct {
		MaxAdmissions     int
		Schema            string
		BudgetBytes       uint64
		AcquisitionLimits *struct {
			Vector          [14]uint64
			PrepareFirst    bool
			SelectMixedPair bool
		}
	}
	if e != nil || json.Unmarshal(raw, &cfg) != nil || cfg.Schema != "lsp-trace.inventory-retained-config.v1" || cfg.BudgetBytes != h.Limit || cfg.AcquisitionLimits == nil || (!want.Mixed && !cfg.AcquisitionLimits.PrepareFirst || want.Mixed && !cfg.AcquisitionLimits.SelectMixedPair) {
		return bad()
	}
	if want.Batch == 1 && (cfg.MaxAdmissions != 2 || old.MixedAdmission == nil) {
		return bad()
	}
	for i, n := range v {
		l := cfg.AcquisitionLimits.Vector[i]
		if want.Batch == 1 {
			first := old.MixedAdmission.Claim.Allocation[i]
			if first > l {
				return bad()
			}
			l -= first
		}
		if a.Charged[i] > l || n > l-a.Charged[i] {
			return bad()
		}
	}
	now, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, selector, int64(len(after)))
	if e != nil || !bytes.Equal(now, after) {
		return bad()
	}
	s := r.state
	p := s.selection
	if !p.used.CompareAndSwap(false, true) {
		return bad()
	}
	ctx, cancel := context.WithDeadline(ctx, s.deadline)
	defer cancel()
	family := ""
	for _, f := range s.evidence.Families {
		if f.Ordinal == p.ordinal {
			family = f.Family
			break
		}
	}
	prepared, closeChild, e := runRetainedPreparer(ctx, root, p, want, hashLabelV2(string(after)), family, consume)
	if e != nil {
		return publication.StoredObject{}, e
	}
	if e = closeChild(); e != nil {
		return publication.StoredObject{}, e
	}
	var ref publication.StoredObject
	// Retain the canonical historical case/result and resolvable references
	// to its original inputs; no serialized descriptor confers custody.
	view, e := prepared.view.Snapshot(sessionruntime.PrivateGroupingQueryMaxBytes)
	if e != nil {
		return publication.StoredObject{}, e
	}
	e = func() error {
		if len(view.Methods) != 1 {
			return ErrPrivateDiscoveryOperationV2
		}
		var method, in, out InventoryRetainedFamilyV1
		for _, x := range s.evidence.Families {
			if x.Ordinal == p.ordinal {
				method = x
			}
		}
		for _, x := range s.evidence.Families {
			if x.Symbol != method.Symbol || x.URI != method.URI || x.Position != method.Position {
				continue
			}
			switch x.Family {
			case "INCOMING":
				in = x
			case "OUTGOING":
				out = x
			}
		}
		if method.Disposition != "OBSERVED" || method.RequestID != view.Methods[0].Key.ID || method.Generation != view.Query.Generation || method.URI != view.Query.URI || in.Generation != method.Generation || out.Generation != method.Generation || in.Proof != out.Proof || in.Composite != out.Composite || !in.Proof.Valid() || !in.Composite.Valid() || in.Original != out.Original {
			return ErrPrivateDiscoveryOperationV2
		}
		for _, ref := range []publication.StoredObject{method.Original, in.Original, in.Proof, in.Composite} {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if _, err := publication.ReadObject(root, "inventory-retained-original-", ref); err != nil {
				return err
			}
		}
		b, err := json.Marshal(struct {
			Schema                     string
			Claim                      RetainedPreparerClaim
			Query, Target              any
			Case, Evaluation           []byte // preserve canonical trailing newline and exact digest
			ObservedHead               string
			Method, Incoming, Outgoing InventoryRetainedFamilyV1
		}{"lsp-trace.retained-preparer-input.v1", want, view.Query, view.Target, prepared.value.state.frozen.CanonicalBytes(), prepared.value.state.result.CanonicalBytes(), prepared.value.state.head, method, in, out})
		if err != nil || len(b) > 1<<20 {
			return ErrPrivateDiscoveryOperationV2
		}
		ref, err = publication.StoreObject(root, "inventory-preparer-input-", b)
		if err != nil {
			return err
		}
		got, err := publication.ReadObject(root, "inventory-preparer-input-", ref)
		if err != nil || !bytes.Equal(got, b) {
			return ErrPrivateDiscoveryOperationV2
		}
		return nil
	}()
	if e != nil {
		return publication.StoredObject{}, e
	}
	return ref, nil
}
