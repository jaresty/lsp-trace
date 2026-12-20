package sourcecontinuation

import (
	"bytes"
	"context"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// InventoryDescriptionHandoff is an operation-owned semantic result, not a
// serialized admission or a cache. Only successful reconstruction can create it.
// The retained closure records every external read made by reference replay;
// interpretation uses owned description bytes. Recheck reopens the closure, not
// the semantic decoder. Callers must discard this value at operation completion.
// It is deliberately not safe for concurrent use.
//
// Closure: the description owns all embedded semantic inputs (including any
// OriginalReferences witness); retained replay additionally reads seal, grouping,
// shared context, index, and every index-named chunk. The initial successful
// replay validates their relationships. Rechecking each exact length/digest
// preserves those relationships without decoding or rebuilding them. Any future
// external read added to reopen/replay must also join this recorded closure.
// This is sequential late validation, just like the former second semantic pass,
// not an atomic filesystem snapshot or protection against post-check mutation.
type InventoryDescriptionHandoff struct {
	root                     *publication.Root
	budget                   *CallerBudgetV3
	ref, admission, evidence publication.StoredObject
	run, lead                string
	description              BoundSelectedDescriptionV3
	reads                    []inventoryDescriptionRead
}

type inventoryDescriptionRead struct {
	prefix string
	ref    publication.StoredObject
}

// readInventoryDescriptionReference records only reads whose exact length and
// digest were checked. The ordered closure includes index-named chunks; it does
// not infer dependencies from a later, potentially changed index.
func readInventoryDescriptionReference(ctx context.Context, root *publication.Root, prefix string, ref publication.StoredObject, custody *[]inventoryDescriptionRead) ([]byte, error) {
	raw, err := readRetainedReferenceObject(ctx, root, prefix, ref)
	if err == nil && custody != nil {
		*custody = append(*custody, inventoryDescriptionRead{prefix, ref})
	}
	return raw, err
}

// ReopenInventoryDescriptionForHandoff performs the same semantic validation as
// the ordinary reopen APIs. Both optional reference identities must be supplied
// together; zero identities select the ordinary run-bound description contract.
func ReopenInventoryDescriptionForHandoff(ctx context.Context, root *publication.Root, ref publication.StoredObject, budget *CallerBudgetV3, run, lead string, admission, evidence publication.StoredObject) (BoundSelectedDescriptionV3, InventoryDescriptionHandoff, error) {
	var expected *cat.NativeInventoryAdmissionV1
	if admission != (publication.StoredObject{}) || evidence != (publication.StoredObject{}) {
		if !admission.Valid() || !evidence.Valid() {
			return BoundSelectedDescriptionV3{}, InventoryDescriptionHandoff{}, ErrDurableDescribeV1
		}
		expected = &cat.NativeInventoryAdmissionV1{RunID: run, LeadID: lead, AdmissionSHA256: "sha256:" + admission.ID, EvidenceSHA256: "sha256:" + evidence.ID}
	}
	h := InventoryDescriptionHandoff{root: root, budget: budget, ref: ref, admission: admission, evidence: evidence, run: run, lead: lead}
	d, err := reopenInventoryDescriptionWithCustody(ctx, root, ref, budget, run, lead, expected, &h.reads)
	if err != nil {
		return BoundSelectedDescriptionV3{}, InventoryDescriptionHandoff{}, err
	}
	h.description = d
	return d, h, nil
}

// Recheck preserves the reopen path's read-error classification: description
// failures are DurableDescribe, shared-context failures SelectedConsumer, and
// the other retained-reference failures pass through. No semantic replay work
// is charged: the reservation is two byte visits per dependency (read + digest)
// and three for the description (read + digest + owned-byte comparison).
// Existing checked readers enforce private-root identity,
// no-follow regular files, ownership, mode, link count, size, and cancellation.
func (h InventoryDescriptionHandoff) Recheck(ctx context.Context, root *publication.Root, ref publication.StoredObject, budget *CallerBudgetV3, run, lead string, admission, evidence publication.StoredObject) (BoundSelectedDescriptionV3, error) {
	bad := func() (BoundSelectedDescriptionV3, error) { return BoundSelectedDescriptionV3{}, ErrDurableDescribeV1 }
	if h.description.state == nil || root != h.root || budget != h.budget || ref != h.ref || run != h.run || lead != h.lead || admission != h.admission || evidence != h.evidence || budget == nil {
		return bad()
	}
	if budget.Reserve(ctx, uint64(ref.Bytes)*3) != nil {
		return bad()
	}
	raw, err := publication.ReadObjectContext(ctx, root, "inventory-description-", ref)
	if err != nil || !bytes.Equal(raw, h.description.state.raw) {
		return bad()
	}
	for _, read := range h.reads {
		if budget.Reserve(ctx, uint64(read.ref.Bytes)*2) != nil {
			return BoundSelectedDescriptionV3{}, ErrSelectedConsumerV3
		}
		if _, err = readRetainedReferenceObject(ctx, root, read.prefix, read.ref); err != nil {
			if read.prefix == RetainedWorkspaceSharedPrefixV3 {
				return BoundSelectedDescriptionV3{}, ErrSelectedConsumerV3
			}
			return BoundSelectedDescriptionV3{}, err
		}
	}
	return h.description, nil
}
