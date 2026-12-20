package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// Private prototype for a newly claimed partition child root. The marker is
// immutable and is never a capability. Only the successful writer returns a
// live operation; there is deliberately no opener from stored PENDING bytes.

type partitionOriginalGrant struct {
	Schema, Attempt    string
	At                 int64
	Binding            PrivateDiscoveryBindingV2
	Job, Authorization []byte
	Tranche            countersV2
	RuntimeShares      *candidateRuntimeShares `json:",omitempty"`
}
type partitionSelected struct {
	Schema, Grant, Previous, Disposition string
	At                                   int64
}

// In-memory, one-use payload ceiling. No opener from retained grant bytes.
type candidateObservationDebit struct {
	used atomic.Bool
	cap  countersV2
}
type localPendingJournal struct {
	firstLimits      sessionruntime.PrivateDiscoveryLimits
	observation      candidateObservationDebit
	root             *publication.Root
	marker, selected string
	grantID          string // already computed for the selected predecessor
	grant, pending   []byte
	issued, deadline time.Time
	boundary         func(string) error
}

func (p *localPendingJournal) step(ctx context.Context, stage string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if p.boundary != nil {
		return p.boundary(stage)
	}
	return nil
}
func sameLocalRecord(ctx context.Context, r *publication.Root, name string, want []byte) error {
	b, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, name, int64(len(want)))
	if e != nil || !bytes.Equal(b, want) {
		return errors.Join(ErrPrivateDiscoveryOperationV2, e)
	}
	return nil
}
func (p *localPendingJournal) checkPending(ctx context.Context) error {
	if e := sameLocalRecord(ctx, p.root, p.marker, p.grant); e != nil {
		return e
	}
	return sameLocalRecord(ctx, p.root, p.selected, p.pending)
}

// Verify the durable encoding independently of the construction-time objects.
// This is deliberately data-only: it does not return an executable operation.
func verifyPartitionGrant(raw []byte) bool {
	if len(raw) == 0 || len(raw) > 32768 {
		return false
	}
	var g partitionOriginalGrant
	var j jobV2
	var a authorizationV2
	if json.Unmarshal(raw, &g) != nil || parseV2(g.Job, &j) != nil || parseV2(g.Authorization, &a) != nil {
		return false
	}
	canonical, e := json.Marshal(g)
	if e != nil || !bytes.Equal(raw, canonical) {
		return false
	}
	b := g.Binding
	q, e := privateDiscoveryChargeV2(b, time.Unix(0, g.At))
	if e != nil {
		return false
	}
	domain := "local-folder-acquisition.v1/"
	decision := hashLabelV2(domain + "invocation-consent/" + g.Attempt)
	schemaOK := g.Schema == "lsp-trace.partition-original-grant.v1" && g.RuntimeShares == nil || g.Schema == "lsp-trace.partition-range-grant.v2" && g.RuntimeShares != nil && *g.RuntimeShares == splitCandidateRuntime(b.Limits)
	schemaOK = schemaOK || g.Schema == "lsp-trace.partition-range-grant.v3" && g.RuntimeShares != nil && *g.RuntimeShares == partitionCandidateRuntime(b.Limits, 2)
	if b.Traversal != nil {
		schemaOK = g.Schema == "lsp-trace.partition-traversal-grant.v1" && g.RuntimeShares == nil && q.ProviderRequests == 0 && q.ProviderMessages == 0
	}
	return schemaOK && hashV2(g.Attempt) && g.At > 0 && b.Ordinal == 0 && b.Limits == NewInventoryNativeProfileV1().Limits && j.StableID == hashLabelV2(domain+g.Attempt) && j.Scope == PrivateDiscoveryScopeDigestV2() && j.SourceAuthorization == b.DenominatorDigest && j.ResourceRules == PrivateDiscoveryResourceRulesV2(b) && b.PolicyDigest == digest(g.Job) && approvedV2(j, a, decisionV2{j.Identity, a.Identity, decision}) && a.Job == j.Identity && a.Revision == 1 && a.Previous == noneV2 && a.BoundHead == noneV2 && a.Charged == (countersV2{}) && a.MaxWindows == 1 && a.MaxWindowNS == q.ActiveNS && a.Expires == discoveryDeadlineMetadata(b.Deadline) && g.Tranche == q && a.Ceiling == q && a.MaxTranche == q && validTrancheV2(a, q, g.At, a.Expires) == nil
}
func firstPendingPartition(ctx context.Context, root *publication.Root, b PrivateDiscoveryBindingV2, attempt string, j jobV2, job, auth []byte, now time.Time, charge countersV2, hook func(string) error, split bool) (op PrivateDiscoveryOperationV2, err error) {
	bad := ErrPrivateDiscoveryOperationV2
	if e := root.VisitNamesBounded(1, func(string) error { return bad }); e != nil {
		return op, e
	}
	g := partitionOriginalGrant{"lsp-trace.partition-original-grant.v1", attempt, now.UnixNano(), b, job, auth, charge, nil}
	if b.Traversal != nil {
		if split {
			return op, bad
		}
		g.Schema = "lsp-trace.partition-traversal-grant.v1"
	}
	if split {
		shares := partitionCandidateRuntime(b.Limits, 2)
		g.Schema = "lsp-trace.partition-range-grant.v3"
		g.RuntimeShares = &shares
	}
	grant, e := json.Marshal(g)
	if e != nil || !verifyPartitionGrant(grant) {
		return op, bad
	}
	selected := partitionSelected{"lsp-trace.partition-selected.v1", digest(grant), noneV2, "PENDING", now.UnixNano()}
	pending, _ := json.Marshal(selected)
	localGrantName, localStateName := initialSelectorV2(j), currentSelectorV2(j)
	p := &localPendingJournal{root: root, marker: localGrantName, selected: localStateName, grantID: selected.Grant, grant: grant, pending: pending, issued: now, deadline: b.Deadline, boundary: hook}
	if split {
		p.firstLimits = g.RuntimeShares.First
	}
	p.observation.cap = charge // bounded by the already prepaid, nonrenewable tranche
	if e = p.step(ctx, "before-marker"); e != nil {
		return op, e
	}
	if ctx.Err() != nil || !b.Deadline.IsZero() && !time.Now().Before(b.Deadline) {
		return op, bad
	}
	receipt, e := publication.PublishBoundFile(root, localGrantName, grant, func(raw []byte) error {
		if !bytes.Equal(raw, grant) {
			return bad
		}
		return ctx.Err()
	})
	if e != nil || receipt == nil || !receipt.NamespaceAtomic || receipt.VerificationStatus != "VERIFIED" || receipt.DirectorySyncStatus != publication.DirectorySyncComplete || receipt.CloseStatus != publication.CloseComplete {
		return op, errors.Join(bad, e)
	}
	if e = p.step(ctx, "marker"); e != nil {
		return op, e
	}
	if ctx.Err() != nil || !b.Deadline.IsZero() && !time.Now().Before(b.Deadline) {
		return op, bad
	}
	// No predecessor can be replaced: this is the first selection in a fresh
	// namespace, and the marker winner alone can reach it. PublishBoundFile
	// installs no-replace and verifies the installed bytes and durability.
	receipt, e = publication.PublishBoundFile(root, localStateName, pending, func(raw []byte) error {
		if !bytes.Equal(raw, pending) {
			return bad
		}
		return ctx.Err()
	})
	if e != nil || receipt == nil || !receipt.NamespaceAtomic || receipt.VerificationStatus != "VERIFIED" || receipt.DirectorySyncStatus != publication.DirectorySyncComplete || receipt.CloseStatus != publication.CloseComplete {
		return op, errors.Join(bad, e)
	}
	if e = p.step(ctx, "selected"); e != nil {
		return op, e
	}
	if e = p.checkPending(ctx); e != nil {
		return op, e
	}
	if e = p.step(ctx, "readback"); e != nil {
		return op, e
	}
	if !b.Deadline.IsZero() && !time.Now().Before(b.Deadline) || ctx.Err() != nil {
		return op, bad
	}
	id := digest(pending)
	owner := &PrivateDiscoveryOwnerV2{k: &kernelV2{root: root}, job: j, head: id}
	return PrivateDiscoveryOperationV2{&privateDiscoveryOperationV2{owner: owner, firstPending: p, binding: b, attempt: attempt, head: id, diagnosticAnchor: now}}, nil
}
func (p *localPendingJournal) complete(ctx context.Context, status string, usage ...*partitionTraversalUsage) (string, error) {
	if e := p.checkPending(ctx); e != nil {
		return "", e
	}
	now := time.Now()
	if now.UnixNano() < p.issued.UnixNano() {
		return "", ErrPrivateDiscoveryOperationV2
	}
	if status != "FAILED" && status != "INDETERMINATE" && (status != "OBSERVED" || !p.deadline.IsZero() && !now.Before(p.deadline)) {
		return "", ErrPrivateDiscoveryOperationV2
	}
	sel := partitionSelected{"lsp-trace.partition-selected.v1", digest(p.grant), digest(p.pending), status, now.UnixNano()}
	raw, _ := json.Marshal(sel)
	if len(usage) == 1 && usage[0] != nil {
		sel.Schema = "lsp-trace.partition-traversal-terminal.v1"
		raw, _ = json.Marshal(struct {
			partitionSelected
			Traversal *partitionTraversalUsage
		}{sel, usage[0]})
	}
	if e := p.step(ctx, "before-terminal"); e != nil {
		return "", e
	}
	if _, e := publication.CommitBoundFile(ctx, p.root, p.selected, p.pending, raw); e != nil {
		return "", e
	}
	if e := p.step(ctx, "terminal"); e != nil {
		return "", e
	}
	if e := sameLocalRecord(ctx, p.root, p.marker, p.grant); e != nil {
		return "", e
	}
	if e := sameLocalRecord(ctx, p.root, p.selected, raw); e != nil {
		return "", e
	}
	return digest(raw), nil
}
