//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"lsp-trace/internal/publication"
)

// Verification never reconstructs a live operation. Replay the bounded ordered
// receipt commitments under this run, not similarly shaped records from another.
func VerifyPartitionReviewHistory(ctx context.Context, r *publication.Root, run, den, producer, controller string, charge [14]uint64, extendedReplay bool, indexBytes uint64, planned *IntegrityWindowPlan) bool {
	if !hashV2("sha256:"+run) || !hashV2(den) || !hashV2(producer) || !hashV2(controller) {
		return false
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, "inventory-folder-cursor-v2-"+run+".json", 8192)
	var c struct {
		TraversalMode                                                                                  string
		TraversalRequests, TraversalMessages                                                           uint64
		LastTraversal                                                                                  partitionTraversalUsage
		CandidateReceipt                                                                               string
		Schema, Run, Plan, Denominator, Phase                                                          string
		PageControl, IntegrityWindows, PeakIntegrityWindow, Next, Spent, Limit, VerifiedIndexReadBytes uint64
		Charged, Ceiling                                                                               [14]uint64
	}
	if e != nil || json.Unmarshal(raw, &c) != nil || c.Schema != "lsp-trace.first-folder-partition-cursor.v2" || c.Run != run || c.Phase != "DONE" || c.Denominator != den || c.VerifiedIndexReadBytes != indexBytes || c.Next != c.Spent || c.Next != c.Limit || (c.Next == 0 || c.Next == 1 && !extendedReplay) || c.Next > 512 /* independent bounded history inspection; not a membership-page limit */ || c.Charged != c.Ceiling {
		return false
	}
	if planned == nil {
		if c.PageControl != 0 || c.IntegrityWindows != 0 || c.PeakIntegrityWindow != 0 {
			return false
		}
	} else if planned.PageControl != c.PageControl || planned.Count != c.IntegrityWindows || planned.Peak != c.PeakIntegrityWindow {
		return false
	}
	durable, e := r.OpenPrivateChild("durable", false)
	if e != nil {
		return false
	}
	defer durable.Close()
	historical := newPartitionDigest("complete-captured-folder-partitions.v1/")
	final := newPartitionDigest("complete-captured-folder-partitions.final-owner.v2/")
	var requests, messages uint64
	var last partitionTraversalUsage
	for i := uint64(0); i < c.Next; i++ {
		child, e := r.OpenPrivateChild(fmt.Sprintf("partition-%s-%06d", run, i), false)
		if e != nil {
			return false
		}
		b, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, child, "observation.json", 1<<20)
		closeErr := child.Close()
		if e != nil || closeErr != nil {
			return false
		}
		observation := hashLabelV2(string(b))
		record, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, durable, fmt.Sprintf("folder-range-%s-%06d", run, i), 2048)
		var rec struct {
			Traversal                               partitionTraversalUsage
			Status, Run, Plan, Observation, Members string
			Ordinal                                 uint64
			Receipt                                 publication.StoredObject
		}
		if e != nil || json.Unmarshal(record, &rec) != nil || rec.Status != "CAPTURED" || rec.Run != run || rec.Plan != c.Plan || rec.Ordinal != i || rec.Observation != observation || !rec.Receipt.Valid() || !hashV2(rec.Members) {
			return false
		}
		u := rec.Traversal
		if c.TraversalMode != "" {
			if c.TraversalMode != partitionTraversalMode || u.Mode != c.TraversalMode || !hashV2(u.Grant) || u.Requests > ^uint64(0)-requests || u.Messages > ^uint64(0)-messages {
				return false
			}
			requests += u.Requests
			messages += u.Messages
			last = u
		} else if u != (partitionTraversalUsage{}) {
			return false
		}
		appendPartitionDigest(io.MultiWriter(historical, final), int(i), sealedPartitionRange{observation, rec.Receipt, rec.Members})
	}

	if c.TraversalRequests != requests || c.TraversalMessages != messages || c.LastTraversal != last || c.TraversalMode != "" && (c.Charged[5] != 0 || c.Charged[6] != 0) {
		return false
	}
	if c.CandidateReceipt != "" {
		if c.Next != 1 || !hashV2("sha256:"+c.CandidateReceipt) || producer != hashLabelV2("candidate-completion.v1/"+finishPartitionDigest(final)+"/"+c.CandidateReceipt) {
			return false
		}
		return verifyPartitionControllerHead(ctx, r, run, den, c.Plan, 0, controller, charge)
	}
	var controllerOrdinal uint64
	switch producer {
	case finishPartitionDigest(historical):
		// Historical handoff retained the first operation.
	case finishPartitionDigest(final):
		controllerOrdinal = c.Next - 1
	default:
		return false
	}
	return verifyPartitionControllerHead(ctx, r, run, den, c.Plan, controllerOrdinal, controller, charge)
}
func verifyPartitionControllerHead(ctx context.Context, r *publication.Root, run, den, plan string, controllerOrdinal uint64, controller string, charge [14]uint64) bool {
	work, e := r.OpenPrivateChild("first-folder-"+run, false)
	if e != nil {
		return false
	}
	defer work.Close()
	ctrl, e := work.OpenPrivateChild("folder-controller", false)
	if e != nil {
		return false
	}
	defer ctrl.Close()
	var h resourceHeadV2
	e = (&kernelV2{root: ctrl}).read(ctx, recordSelectorV2(headsNamespaceV2, controller), &h, &verificationBudgetV2{1, headLimitV2, 1})
	attempt := hashLabelV2(partitionHandoffDomain + hashLabelV2(fmt.Sprintf("partition.v2/%s/%s/%d", run, plan, controllerOrdinal)))
	return charge[9] == 0 && e == nil && validateResourceHeadV2(h) == nil && h.Identity == controller && h.Attempt == attempt && h.Job.SourceAuthorization == den && h.Event == "OBSERVE" && h.Disposition == "OBSERVED" && h.Charged.vector() == charge
}

type sealedPartitionRange struct {
	Observation string
	Receipt     publication.StoredObject
	Members     string
}

// The historical identity hashes the canonical JSON array. Write its commas
// and brackets once rather than allocating a duplicate slice and entire array.
func newPartitionDigest(domain string) hash.Hash {
	h := sha256.New()
	io.WriteString(h, domain+"[")
	return h
}
func appendPartitionDigest(w io.Writer, i int, x sealedPartitionRange) {
	if i > 0 {
		io.WriteString(w, ",")
	}
	b, _ := json.Marshal(x)
	w.Write(b)
}
func finishPartitionDigest(h hash.Hash) string {
	io.WriteString(h, "]")
	return fmt.Sprintf("sha256:%x", h.Sum(nil))
}
