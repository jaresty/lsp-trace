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
	"time"
)

type TwoRangeSnapshot struct {
	Run, Den string
	Plan     censussourceplan.Plan
	Sizes    map[string]uint32
	Eligible map[string]bool
	Digests  map[string][32]byte
}
type TwoRangePrefix struct {
	Observation, Completion string
	Captured                RangeCapture
	Cursor                  json.RawMessage
}

func (p FolderPartitionsV2) FreezeDebit() uint64 {
	if p.Count() != 2 || len(p.plan.Files) > 32 {
		return 0
	}
	n := uint64(4 << 20)
	for _, f := range p.plan.Files {
		n += 4 * (uint64(p.sizes[f.URI]) + 1)
	}
	return n
}
func (p *FolderPartitionsV2) FreezeTwoRanges(ctx context.Context, workspace string, proof publication.BoundFileCommit) (TwoRangeSnapshot, error) {
	root, key, old, after, e := proof.Take(ctx)
	parent, pf, e0 := inventoryParentDecodeV1(old)
	h, fields, e1 := inventoryParentDecodeV1(after)
	var paid struct {
		Stage    string
		Debit    uint64
		Deadline int64
	}
	if e != nil || e0 != nil || e1 != nil || root != p.root || key != "inventory-run-"+p.run+".json" || pf["TwoRange"] != nil || parent.Phase != "FirstFolderPartitionsV2" || parent.Status != "CLAIMED" || "sha256:"+parent.TaskID != digest(p.before) || h.RunID != p.run || json.Unmarshal(fields["TwoRange"], &paid) != nil || paid.Stage != "FREEZING" || paid.Debit != p.FreezeDebit() || paid.Debit > parent.acquisitionRemaining() || h.Used != parent.Used+paid.Debit || h.Work != h.Used*32 || time.Now().UnixNano() >= paid.Deadline {
		return TwoRangeSnapshot{}, ErrDiscoveryProvenance
	}
	for _, k := range []string{"TwoRange", "Used", "Work"} {
		delete(fields, k)
		delete(pf, k)
	}
	if !retainedFieldsEqualV1(pf, fields) || p.FreezeDebit() == 0 {
		return TwoRangeSnapshot{}, ErrDiscoveryProvenance
	}
	p.digests = map[string][32]byte{}
	for _, f := range p.plan.Files {
		v, e := sessionruntime.FrozenMemberDigest(ctx, workspace, f.Path, f.URI, p.sizes[f.URI])
		if e != nil {
			return TwoRangeSnapshot{}, e
		}
		p.digests[f.URI] = v
	}
	return TwoRangeSnapshot{p.run, p.den, p.plan, p.sizes, p.eligible, p.digests}, nil
}
func (p FolderPartitionsV2) CapturedFirst(ctx context.Context, d PartitionExecutionV2) (TwoRangePrefix, error) {
	b, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, p.root, "inventory-folder-cursor-v2-"+p.run+".json", 8192)
	var s folderCursorState
	if e != nil || !bytes.Equal(b, d.cursorAfter) || json.Unmarshal(b, &s) != nil || s.Run != p.run || s.Plan != p.plan.Identity || s.Denominator != p.den || s.Next != 1 || s.Spent != 1 || s.Phase != "READY" || s.Limit != 2 || d.Ordinal != 0 || d.captured.Observation != d.observation || !d.captured.Ref.Valid() {
		return TwoRangePrefix{}, ErrDiscoveryProvenance
	}
	return TwoRangePrefix{d.observation, d.completion, d.captured, b}, nil
}
func (s TwoRangeSnapshot) Resume(ctx context.Context, r *publication.Root, prefix TwoRangePrefix, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) (p FolderPartitionsV2, done []PartitionExecutionV2, err error) {
	bad := ErrDiscoveryProvenance
	root, keyName, old, after, pe := proof.Take(ctx)
	h, fields, he := inventoryParentDecodeV1(after)
	_, pf, oe := inventoryParentDecodeV1(old)
	type record struct {
		Stage            string
		Debit            uint64
		Deadline         int64
		Snapshot, Prefix publication.StoredObject
	}
	var a, b record
	if pe != nil || he != nil || oe != nil || root != r || keyName != "inventory-run-"+s.Run+".json" || h.RunID != s.Run || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || json.Unmarshal(fields["TwoRange"], &a) != nil || json.Unmarshal(pf["TwoRange"], &b) != nil || a.Stage != "SPENT_1" || b.Stage != "NEXT_1" || time.Now().UnixNano() >= a.Deadline {
		return p, nil, bad
	}
	a.Stage = b.Stage
	delete(fields, "TwoRange")
	delete(pf, "TwoRange")
	if a != b || !retainedFieldsEqualV1(fields, pf) || !a.Snapshot.Valid() || a.Snapshot.Bytes > 128<<10 || !a.Prefix.Valid() || a.Prefix.Bytes > 16384 {
		return p, nil, bad
	}
	rawManifest, me := publication.ReadObject(r, "folder-frozen-", a.Snapshot)
	var m struct {
		Snapshot json.RawMessage
		Deadline int64
	}
	snap, _ := json.Marshal(s)
	px, _ := json.Marshal(prefix)
	if me != nil || json.Unmarshal(rawManifest, &m) != nil || m.Deadline != a.Deadline || !bytes.Equal(m.Snapshot, snap) || len(px) != a.Prefix.Bytes || digest(px) != "sha256:"+a.Prefix.ID {
		return p, nil, bad
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, a.Deadline))
	defer cancel()
	if len(s.Plan.Partitions) != 2 || censussourceplan.Validate(s.Plan, 16) != nil || len(s.Plan.Files) != len(s.Digests) {
		return p, nil, bad
	}
	for _, f := range s.Plan.Files {
		if s.Digests[f.URI] == ([32]byte{}) || s.Sizes[f.URI] == 0 {
			return p, nil, bad
		}
	}
	p = FolderPartitionsV2{progress: ConfirmedRangeProgress{Next: 1, Spent: 1, Captured: 1}, root: r, run: s.Run, den: s.Den, plan: s.Plan, sizes: s.Sizes, eligible: s.Eligible, digests: s.Digests}
	key := "inventory-folder-cursor-v2-" + s.Run + ".json"
	cursorBytes, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, key, 8192)
	var state folderCursorState
	if e != nil || !bytes.Equal(cursorBytes, prefix.Cursor) || json.Unmarshal(cursorBytes, &state) != nil || state.Schema != folderCursorSchema || state.Next != 1 || state.Spent != 1 || state.Limit != 2 || state.Denominator != s.Den || state.Plan != s.Plan.Identity || state.Run != s.Run || state.Phase != "READY" {
		return p, nil, bad
	}
	child, e := r.OpenPrivateChild(fmt.Sprintf("partition-%s-%06d", s.Run, 0), false)
	if e != nil {
		return p, nil, e
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, child, "observation.json", 1<<20)
	ce := child.Close()
	if e != nil || ce != nil || digest(raw) != prefix.Observation {
		return p, nil, bad
	}
	prev := PartitionExecutionV2{Ordinal: 0, captured: prefix.Captured, observation: prefix.Observation, completion: prefix.Completion}
	rest, e := p.service(ctx, &folderCursorV2{root: r, key: key, plan: s.Plan}, state, 1, 2, construct, discover, transfer)
	return p, append([]PartitionExecutionV2{prev}, rest...), e
}
