package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"reflect"
	"runtime/trace"
	"time"
)

type FrozenRangeSnapshot struct {
	NativeOrder *StagedNativePlan          `json:",omitempty"` // authenticated accounting of a fresh external plan; never a resume capability
	AuditV1     bool                       `json:",omitempty"`
	Pages       []publication.StoredObject `json:",omitempty"`
	Run, Den    string
	Plan        censussourceplan.Plan
	Sizes       map[string]uint32
	Eligible    map[string]bool
	Digests     map[string][32]byte
}
type CapturedRangePrefix struct {
	Ordinal                 int                      `json:",omitempty"`
	Previous                publication.StoredObject `json:",omitzero"`
	Before                  RangeCapture             `json:",omitzero"`
	Observation, Completion string
	Captured                RangeCapture
	Cursor                  json.RawMessage
}

func (p FolderPartitionsV2) FreezeDebit() uint64 {
	if p.Count() < 2 || p.Count() > 512 {
		return 0
	}
	n := uint64(4<<20) + uint64(p.Count()-2)*folderContinuationDebit
	if p.native != nil {
		return n + p.native.SourceDebit
	}
	for _, f := range p.plan.Files {
		n += 4 * (uint64(p.sizes[f.URI]) + 1)
	}
	return n
}
func (p *FolderPartitionsV2) FreezeRangeSources(ctx context.Context, workspace string, proof publication.BoundFileCommit) (FrozenRangeSnapshot, error) {
	root, key, old, after, e := proof.Take(ctx)
	parent, pf, e0 := inventoryParentDecodeV1(old)
	h, fields, e1 := inventoryParentDecodeV1(after)
	var paid struct {
		Stage    string
		Debit    uint64
		Deadline int64
	}
	if e != nil || e0 != nil || e1 != nil || root != p.root || key != "inventory-run-"+p.run+".json" || pf["TwoRange"] != nil || parent.Phase != "FirstFolderPartitionsV2" || parent.Status != "CLAIMED" || "sha256:"+parent.TaskID != digest(p.before) || h.RunID != p.run || json.Unmarshal(fields["TwoRange"], &paid) != nil || paid.Stage != "FREEZING" || paid.Debit != p.FreezeDebit() || paid.Debit > parent.acquisitionRemaining() || h.Used != parent.Used+paid.Debit || h.Work != h.Used*32 || time.Now().UnixNano() >= paid.Deadline {
		return FrozenRangeSnapshot{}, ErrDiscoveryProvenance
	}
	for _, k := range []string{"TwoRange", "Used", "Work"} {
		delete(fields, k)
		delete(pf, k)
	}
	if !retainedFieldsEqualV1(pf, fields) || p.FreezeDebit() == 0 {
		return FrozenRangeSnapshot{}, ErrDiscoveryProvenance
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, paid.Deadline))
	defer cancel()
	if p.native != nil {
		return p.freezeOrdered(ctx, workspace)
	}
	s := FrozenRangeSnapshot{Run: p.run, Den: p.den, Plan: p.plan, Sizes: p.sizes, Eligible: p.eligible}
	if p.Count() > 2 {
		out, first, err := s.freezePages(ctx, p.root, func(f censusacquisition.SourceFile) ([32]byte, error) {
			return sessionruntime.FrozenMemberDigest(ctx, workspace, f.Path, f.URI, p.sizes[f.URI])
		})
		if err != nil {
			return FrozenRangeSnapshot{}, err
		}
		p.digests = first
		return out, nil
	}
	p.digests = map[string][32]byte{}
	for _, f := range p.plan.Files {
		v, e := sessionruntime.FrozenMemberDigest(ctx, workspace, f.Path, f.URI, p.sizes[f.URI])
		if e != nil {
			return FrozenRangeSnapshot{}, e
		}
		p.digests[f.URI] = v
	}
	s.Digests = p.digests
	return s, nil
}
func (p FolderPartitionsV2) CapturedBoundary(ctx context.Context, d PartitionExecutionV2) (CapturedRangePrefix, error) {
	return p.capturedCursor(ctx, d, false)
}
func (p FolderPartitionsV2) capturedCursor(ctx context.Context, d PartitionExecutionV2, terminal bool) (CapturedRangePrefix, error) {
	phase := "READY"
	if terminal {
		phase = "DONE"
	}
	b, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, p.root, "inventory-folder-cursor-v2-"+p.run+".json", 8192)
	var s folderCursorState
	if e != nil || !bytes.Equal(b, d.cursorAfter) || json.Unmarshal(b, &s) != nil || s.Run != p.run || s.Plan != p.plan.Identity || s.Denominator != p.den || s.Next != uint64(d.Ordinal+1) || s.Next != s.Spent || s.Phase != phase || s.Limit != uint64(p.Count()) || d.Ordinal < 0 || (d.Ordinal == p.Count()-1) != terminal || d.Ordinal >= p.Count() || d.captured.Observation != d.observation || !d.captured.Ref.Valid() {
		return CapturedRangePrefix{}, ErrDiscoveryProvenance
	}
	return CapturedRangePrefix{Ordinal: d.Ordinal, Observation: d.observation, Completion: d.completion, Captured: d.captured, Cursor: b}, nil
}
func (s FrozenRangeSnapshot) Resume(ctx context.Context, r *publication.Root, prefix CapturedRangePrefix, proof publication.BoundFileCommit, rawManifest []byte, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (p FolderPartitionsV2, done []PartitionExecutionV2, err error) {
	bad := ErrDiscoveryProvenance
	root, keyName, old, after, pe := proof.Take(ctx)
	h, fields, he := inventoryParentDecodeV1(after)
	_, pf, oe := inventoryParentDecodeV1(old)
	type record struct {
		Audit            *FinalRangeAudit `json:",omitempty"`
		Next             int              `json:",omitempty"`
		Stage            string
		Debit            uint64
		Deadline         int64
		Snapshot, Prefix publication.StoredObject
	}
	var a, b record
	if pe != nil || he != nil || oe != nil || root != r || keyName != "inventory-run-"+s.Run+".json" || h.RunID != s.Run || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || json.Unmarshal(fields["TwoRange"], &a) != nil || json.Unmarshal(pf["TwoRange"], &b) != nil || !(a.Stage == "SPENT_1" && b.Stage == "NEXT_1" && a.Next == 0 || a.Stage == "SPENT" && b.Stage == "NEXT" && a.Next > 0) || time.Now().UnixNano() >= a.Deadline {
		return p, nil, bad
	}
	a.Stage = b.Stage
	delete(fields, "TwoRange")
	delete(pf, "TwoRange")
	if !reflect.DeepEqual(a, b) || !retainedFieldsEqualV1(fields, pf) || !a.Snapshot.Valid() || a.Snapshot.Bytes > 128<<10 || !a.Prefix.Valid() || a.Prefix.Bytes > 16384 {
		return p, nil, bad
	}
	if len(rawManifest) != a.Snapshot.Bytes || digest(rawManifest) != "sha256:"+a.Snapshot.ID {
		return p, nil, bad
	}
	var m struct {
		Snapshot json.RawMessage
		Deadline int64
	}
	snap, _ := json.Marshal(s)
	px, _ := json.Marshal(prefix)
	if json.Unmarshal(rawManifest, &m) != nil || m.Deadline != a.Deadline || !bytes.Equal(m.Snapshot, snap) || len(px) != a.Prefix.Bytes || digest(px) != "sha256:"+a.Prefix.ID {
		return p, nil, bad
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, a.Deadline))
	defer cancel()
	n := prefix.Ordinal + 1
	total := len(s.Pages)
	if total == 0 {
		total = 2
		if n != 1 || a.Next != 0 {
			return p, nil, bad
		}
	} else {
		if a.Snapshot.Bytes > FolderRangeIndexMax || a.Prefix.Bytes > FolderRangePrefixMax || total < 3 || total > 512 || n <= 0 || n >= total || n != a.Next {
			return p, nil, bad
		}
		if p := s.NativeOrder; p != nil && (!s.AuditV1 || !p.Root.Valid() || p.Identity != s.Plan.Identity || p.Ranges != uint64(total) || p.Members > p.Regular || p.ScanDebit > p.StageDebit || p.StageDebit > p.StageReserved || p.SourceDebit+(4<<20)+uint64(total-2)*folderContinuationDebit != a.Debit) {
			return FolderPartitionsV2{}, nil, bad
		}
		if s.AuditV1 && n+1 == total && (a.Audit == nil || !a.Audit.Valid(n, "SPENT") || a.Audit.Remaining != 0) {
			return p, nil, bad
		}
		var err error
		s, err = s.loadPages(ctx, r, n, n+1 == total && !s.AuditV1)
		if err != nil {
			return p, nil, err
		}
	}
	if (!s.AuditV1 && len(s.Plan.Partitions) != total || s.AuditV1 && len(s.Plan.Partitions) != 1) || (n+1 == total && !s.AuditV1 && censussourceplan.Validate(s.Plan, 16) != nil) || len(s.Plan.Files) != len(s.Digests) {
		return p, nil, bad
	}
	for _, f := range s.Plan.Files {
		if s.Digests[f.URI] == ([32]byte{}) || s.Sizes[f.URI] == 0 {
			return p, nil, bad
		}
	}
	p = FolderPartitionsV2{progress: ConfirmedRangeProgress{Next: uint64(n), Spent: uint64(n), Captured: uint64(n)}, root: r, run: s.Run, den: s.Den, plan: s.Plan, sizes: s.Sizes, eligible: s.Eligible, digests: s.Digests}
	if s.AuditV1 {
		p.windowBase = n
		p.windowTotal = total
		if n+1 == total {
			p.auditRoot = a.Audit.Root
			var caps uint64
			for _, v := range s.Sizes {
				caps += 4 * (uint64(v) + 1)
			}
			if (4<<20)+uint64(total-2)*folderContinuationDebit+a.Audit.SourceDebit+caps != a.Debit {
				return p, nil, bad
			}
		}
	}
	if !s.AuditV1 && n+1 == total && p.FreezeDebit() != a.Debit {
		return p, nil, bad
	}
	key := "inventory-folder-cursor-v2-" + s.Run + ".json"
	cursorBytes, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, key, 8192)
	var state folderCursorState
	if e != nil || !bytes.Equal(cursorBytes, prefix.Cursor) || json.Unmarshal(cursorBytes, &state) != nil || state.Schema != folderCursorSchema || state.Next != uint64(n) || state.Spent != state.Next || state.Limit != uint64(total) || state.Denominator != s.Den || state.Plan != s.Plan.Identity || state.Run != s.Run || state.Phase != "READY" {
		return p, nil, bad
	}
	child, e := r.OpenPrivateChild(fmt.Sprintf("partition-%s-%06d", s.Run, n-1), false)
	if e != nil {
		return p, nil, e
	}
	obsLimit := int64(1 << 20)
	if total > 2 {
		obsLimit = folderPriorObservationMax
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, child, "observation.json", obsLimit)
	ce := child.Close()
	if e != nil || ce != nil || digest(raw) != prefix.Observation {
		return p, nil, bad
	}
	prev := PartitionExecutionV2{Ordinal: n - 1, captured: prefix.Captured, observation: prefix.Observation, completion: prefix.Completion}
	if n+1 == total && !s.AuditV1 {
		done = make([]PartitionExecutionV2, total)
		done[n-1] = prev
		for i := n - 2; i >= 0; i-- {
			if !prefix.Previous.Valid() || prefix.Previous.Bytes > 16384 {
				return p, nil, bad
			}
			b, e := publication.ReadObject(r, "folder-prefix-", prefix.Previous)
			var old CapturedRangePrefix
			if e != nil || ctx.Err() != nil || json.Unmarshal(b, &old) != nil || old.Ordinal != i || old.Captured != prefix.Before {
				return p, nil, bad
			}
			done[i] = PartitionExecutionV2{Ordinal: i, captured: old.Captured, observation: old.Observation, completion: old.Completion}
			prefix = old
		}
		if prefix.Previous != (publication.StoredObject{}) || prefix.Before != (RangeCapture{}) {
			return p, nil, bad
		}
	}
	if s.AuditV1 && n+1 == total && trace.IsEnabled() {
		trace.Logf(ctx, "folder.final.acquisition", "total=%d pageReads=1 pageBytes=%d manifestBytes=%d immediatePrefixBytes=%d ancestorPrefixReads=0 members=%d digests=%d planSlots=%d priorExecutionSlots=%d observationBytes=%d freezeDebit=%d auditDebit=%d", total, s.Pages[n].Bytes, len(rawManifest), len(px), len(s.Plan.Files), len(s.Digests), len(s.Plan.Partitions), len(done), len(raw), a.Debit, a.Audit.Spend)
	}
	rest, e := p.service(ctx, &folderCursorV2{root: r, key: key, plan: s.Plan, windowBase: p.windowBase, windowTotal: p.windowTotal}, state, n, n+1, construct, discover, transfer)
	if e != nil {
		return p, nil, e
	}
	if n+1 != total || s.AuditV1 {
		return p, rest, nil
	}
	done[n] = rest[0]
	return p, done, nil
}
