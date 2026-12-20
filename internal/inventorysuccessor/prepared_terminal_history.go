//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/publication"
)

// The reverse witness fold commits every earlier observation and capture;
// terminal is the final live owner's actual transferred receipt. Never issued
// by a prefix. Bind plan and run to prevent cross-plan history substitution.
func preparedCompletionID(run, plan, fold string, count int, terminal RangeCapture) string {
	raw, _ := json.Marshal(struct {
		Run, Plan, Fold string
		Count           int
		Terminal        RangeCapture
	}{run, plan, fold, count, terminal})
	return hashLabelV2("complete-prepared-terminal.v1/" + string(raw))
}
func VerifyPreparedReviewHistory(ctx context.Context, r *publication.Root, run, den, plan string, count uint64, ref publication.StoredObject, fold, producer, controller string, charge [14]uint64) bool {
	if count <= PreparedRouteThreshold() || count > 1<<30 || !ref.Valid() || ref.Bytes > 4096 || !hashV2(fold) {
		return false
	}
	raw, e := publication.ReadObjectContext(ctx, r, "folder-prefix-", ref)
	var t struct {
		Ordinal     int
		Observation string
		Captured    RangeCapture
		Cursor      json.RawMessage
	}
	if e != nil || json.Unmarshal(raw, &t) != nil || t.Ordinal != int(count-1) || t.Captured.Observation != t.Observation || !t.Captured.Ref.Valid() || preparedCompletionID(run, plan, fold, int(count), t.Captured) != producer {
		return false
	}
	current, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, "inventory-folder-cursor-v2-"+run+".json", 8192)
	var c struct {
		TraversalMode                        string
		TraversalRequests, TraversalMessages uint64
		LastTraversal                        partitionTraversalUsage
		Run, Plan, Denominator, Phase        string
		Next, Spent, Limit                   uint64
		Charged, Ceiling                     [14]uint64
	}
	if e != nil || !bytes.Equal(current, t.Cursor) || json.Unmarshal(current, &c) != nil || c.Run != run || c.Plan != plan || c.Denominator != den || c.Phase != "DONE" || c.Next != count || c.Spent != count || c.Limit != count || c.Charged != c.Ceiling {
		return false
	}
	dur, e := r.OpenPrivateChild("durable", false)
	if e != nil {
		return false
	}
	defer dur.Close()
	b, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, dur, fmt.Sprintf("folder-range-%s-%06d", run, t.Ordinal), 2048)
	var rec struct {
		Traversal                               partitionTraversalUsage
		Status, Run, Plan, Observation, Members string
		Ordinal                                 int
		Receipt                                 publication.StoredObject
	}
	if e != nil || json.Unmarshal(b, &rec) != nil || rec.Status != "CAPTURED" || rec.Run != run || rec.Plan != plan || rec.Ordinal != t.Ordinal || rec.Observation != t.Observation || rec.Members != t.Captured.Members || rec.Receipt != t.Captured.Ref {
		return false
	}
	if c.TraversalMode != "" {
		if c.TraversalMode != partitionTraversalMode || rec.Traversal.Mode != c.TraversalMode || !hashV2(rec.Traversal.Grant) || rec.Traversal != c.LastTraversal || c.TraversalRequests < rec.Traversal.Requests || c.TraversalMessages < rec.Traversal.Messages || c.Charged[5] != 0 || c.Charged[6] != 0 {
			return false
		}
	} else if rec.Traversal != (partitionTraversalUsage{}) || c.LastTraversal != (partitionTraversalUsage{}) || c.TraversalRequests != 0 || c.TraversalMessages != 0 {
		return false
	}
	return verifyPartitionControllerHead(ctx, r, run, den, plan, count-1, controller, charge)
}
