//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"lsp-trace/internal/publication"
)

// VerifyFirstFolderHistory reads exactly two immutable OBSERVE heads and the
// discovery authorization. No reopen, history walk, reservation or grant.
func VerifyFirstFolderHistory(ctx context.Context, owner *publication.Root, n InventoryNativeClaimV1, claimed []byte, producer, controller string, charge [14]uint64) bool {
	if !n.Valid() || n.Policy != "first-folder.v1" || n.ChildNamespace != InventoryNamespaceV1("native", n.RunID, 0) || !hashV2(producer) || !hashV2(controller) {
		return false
	}
	d, e := owner.OpenPrivateChild(n.ChildNamespace, false)
	if e != nil {
		return false
	}
	defer d.Close()
	work, e := owner.OpenPrivateChild("first-folder-"+n.RunID, false)
	if e != nil {
		return false
	}
	defer work.Close()
	c, e := work.OpenPrivateChild("folder-controller", false)
	if e != nil {
		return false
	}
	defer c.Close()
	b := &verificationBudgetV2{3, 2*headLimitV2 + recordLimitV2, 3}
	read := func(r *publication.Root, id string) (resourceHeadV2, bool) {
		var h resourceHeadV2
		e := (&kernelV2{root: r}).read(ctx, recordSelectorV2(headsNamespaceV2, id), &h, b)
		return h, e == nil && validateResourceHeadV2(h) == nil && h.Identity == id && h.Event == "OBSERVE" && h.Disposition == "OBSERVED" && h.Sequence == 3 && h.Windows == 1
	}
	dh, ok := read(d, producer)
	if !ok {
		return false
	}
	var a authorizationV2
	if (&kernelV2{root: d}).read(ctx, dh.AuthorizationSelector, &a, b) != nil || a.Job != dh.Job.Identity || a.Decision != hashLabelV2(string(claimed)) {
		return false
	}
	ch, ok := read(c, controller)
	attempt := hashLabelV2("local-folder-controller.v1/" + dh.Attempt)
	return ok && ch.Attempt == attempt && ch.Job.StableID == attempt && ch.Job.SourceAuthorization == n.Binding.DenominatorDigest && ch.Charged.vector() == charge
}
