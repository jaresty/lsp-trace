//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"sync/atomic"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
)

type segmentWitness struct {
	digest [32]byte
	length uint64
}

// FolderMembershipIndex records the exact segment encoding produced by each
// paid batch. It carries no source contents, open cursor, or acquisition grant.
type FolderMembershipIndex struct {
	run, policy               string
	windows, peak             uint64
	c                         scopejob.Config
	dfs                       scopejob.EnumerationReplay
	stream                    bool
	segments, prepaid         int
	pagePeak, orderedDebit    uint64
	pageShort                 bool
	chain                     []segmentWitness
	paged                     bool
	compact, expanded         uint64
	files                     []FrozenFolderFileV1
	last                      string
	steps, total, work, space uint64
	done, failed, unsupported bool
	used                      atomic.Bool
}

func NewFolderMembershipIndex(run string, c scopejob.Config) (*FolderMembershipIndex, error) {
	return NewPolicyFolderMembershipIndex(run, c, scopejob.InventoryExtensionFunding)
}
func NewPolicyFolderMembershipIndex(run string, c scopejob.Config, policy string) (*FolderMembershipIndex, error) {
	cc, e := scopejob.Canonical(c)
	if !scopejob.ExtensionTraversal(policy) || e != nil || !reflect.DeepEqual(c, cc) || !hashV2("sha256:"+run) {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	return &FolderMembershipIndex{run: run, policy: policy, c: cc, space: newFolderControlBudget().descriptor}, nil
}

// ReserveFreshPage runs before the durable claim CAS. Failure of that CAS
// discards this live owner; status/reopen cannot reconstruct its schedule.
func (x *FolderMembershipIndex) ReserveFreshPage(available uint64) bool {
	_, _, _, ok := scopejob.ReserveNativeRunPage(available)
	if !ok || x.policy != scopejob.InventoryReadbackFunding || x.prepaid != x.segments || x.failed || x.done {
		return false
	}
	x.prepaid++
	return true
}

// EncodeBatch is the only producer. It validates the actual cursor batch and
// encodes it once. The owner publishes those same bytes and commits the returned
// digest only after verified publication. There is no caller-supplied row list.
func (x *FolderMembershipIndex) EncodeBatch(ctx context.Context, batch scopejob.EnumerationBatch, steps uint64) (raw []byte, digestHex string, err error) {
	defer func() {
		if err != nil {
			x.failed = true
		}
	}()
	bad := ErrPrivateDiscoveryOperationV2
	if x.failed || x.done || ctx == nil || ctx.Err() != nil || x.steps >= x.c.Budget.Steps || steps != min(scopejob.BatchSteps, x.c.Budget.Steps-x.steps) {
		return nil, "", bad
	}
	s := struct {
		Schema, RunID, Previous string
		Index                   int
		Steps                   uint64
		Batch                   scopejob.EnumerationBatch
	}{scopejob.InventorySegmentSchema(x.policy, true), x.run, x.last, x.segments, steps, batch}
	w, ok := scopejob.InventoryEnumerationWork(x.policy, x.c, s.Steps)
	if !ok || w > x.c.Budget.Work-x.work {
		return nil, "", bad
	}
	if err = x.dfs.Apply(ctx, x.c, s.Batch, s.Steps); err != nil {
		return nil, "", err
	}
	if x.policy == scopejob.InventoryReadbackFunding && (x.space < 40 || fastTerminalForceStream() && !x.stream) {
		x.dropCache()
	}
	if x.policy == scopejob.InventoryReadbackFunding && (x.space < 40 || fastTerminalForceStream() && !x.stream) {
		if x.prepaid != x.segments+1 {
			return nil, "", bad
		}
		x.stream = true
		x.chain = nil
	}
	if !x.stream && !takeControl(&x.space, 1, 40) {
		return nil, "", bad
	}
	raw, err = json.Marshal(s)
	if err != nil || uint64(len(raw)) > scopejob.SegmentBytes || uint64(len(raw)) > x.c.Budget.RetainedBytes-x.total {
		return nil, "", bad
	}
	digest := sha256.Sum256(raw)
	if !x.stream {
		x.chain = append(x.chain, segmentWitness{digest, uint64(len(raw))})
	}
	x.segments++
	x.pagePeak = max(x.pagePeak, uint64(len(raw)))
	pageCost := 4 * uint64(len(raw))
	x.last = fmt.Sprintf("%x", digest)
	x.steps += s.Steps
	x.work += w
	x.total += uint64(len(raw))
	x.failed = s.Batch.Reason != "" // record the partial batch but never extend it
	x.done = s.Batch.Done && !x.failed
	for j, r := range s.Batch.Records {
		if r.UnknownDescendants || !r.MetadataObserved {
			x.unsupported = true
		}
		if r.Kind == "DIRECTORY" {
			continue
		}
		if r.Kind != "REGULAR_FILE" || (r.Role != "SUPPORTED_UNACQUIRED" && r.Role != "NOT_SOURCE") {
			x.unsupported = true
			continue
		}
		// Keep relative metadata only; no repeated workspace prefix or URI
		// in the live index. Full descriptors pay their separate consumer lane.
		cost := uint64(64 + len(r.Path) + len(r.Role) + len(r.LanguageID))
		if x.policy == scopejob.InventoryReadbackFunding {
			pageCost += 16 * cost
			if x.stream {
				continue
			}
			full := filepath.Join(x.c.Workspace, r.Path)
			uri := (&url.URL{Scheme: "file", Path: full}).String()
			x.expanded += uint64(64 + len(full) + len(uri) + len(r.Role) + len(r.LanguageID))
			if cost > x.space || x.expanded > newFolderControlBudget().descriptor {
				x.dropCache()
			}
			if x.paged {
				continue
			}
		}
		if !takeControl(&x.space, 1, cost) {
			return nil, "", bad
		}
		x.compact += cost
		x.files = append(x.files, FrozenFolderFileV1{Size: r.Size, Segment: s.Index, Record: j, Path: r.Path, Language: r.LanguageID, Role: r.Role})
	}
	// The retained readback escrow is per claim. Never use a short page's
	// unused balance to admit a more expensive sibling.
	x.orderedDebit += pageCost
	if pageCost > scopejob.OrderedPageControl {
		x.pageShort = true
	}
	if x.prepaid == x.segments && x.paged && !x.stream && x.policy == scopejob.InventoryReadbackFunding {
		base, ok := IndexedOwnerDebit(x.policy, x.segments, uint64(x.segments)*scopejob.ReadbackBytesPerClaim, x.total)
		p := IntegrityWindowPlan{PageControl: x.pageCharge()}
		if _, fits := p.AddPageDebit(base, ok); !fits {
			x.stream = true
			x.chain = nil
		}
	}
	return raw, x.last, nil
}

// NeedsMembershipPages is a routing hint. Neither it nor a page is a permit.
func (x *FolderMembershipIndex) NeedsMembershipPages() bool { return x != nil && x.paged }
func (x *FolderMembershipIndex) dropCache() {
	x.space += x.compact
	x.compact = 0
	x.files = nil
	x.paged = true
}
func (x *FolderMembershipIndex) pageCharge() uint64 { return 4*x.total + 16*x.expanded }
func (x *FolderMembershipIndex) Closure(run, last string, n int, steps, work, total uint64) (scopejob.Counts, bool) {
	if x == nil || x.failed || !x.done || run != x.run || last != x.last || x.segments != n || total != x.total || steps != x.steps || work != x.work {
		return scopejob.Counts{}, false
	}
	return x.dfs.Counts(), true
}
func IndexedPartitionDebit(n uint64) (uint64, bool) {
	base := InventoryNativeControlBytesV1 - newFolderControlBudget().segment
	if n == 0 || n > (64<<20)-base {
		return 0, false
	}
	return base + n, true
}

// IndexedOwnerDebit authenticates the source of funding instead of discounting
// an over-limit quote. Only v8 committed claims contain readback escrow.
func IndexedOwnerDebit(policy string, claims int, reserved, n uint64) (uint64, bool) {
	if !scopejob.ExtensionTraversal(policy) || !scopejob.ReadbackReserveValid(policy, claims, reserved) {
		return 0, false
	}
	if policy != scopejob.InventoryReadbackFunding {
		return IndexedPartitionDebit(n)
	}
	if n == 0 || n > reserved {
		return 0, false
	}
	// Charge the final metadata audit separately from the content escrow:
	// logical allowance for two revision stamps, ordinal/name and digest work.
	const perExtentControl = 256
	base := InventoryNativeControlBytesV1 - newFolderControlBudget().segment
	if uint64(claims) > ((64<<20)-base)/perExtentControl {
		return 0, false
	}
	return base + uint64(claims)*perExtentControl, true
}

// The native single-window claim already reserves two complete control
// profiles. Do not route more than a single existing integrity lane through it.
func SingleIndexFits(n uint64) bool { return n != 0 && n <= newFolderControlBudget().segment }
func (x *FolderMembershipIndex) preview(c scopejob.Config, en retainedEnumerationV1, run string) (FrozenFolderProjectionV1, error) {
	bad := ErrPrivateDiscoveryOperationV2
	if x == nil || x.paged || x.unsupported || !reflect.DeepEqual(c, x.c) || en.Policy != x.policy || !scopejob.ReadbackReserveValid(en.Policy, en.Claims, en.ReadbackReserved) || !en.Closed || en.Reason != "" || en.Claims != en.Batches {
		return FrozenFolderProjectionV1{}, bad
	}
	counts, ok := x.Closure(run, en.Last, en.Batches, en.Steps, en.PolicyWork, en.MetadataBytes)
	if !ok || counts.Selected == 0 || counts.Regular != uint64(len(x.files)) {
		return FrozenFolderProjectionV1{}, bad
	}
	budget := newFolderControlBudget()
	files := make([]FrozenFolderFileV1, 0, len(x.files))
	for _, f := range x.files {
		p := filepath.Join(c.Workspace, f.Path)
		f.URI = (&url.URL{Scheme: "file", Path: p}).String()
		if !takeControl(&budget.descriptor, 1, uint64(64+len(p)+len(f.URI)+len(f.Role)+len(f.Language))) {
			return FrozenFolderProjectionV1{}, bad
		}
		files = append(files, f)
	}
	return FrozenFolderProjectionV1{Files: files, Counts: counts, Denominator: "sha256:" + x.last}, nil
}
func (x *FolderMembershipIndex) verify(ctx context.Context, r *publication.Root, c scopejob.Config, en retainedEnumerationV1, run string) (FrozenFolderProjectionV1, uint64, error) {
	return x.verifyWindows(ctx, r, c, en, run, nil)
}
func (x *FolderMembershipIndex) verifyWindows(ctx context.Context, r *publication.Root, c scopejob.Config, en retainedEnumerationV1, run string, after func(uint64) error) (FrozenFolderProjectionV1, uint64, error) {
	return x.verifyPages(ctx, r, c, en, run, after, nil)
}
func (x *FolderMembershipIndex) verifyPages(ctx context.Context, r *publication.Root, c scopejob.Config, en retainedEnumerationV1, run string, after func(uint64) error, consume func(FrozenFolderFileV1) error) (FrozenFolderProjectionV1, uint64, error) {
	bad := ErrPrivateDiscoveryOperationV2
	if x == nil || !x.used.CompareAndSwap(false, true) {
		return FrozenFolderProjectionV1{}, 0, bad
	}
	var projection FrozenFolderProjectionV1
	var page func(int, []byte) error
	var regular, expanded uint64
	if x.paged {
		counts, ok := x.Closure(run, en.Last, en.Batches, en.Steps, en.PolicyWork, en.MetadataBytes)
		if !ok || consume == nil || x.unsupported || !reflect.DeepEqual(x.c, c) || en.Policy != x.policy || !en.Closed || en.Claims != en.Batches || en.Reason != "" || counts.Selected == 0 {
			return FrozenFolderProjectionV1{}, 0, bad
		}
		projection = FrozenFolderProjectionV1{Counts: counts, Denominator: "sha256:" + x.last}
		page = func(i int, b []byte) error {
			var s struct {
				RunID, Previous string
				Index           int
				Batch           struct {
					Records []scopejob.Record
					Done    bool
				}
			}
			prev := ""
			if i > 0 {
				prev = fmt.Sprintf("%x", x.chain[i-1].digest)
			}
			if json.Unmarshal(b, &s) != nil || s.Index != i || s.Previous != prev || s.RunID != run || s.Batch.Done != (i == len(x.chain)-1) || len(s.Batch.Records) > int(scopejob.BatchSteps) {
				return bad
			}
			for j, r := range s.Batch.Records {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if r.Kind == "DIRECTORY" {
					continue
				}
				if r.Kind != "REGULAR_FILE" || regular >= counts.Regular {
					return bad
				}
				full := filepath.Join(c.Workspace, r.Path)
				uri := (&url.URL{Scheme: "file", Path: full}).String()
				expanded += uint64(64 + len(full) + len(uri) + len(r.Role) + len(r.LanguageID))
				if expanded > x.expanded {
					return bad
				}
				if err := consume(FrozenFolderFileV1{Size: r.Size, Segment: i, Record: j, Path: r.Path, URI: uri, Language: r.LanguageID, Role: r.Role}); err != nil {
					return err
				}
				regular++
			}
			return nil
		}
	} else {
		var err error
		projection, err = x.preview(c, en, run)
		if err != nil {
			return FrozenFolderProjectionV1{}, 0, err
		}
	}
	child, e := r.OpenPrivateChild("inventory-scope-"+run, false)
	if e != nil {
		return FrozenFolderProjectionV1{}, 0, e
	}
	var dirRev [32]byte
	if x.policy == scopejob.InventoryReadbackFunding {
		dirRev, e = publication.PrivateChildRevision(ctx, r, "inventory-scope-"+run, child)
		if e != nil {
			child.Close()
			return FrozenFolderProjectionV1{}, 0, bad
		}
	}
	var names uint64
	if e = child.VisitNamesBounded(uint64(len(x.chain))+1, func(string) error { names++; return ctx.Err() }); e != nil || names != uint64(len(x.chain)) {
		child.Close()
		return FrozenFolderProjectionV1{}, 0, bad
	}
	var n uint64
	var w readbackWindows
	if x.policy == scopejob.InventoryReadbackFunding {
		n, w, e = verifyReadbackWindows(ctx, child, x.chain, en.MetadataBytes, en.ReadbackReserved, after, page)
		if e == nil {
			last, err := publication.PrivateChildRevision(ctx, r, "inventory-scope-"+run, child)
			if err != nil || last != dirRev {
				e = bad
			}
		}
	} else {
		for i, v := range x.chain {
			if e = publication.VerifyPrivateStream(ctx, child, fmt.Sprintf("segment-%08d.json", i), int64(v.length), fmt.Sprintf("sha256:%x", v.digest)); e != nil {
				break
			}
			n += v.length
		}
	}
	ce := child.Close()
	if e != nil || ce != nil || ctx.Err() != nil || n != en.MetadataBytes || x.paged && (regular != projection.Counts.Regular || expanded != x.expanded) {
		return FrozenFolderProjectionV1{}, n, bad
	}
	x.windows, x.peak = w.count, w.peak
	return projection, n, nil
}
