package inventorysuccessor

import (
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

// No caller-supplied member, cursor, digest or ordinal is accepted. Take the
// exact paid head transition and derive those fields from committed objects.
func ServicePreparedOrdinal(ctx context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (CapturedRangePrefix, error) {
	return servicePrepared(ctx, proof, nil, construct, discover, transfer)
}
func (w *PreparedWitness) Service(ctx context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (CapturedRangePrefix, error) {
	if w == nil {
		return CapturedRangePrefix{}, ErrDiscoveryProvenance
	}
	return servicePrepared(ctx, proof, w, construct, discover, transfer)
}
func servicePrepared(ctx context.Context, proof publication.BoundFileCommit, witness *PreparedWitness, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (CapturedRangePrefix, error) {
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
	if e != nil || oe != nil || key != "inventory-run-"+h.RunID+".json" || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || json.Unmarshal(fields["NativePrep"], &x) != nil || x.Stage != "PREPARED" || x.Cursor.Rows != x.Plan.Regular || x.Cursor.Members != x.Plan.Members || x.Cursor.SourceSpend != x.Plan.SourceDebit || json.Unmarshal(fields["PreparedPeer"], &q) != nil || !q.Spent || !q.Valid(x.Plan.Ranges, x.Plan.SourceDebit) || q.Next+1 >= x.Plan.Ranges || json.Unmarshal(fields["Enumeration"], &en) != nil || !en.Closed || json.Unmarshal(fields["IndexWindows"], &w) != nil || !w.Valid(en.MetadataBytes, en.Claims) {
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
		remaining, funded := old.acquisitionBalance(lookup + LookupHeadControl)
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
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, x.Deadline))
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
	d, e := p.service(ctx, c, state, n, n+1, construct, discover, transfer)
	if e != nil || len(d) != 1 {
		if e != nil {
			return zero, e
		}
		return zero, bad
	}
	return p.CapturedBoundary(ctx, d[0])
}

// Not serializable or reconstructible by a caller. The service transition must
// consume this exact lookup's durable after-image; no second index scan.
type PreparedWitness struct {
	root    *publication.Root
	after   []byte
	members []PreparedMember
	source  uint64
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
	if e != nil || oe != nil || key != "inventory-run-"+h.RunID+".json" || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || json.Unmarshal(fields["NativePrep"], &x) != nil || x.Stage != "PREPARED" || x.Cursor.Rows != x.Plan.Regular || x.Cursor.SourceSpend != x.Plan.SourceDebit || x.Cursor.Members != x.Plan.Members || json.Unmarshal(fields["PreparedPeer"], &q) != nil || !q.Valid(x.Plan.Ranges, x.Plan.SourceDebit) || q.Next+1 >= x.Plan.Ranges {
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
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, x.Deadline))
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
