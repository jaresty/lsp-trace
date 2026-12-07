//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"reflect"
)

// VerifiedFolderDenominator reports successful membership verification at the
// boundary where the downstream native planner still requires aggregate input.
// It is not a permit, cursor or completion of inventory acquisition.
type VerifiedFolderDenominator struct {
	prepPlan                                                  StagedNativePlan
	prepHead                                                  string
	prepDeadline                                              int64
	NativePlan                                                *StagedNativePlan `json:",omitempty"`
	Run, Tail, Ordered                                        string
	Regular, Pages, ContentBytes, LogicalBytes, PeakPageBytes uint64
}

func (*VerifiedFolderDenominator) Error() string {
	return "folder denominator verified; bounded downstream native plan unavailable"
}

// The committed segment already IS a witness page: its predecessor hash makes
// reverse traversal independently authenticated before any record is decoded.
// Cons the records in reverse traversal order to commit their forward order.
// The list element is the complete exact JSON record with length framing.
func (x *FolderMembershipIndex) verifyStream(ctx context.Context, r *publication.Root, c scopejob.Config, en retainedEnumerationV1, run string) error {
	bad := ErrPrivateDiscoveryOperationV2
	if !x.used.CompareAndSwap(false, true) || ctx == nil || ctx.Err() != nil || x.unsupported || !reflect.DeepEqual(c, x.c) || !en.Closed || en.Reason != "" || en.Claims != en.Batches || en.Policy != scopejob.InventoryReadbackFunding || !scopejob.ReadbackReserveValid(en.Policy, en.Claims, en.ReadbackReserved) {
		return bad
	}
	counts, ok := x.Closure(run, en.Last, en.Batches, en.Steps, en.PolicyWork, en.MetadataBytes)
	if !ok || counts.Selected == 0 || x.pageShort {
		return bad
	}
	name := "inventory-scope-" + run
	child, e := r.OpenPrivateChild(name, false)
	if e != nil {
		return e
	}
	closed := false
	defer func() {
		if !closed {
			_ = child.Close()
		}
	}()
	dirRev, e := publication.PrivateChildRevision(ctx, r, name, child)
	if e != nil {
		return e
	}
	var names int
	if e = child.VisitNamesBounded(uint64(en.Claims)+1, func(string) error { names++; return ctx.Err() }); e != nil || names != en.Claims {
		return bad
	}
	want := en.Last
	ordered := sha256.Sum256([]byte("lsp-trace.ordered-regular-records.v1"))
	observed := sha256.New()
	result := VerifiedFolderDenominator{Run: run, Tail: en.Last}
	sorter := nativeSorter{ctx: ctx, r: r, run: run, funded: uint64(x.prepaid) * scopejob.NativeRunControl}
	var stageErr error
	var steps uint64
	for i := en.Batches - 1; i >= 0; i-- {
		file := fmt.Sprintf("segment-%08d.json", i)
		before, e := publication.PrivateFileRevision(ctx, child, file)
		if e != nil {
			return e
		}
		b, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, child, file, int64(x.pagePeak))
		if e != nil {
			return e
		}
		after, e := publication.PrivateFileRevision(ctx, child, file)
		if e != nil || after != before || fmt.Sprintf("%x", sha256.Sum256(b)) != want {
			return bad
		}
		observed.Write(after[:])
		var s struct {
			Schema, RunID, Previous string
			Index                   int
			Steps                   uint64
			Batch                   scopejob.EnumerationBatch
		}
		if json.Unmarshal(b, &s) != nil || s.Schema != scopejob.InventorySegmentSchema(en.Policy, true) || s.Index != i || s.RunID != run || s.Batch.Done != (i == en.Batches-1) || s.Batch.Reason != "" || s.Steps == 0 || s.Steps > scopejob.BatchSteps || uint64(len(s.Batch.Records)) > s.Steps {
			return bad
		}
		want = s.Previous
		steps += s.Steps
		cost := 4 * uint64(len(b))
		for j := len(s.Batch.Records) - 1; j >= 0; j-- {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			f := s.Batch.Records[j]
			if f.Kind == "DIRECTORY" {
				continue
			}
			if f.Kind != "REGULAR_FILE" {
				return bad
			}
			raw, e := json.Marshal(f)
			if e != nil {
				return e
			}
			var size [8]byte
			binary.BigEndian.PutUint64(size[:], uint64(len(raw)))
			h := sha256.New()
			h.Write(size[:])
			h.Write(raw)
			h.Write(ordered[:])
			copy(ordered[:], h.Sum(nil))
			result.Regular++
			cost += 16 * uint64(64+len(f.Path)+len(f.LanguageID)+len(f.Role))
		}
		if cost > scopejob.OrderedPageControl {
			return bad
		}
		if stageErr == nil {
			stageErr = sorter.add(s.Batch.Records)
		}
		result.LogicalBytes += cost
		result.Pages++
		result.ContentBytes += uint64(len(b))
		result.PeakPageBytes = max(result.PeakPageBytes, uint64(len(b)))
	}
	if want != "" || steps != en.Steps || result.Regular != counts.Regular || result.ContentBytes != en.MetadataBytes || result.LogicalBytes != x.orderedDebit || result.ContentBytes > en.ReadbackReserved || x.prepaid != en.Claims {
		return bad
	}
	// Do not release the staged root until the terminal namespace/revision
	// audit has passed, including changes during external merge.
	if stageErr == nil {
		p, e := sorter.finish(c)
		if e == nil && p.Regular == counts.Regular {
			result.NativePlan = &p
		}
	}
	audit := sha256.New()
	for i := en.Batches - 1; i >= 0; i-- {
		v, e := publication.PrivateFileRevision(ctx, child, fmt.Sprintf("segment-%08d.json", i))
		if e != nil {
			return e
		}
		audit.Write(v[:])
	}
	last, e := publication.PrivateChildRevision(ctx, r, name, child)
	if e != nil || last != dirRev || !reflect.DeepEqual(audit.Sum(nil), observed.Sum(nil)) {
		return bad
	}
	e = child.Close()
	closed = true
	if e != nil || ctx.Err() != nil {
		return bad
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	result.Ordered = fmt.Sprintf("%x", ordered)
	return &result
}
