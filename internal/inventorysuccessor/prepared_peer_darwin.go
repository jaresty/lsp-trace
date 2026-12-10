package inventorysuccessor

import (
	"os"
	"fmt"
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"reflect"
	"time"
)

// A fresh CAS is necessary but never sufficient without a live bounded caller.
func (x PreparedIndex) executionContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if x.OperationOnly {
		d, ok := ctx.Deadline()
		if x.Deadline == 0 && x.OperationWindow > 0 && x.OperationWindow <= 15*time.Second && ok && time.Until(d) <= x.OperationWindow {
			return context.WithCancel(ctx)
		}
		return context.WithDeadline(ctx, time.Unix(0, 0))
	}
	return context.WithDeadline(ctx, time.Unix(0, x.Deadline))
}

// No caller-supplied member, cursor, digest or ordinal is accepted. Take the
// exact paid head transition and derive those fields from committed objects.
func ServicePreparedOrdinal(ctx context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (CapturedRangePrefix, error) {
	return servicePrepared(ctx, nil, proof, nil, construct, discover, transfer)
}
func (w *PreparedWitness) Service(ctx context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (CapturedRangePrefix, error) {
	if w == nil {
		return CapturedRangePrefix{}, ErrDiscoveryProvenance
	}
	return servicePrepared(ctx, nil, proof, w, construct, discover, transfer)
}
func (w *PreparedWitness) ServiceInlineCompletion(ctx, caller context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (CapturedRangePrefix, error) {
	if w == nil || caller == nil {
		return CapturedRangePrefix{}, ErrDiscoveryProvenance
	}
	return servicePrepared(ctx, caller, proof, w, construct, discover, transfer)
}
func servicePrepared(ctx context.Context, caller context.Context, proof publication.BoundFileCommit, witness *PreparedWitness, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (CapturedRangePrefix, error) {
	var zero CapturedRangePrefix
	bad := ErrDiscoveryProvenance
	r, key, b, a, e := proof.Take(ctx)
	if e != nil {
		return zero, e
	}
	h, fields, e := inventoryParentDecodeContextV1(ctx, a)
	old, prior, oe := inventoryParentDecodeContextV1(ctx, b)
	var x PreparedIndex
	var q, prev PreparedPeerHead
	var en retainedEnumerationV1
	var w IntegrityWindowPlan
	var audit PreparedTerminalAudit
	if e != nil || oe != nil || key != "inventory-run-"+h.RunID+".json" || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || json.Unmarshal(fields["NativePrep"], &x) != nil || x.Stage != "PREPARED" || x.Cursor.Rows != x.Plan.Regular || x.Cursor.Members != x.Plan.Members || x.Cursor.SourceSpend != x.Plan.SourceDebit || json.Unmarshal(fields["PreparedPeer"], &q) != nil || !q.Spent || !q.Valid(x.Plan.Ranges, x.Plan.SourceDebit) || q.Next+1 == x.Plan.Ranges && (witness == nil || json.Unmarshal(fields["PreparedAudit"], &audit) != nil || !terminalAuditReady(audit, x, q) || witness.members[0].File.Path <= audit.LastPath || audit.Members+uint64(len(witness.members)) != x.Plan.Members || audit.Source+witness.source != x.Plan.SourceDebit) || json.Unmarshal(fields["Enumeration"], &en) != nil || !en.Closed || json.Unmarshal(fields["IndexWindows"], &w) != nil || !w.Valid(en.MetadataBytes, en.Claims) {
		return zero, bad
	}
	cost := PreparedPeerCost(q.Next, x.Plan.SourceDebit)
	if prior["PreparedPeer"] != nil {
		if json.Unmarshal(prior["PreparedPeer"], &prev) != nil || !prev.Valid(x.Plan.Ranges, x.Plan.SourceDebit) {
			return zero, bad
		}
	}
	if x.Cursor.RangePricing {
		if witness == nil || witness.root != r || !bytes.Equal(witness.after, b) {
			return zero, bad
		}
		lookup, ok := x.Cursor.LookupQuote(prev.Next)
		if !ok {
			return zero, bad
		}
		remaining, funded := old.acquisitionBalance(lookup + LookupHeadControl + audit.AggregatePaid)
		if !funded {
			return zero, bad
		}
		expect, charge, ok := prev.ServiceClaim(witness.source, remaining)
		if !ok || !reflect.DeepEqual(expect, q) {
			return zero, bad
		}
		cost = charge
	} else if witness != nil || q.Price != nil || prev.Spent || q.Prefix != prev.Prefix || q.Next != prev.Next || q.Debit != prev.Debit+cost {
		return zero, bad
	}
	if cost > old.acquisitionRemaining() || h.Used != old.Used+cost || h.Work != 32*h.Used {
		return zero, bad
	}
	for _, k := range []string{"PreparedPeer", "Used", "Work"} {
		delete(fields, k)
		delete(prior, k)
	}
	if !retainedFieldsEqualV1(fields, prior) {
		return zero, bad
	}
	ctx, cancel := x.executionContext(ctx)
	defer cancel()
	var m []PreparedMember
	if witness != nil {
		m = witness.members
	} else {
		m, _, e = LookupPreparedOrdinal(ctx, func(ref publication.StoredObject) ([]byte, error) {
			return publication.ReadObject(r, "folder-prepared-page-", ref)
		}, h.RunID, &x, q.Next, PreparedLookupAllowance)
		if e != nil {
			return zero, e
		}
	}
	n := int(q.Next)
	total := x.Plan.Ranges
	p := FolderPartitionsV2{root: r, run: h.RunID, den: "sha256:" + en.Last, plan: censussourceplan.Plan{Identity: x.Plan.Identity}, native: &x.Plan, windowBase: n, windowTotal: int(total), sizes: map[string]uint32{}, eligible: map[string]bool{}, digests: map[string][32]byte{}, readBytes: en.MetadataBytes, windows: w.Count, peak: w.Peak}
	for _, v := range m {
		p.plan.Files = append(p.plan.Files, v.File)
		p.sizes[v.File.URI] = v.Size
		p.eligible[v.File.URI] = v.Eligible
		p.digests[v.File.URI] = v.Digest
	}
	p.plan.Partitions = []censussourceplan.Partition{{Ordinal: n, Members: p.plan.Files}}
	var c *folderCursorV2
	var state folderCursorState
	cap := NewInventoryNativeProfileV1().Allocation
	for i, v := range cap {
		if v > ^uint64(0)/total {
			return zero, bad
		}
		cap[i] *= total
	}
	if n == 0 {
		c, state, e = p.startFrozenWindow(ctx, total, cap, w)
	} else {
		var prefix CapturedRangePrefix
		b, e := publication.ReadObject(r, "folder-prefix-", q.Prefix)
		if e != nil || json.Unmarshal(b, &prefix) != nil || prefix.Ordinal != n-1 {
			return zero, bad
		}
		key := "inventory-folder-cursor-v2-" + h.RunID + ".json"
		raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, key, 8192)
		if e != nil || !bytes.Equal(raw, prefix.Cursor) || json.Unmarshal(raw, &state) != nil || state.Schema != folderCursorSchema || state.Run != h.RunID || state.Phase != "READY" || state.Plan != p.plan.Identity || state.Limit != total || state.Denominator != p.den || state.Next != q.Next || state.Spent != q.Next || state.Ceiling != cap {
			return zero, bad
		}
		c = &folderCursorV2{root: r, key: key, plan: p.plan, windowBase: n, windowTotal: int(total)}
	}
	if e != nil {
		return zero, e
	}
	// The durable mark is read only after the exact prior-head/range-price
	// paid-witness checks above. Unmarked preparations retain legacy dispatch.
	directCleanup := (x.PreparedDirectCleanup && witness != nil && x.Cursor.RangePricing) || q.Next+1 < total
	if !directCleanup && witness != nil && x.Cursor.RangePricing && x.OperationOnly {
		// The paid witness is tied to this exact head above. Require the
		// persisted folder route as well; the lifetime policy alone is not
		// authority to skip group verification.
		var route struct {
			Options struct {
				FolderInvocation *bool
				TimeoutExplicit  *bool
			}
		}
		if json.Unmarshal(fields["NativePrep"], &route) == nil {
			o := route.Options
			directCleanup = o.FolderInvocation != nil && *o.FolderInvocation && o.TimeoutExplicit != nil && !*o.TimeoutExplicit
		}
	}
	// The incoming caller arrives only via the paid nonterminal inline dispatch.
	// The distinct mark comes from the exact committed head checked above.
	p.cursorCompletionCaller = preparedCursorCaller(caller, fields["NativePrep"], witness != nil && x.Cursor.RangePricing && q.Spent && q.Next+1 < total)
	if n == 0 { fmt.Fprintf(os.Stderr, "DENSE0 prepared service enter members=%d ranges=%d\n", len(m), total) }
	d, e := p.service(ctx, c, state, n, n+1, func(ordinal int, members []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error) {
		construction, err := construct(ordinal, members)
		construction.PreparedDirectCleanup = directCleanup
		return construction, err
	}, discover, transfer)
	if n == 0 { fmt.Fprintf(os.Stderr, "DENSE0 prepared service returned count=%d err=%v\n", len(d), e) }
	if e != nil || len(d) != 1 {
		if e != nil {
			return zero, e
		}
		return zero, bad
	}
	if q.Next+1 == total {
		p.auditRoot = audit.Root
		p.preparedExpiry = &x.Deadline
		result, err := p.capturedCursor(ctx, d[0], true)
		if err != nil {
			return zero, err
		}
		witness.finalPlan = &p
		witness.final = d[0]
		return result, nil
	}
	if caller != nil && d[0].captured.InlineEmpty {
		var mode struct {
			CallerBoundInlineCapture, CallerBoundFinalization, OperationOnly bool
			Deadline                                                         int64
		}
		if json.Unmarshal(fields["NativePrep"], &mode) != nil || !mode.CallerBoundInlineCapture || !mode.CallerBoundFinalization || !mode.OperationOnly || mode.Deadline != 0 || witness == nil || !x.Cursor.RangePricing {
			return zero, bad
		}
		result, err := p.CapturedBoundary(caller, d[0])
		return result, err
	}
	return p.CapturedBoundary(ctx, d[0])
}

// Not serializable or reconstructible by a caller. The service transition must
// consume this exact lookup's durable after-image; no second index scan.
type preparedCursorPolicy struct {
	CallerBoundCursorCompletion, CallerBoundInlineCapture, CallerBoundFinalization, PreparedDirectCleanup, OperationOnly bool
	Deadline                                                                                                             int64
}

func preparedCursorCaller(caller context.Context, raw []byte, exactPaidNonterminal bool) context.Context {
	var recorded preparedCursorPolicy
	if caller == nil || !exactPaidNonterminal || json.Unmarshal(raw, &recorded) != nil || !recorded.CallerBoundCursorCompletion || !recorded.CallerBoundInlineCapture || !recorded.CallerBoundFinalization || !recorded.PreparedDirectCleanup || !recorded.OperationOnly || recorded.Deadline != 0 {
		return nil
	}
	return caller
}

type PreparedWitness struct {
	finalPlan *FolderPartitionsV2
	final     PartitionExecutionV2
	root      *publication.Root
	after     []byte
	members   []PreparedMember
	source    uint64
}

func terminalAuditReady(a PreparedTerminalAudit, x PreparedIndex, q PreparedPeerHead) bool {
	return x.Cursor.RangePricing && q.Next+1 == x.Plan.Ranges && a.Valid(x.Plan.Ranges, x.Plan.Members, x.Plan.SourceDebit) && a.Remaining == 0 && !a.Spent && a.AggregatePaid != 0
}
func (w *PreparedWitness) TakeTerminal() (FolderPartitionsV2, []PartitionExecutionV2, bool) {
	if w == nil || w.finalPlan == nil {
		return FolderPartitionsV2{}, nil, false
	}
	p := *w.finalPlan
	w.finalPlan = nil
	return p, []PartitionExecutionV2{w.final}, true
}
func (w *PreparedWitness) SourceQuote() uint64 { return w.source }
func ReadPaidPreparedWitness(ctx context.Context, proof publication.BoundFileCommit) (*PreparedWitness, error) {
	bad := ErrDiscoveryProvenance
	r, key, b, a, e := proof.Take(ctx)
	if e != nil {
		return nil, e
	}
	h, fields, e := inventoryParentDecodeContextV1(ctx, a)
	old, prior, oe := inventoryParentDecodeContextV1(ctx, b)
	var x PreparedIndex
	var q, prev PreparedPeerHead
	var audit PreparedTerminalAudit
	if e != nil || oe != nil || key != "inventory-run-"+h.RunID+".json" || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || json.Unmarshal(fields["NativePrep"], &x) != nil || x.Stage != "PREPARED" || x.Cursor.Rows != x.Plan.Regular || x.Cursor.SourceSpend != x.Plan.SourceDebit || x.Cursor.Members != x.Plan.Members || json.Unmarshal(fields["PreparedPeer"], &q) != nil || !q.Valid(x.Plan.Ranges, x.Plan.SourceDebit) || q.Next+1 == x.Plan.Ranges && (json.Unmarshal(fields["PreparedAudit"], &audit) != nil || !terminalAuditReady(audit, x, q)) {
		return nil, bad
	}
	if prior["PreparedPeer"] != nil && (json.Unmarshal(prior["PreparedPeer"], &prev) != nil || !prev.Valid(x.Plan.Ranges, x.Plan.SourceDebit)) {
		return nil, bad
	}
	expected, cost, ok := prev.LookupClaim(x.Cursor, old.acquisitionRemaining())
	if !ok || !reflect.DeepEqual(expected, q) || h.Used != old.Used+cost || h.Work != 32*h.Used {
		return nil, bad
	}
	for _, k := range []string{"PreparedPeer", "Used", "Work"} {
		delete(fields, k)
		delete(prior, k)
	}
	if !retainedFieldsEqualV1(fields, prior) {
		return nil, bad
	}
	ctx, cancel := x.executionContext(ctx)
	defer cancel()
	m, _, e := LookupPreparedOrdinal(ctx, func(ref publication.StoredObject) ([]byte, error) {
		return publication.ReadObject(r, "folder-prepared-page-", ref)
	}, h.RunID, &x, q.Next, cost-LookupHeadControl)
	if e != nil {
		return nil, e
	}
	w := &PreparedWitness{root: r, after: a, members: m}
	for _, v := range m {
		if v.Size == 0 || v.Digest == ([32]byte{}) {
			return nil, bad
		}
		w.source += 4 * (uint64(v.Size) + 1)
	}
	if w.source > x.Plan.SourceDebit {
		return nil, bad
	}
	return w, nil
}
