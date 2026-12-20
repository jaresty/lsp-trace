//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
)

const preparedDescribeHandoffNamespace = "folder-describe-handoff-"
const PreparedDescribeHandoffMax = 32768

type preparedDescribeHandoff struct {
	Owner, Run, Plan, Denominator, Audit, Workspace string
	Receipt                                         publication.StoredObject
	Ordinal                                         int
	Members                                         []censusacquisition.SourceFile `json:",omitempty"`
	Eligible                                        map[string]bool                `json:",omitempty"`
	Grant                                           reservedFolderController
	OperationEnd, CaptureExpiry, TaskExpiry         int64
	Evidence                                        *publication.StoredObject `json:",omitempty"`
}

// VerifyDescribeHandoffBinding supplements (never replaces) independent route
// history verification. The object is inert without the caller's spent owner.
// Both platforms apply this policy; unavailable evidence replay fails closed.
func VerifyDescribeHandoffBinding(ctx context.Context, root *publication.Root, ref publication.StoredObject, run, den, completion string) bool {
	if ctx == nil || ctx.Err() != nil || !ref.Valid() || ref.Bytes > PreparedDescribeHandoffMax {
		return false
	}
	raw, e := publication.ReadObjectContext(ctx, root, preparedDescribeHandoffNamespace, ref)
	var h preparedDescribeHandoff
	if e != nil || json.Unmarshal(raw, &h) != nil || h.Run != run || h.Denominator != den || !hashV2(h.Owner) || h.OperationEnd != 0 || h.TaskExpiry != 0 || h.CaptureExpiry != 0 || h.Grant.Expires != 0 || h.Grant.Charge.ActiveNS != 0 || h.Grant.Child[8] != 0 {
		return false
	}
	// Historical prepared handoffs did not persist the common evidence descriptor.
	// Their independent prepared history remains mandatory at the caller.
	if h.Evidence == nil {
		return h.Audit != "" && h.Receipt.Valid() && untimedPreparedDescribe(h.Grant.Job)
	}
	return verifyDescribeHandoffEvidence(ctx, root, h, completion) == nil
}
