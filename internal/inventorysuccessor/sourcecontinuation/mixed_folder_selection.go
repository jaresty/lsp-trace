package sourcecontinuation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	qt "lsp-trace/internal/adr0011querytarget"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphkernel"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/publication"
	rg "lsp-trace/internal/referencegrouping"
	"lsp-trace/internal/sourceposition"
	tp "lsp-trace/internal/targetpacket"
	"lsp-trace/sessionruntime"
	"time"
)

// The only producer is the released one-shot mixed owner. Canonical trace bytes
// are display evidence, never a constructor for a live selection.
type MixedFolderSelection struct {
	unit    tp.PrivateSourceUnit
	request describerequest.Record
	trace   []byte
	target  string
	packet  json.RawMessage
}
type mixedFolderEvidence struct {
	Schema, RunID, LeadID, Interpreter string
	Unit                               tp.PrivateSourceUnit
	Request                            describerequest.Record
	Host                               dw.ResponseHostV2
	Limits                             dw.SuppliedResponseLimits
	Trace                              json.RawMessage
}

func RetainMixedFolderDescribe(ctx context.Context, root *publication.Root, run, lead, target string, batch *MixedFolderBatch, interpreter string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	bad := func(e error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, e }
	if !durableID(run) || !smallSelectedV3(lead) || !smallSelectedV3(interpreter) || !limits.Valid() {
		return bad(ErrSelectedConsumerV3)
	}
	sel, e := batch.take(ctx, lead, target, b)
	if e != nil {
		return bad(e)
	}
	return retainMixedSelection(ctx, root, run, lead, sel, interpreter, pins, limits, b)
}
func retainMixedSelection(ctx context.Context, root *publication.Root, run, lead string, sel MixedFolderSelection, interpreter string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	return retainMixedSelectionSchema(ctx, root, run, lead, sel, interpreter, pins, limits, b, "lsp-trace.mixed-folder-describe.v1")
}

func retainMixedSelectionSchema(ctx context.Context, root *publication.Root, run, lead string, sel MixedFolderSelection, interpreter string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3, schema string) (publication.StoredObject, uint64, error) {
	bad := func(e error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, e }
	u, q := sel.unit, sel.request
	pins.PromptSHA256 = "sha256:" + q.Envelope.InputSHA256
	host := dw.ResponseHostV2{RequestRecordID: q.RecordID, MessageID: q.Envelope.MessageID, AttemptID: lead, Consumer: dw.ConsumerIdentityV2{Resolution: dw.ConsumerUnresolvedV2, AlternativeID: "OUTWARD_CONSUMER_UNRESOLVED"}, Pins: pins, Provenance: dw.HostProvenanceV2{PacketID: u.ID, RequestLineageIdentity: q.Lineage.LineageIdentity}, Custody: dw.HostCustodyV2{GraphDigest: u.ID, CaptureID: u.SessionID}}
	upper, e := inventoryRecordUpper(ctx, host, limits.MaxAdapterBytes, b)
	if e != nil {
		return bad(e)
	}
	n := uint64(len(sel.trace) + len(u.Body) + len(q.Envelope.Prompt))
	if b.Reserve(ctx, 8*n+32768) != nil {
		return bad(ErrSelectedConsumerV3)
	}
	p := mixedFolderEvidence{schema, run, lead, interpreter, u, q, host, limits, sel.trace}
	raw, e := json.Marshal(p)
	if e != nil || len(raw) > 1<<20 {
		return bad(ErrSelectedConsumerV3)
	}
	ref, e := publication.StoreObject(root, "inventory-evidence-", raw)
	if e != nil {
		return bad(e)
	}
	read, e := publication.ReadObject(root, "inventory-evidence-", ref)
	if e != nil || !bytes.Equal(read, raw) {
		return bad(ErrSelectedConsumerV3)
	}
	return ref, n + upper, nil
}
func (v MixedFolderSelection) Unit() tp.PrivateSourceUnit      { return v.unit }
func (v MixedFolderSelection) Request() describerequest.Record { return v.request }
func (v MixedFolderSelection) Trace() []byte                   { return bytes.Clone(v.trace) }

// MixedFolderBatch owns one partition of the shared acquisition. Each frozen target can be consumed at most once.
type MixedFolderBatch struct {
	stored    *storedBatchView
	owner     sessionruntime.PrivateDiscoveryOwnedMethods
	w         programc.FolderMixedWitness
	remaining map[string]int
	documents map[int]mixedDocument
	quote     uint64
}

func OpenMixedFolderBatch(ctx context.Context, owner sessionruntime.PrivateDiscoveryOwnedMethods, b *CallerBudgetV3) (*MixedFolderBatch, error) {
	ids, n, ok := owner.FolderSelections()
	if !ok || n > 8<<20 || b.Reserve(ctx, n*16) != nil {
		return nil, ErrSelectedConsumerV3
	}
	w, e := programc.PartitionFolderMixed(owner, 1)
	if e != nil {
		return nil, e
	}
	x := &MixedFolderBatch{owner: owner, w: w, remaining: make(map[string]int, len(ids)), documents: make(map[int]mixedDocument), quote: n}
	for i, id := range ids {
		if _, dup := x.remaining[id]; dup {
			return nil, ErrSelectedConsumerV3
		}
		x.remaining[id] = i
	}
	return x, nil
}

// Unavailable reports a recorded resolution or admission refusal, never an inferred empty task.
func (x *MixedFolderBatch) Unavailable(id string) string {
	i, ok := x.remaining[id]
	if !ok {
		return ""
	}
	t := x.w.Source.Targets[i]
	if t.Admission != acquisition.Admitted {
		return string(t.Admission)
	}
	if t.Resolution.Identity == nil || t.Resolution.Position == nil {
		return string(t.Resolution.Status)
	}
	return ""
}
func (x *MixedFolderBatch) take(ctx context.Context, lead, target string, b *CallerBudgetV3) (MixedFolderSelection, error) {
	var zero MixedFolderSelection
	i, ok := x.remaining[target]
	if !ok || (x.stored == nil && b.Reserve(ctx, x.quote*4) != nil) {
		return zero, ErrSelectedConsumerV3
	}
	delete(x.remaining, target)
	owner, w := x.owner, &x.w
	r := &w.Source
	t := r.Targets[i]
	var err error
	if t.Admission != acquisition.Admitted || t.Resolution.Identity == nil || t.Resolution.Position == nil || t.Requested.ID != target {
		return zero, ErrSelectedConsumerV3
	}
	node := t.Resolution.Identity
	pos := t.Resolution.Position
	lease := owner.GroupingSession()
	if x.stored != nil {
		lease = x.stored.session
	}
	if lease.SessionID != r.Request.Context.SessionID || lease.Generation != r.Request.Context.Generation {
		return zero, ErrSelectedConsumerV3
	}
	index := -1
	for i := 0; i < x.queryCount(); i++ {
		q, ok := x.query(i)
		if ok && q.URI == node.URI && q.Method == "textDocument/documentSymbol" {
			if index >= 0 {
				return zero, ErrSelectedConsumerV3
			}
			index = i
		}
	}
	if index < 0 {
		return zero, ErrSelectedConsumerV3
	}
	var unit tp.PrivateSourceUnit
	var wireID int64
	doc, err := x.document(ctx, index)
	if err != nil {
		return zero, err
	}
	err = func() error {
		p, s := doc.pair, doc.supply
		digest := fmt.Sprintf("sha256:%x", sha256.Sum256(s.Content))
		if p.SessionID != lease.SessionID || p.Generation != lease.Generation || s.SessionID != lease.SessionID || s.Generation != lease.Generation || s.URI != node.URI || p.Source.URI != s.URI || s.DocumentVersion != p.Source.Version || p.Source.SHA256 != digest {
			return ErrSelectedConsumerV3
		}
		matched := false
		if x.stored != nil {
			matched = i < len(r.Supplies) && sessionruntime.MatchesArchivedSupply(r.Request.Context, t.Requested.Locator, r.Supplies[i], s)
			if b.Reserve(ctx, uint64(len(s.Content)+len(p.Result)+len(s.Params)+len(r.Supplies)*8+1)) != nil {
				return ErrSelectedConsumerV3
			}
		} else if owner.FrozenDocumentManifest() != nil {
			if i >= len(r.Supplies) {
				return ErrSelectedConsumerV3
			}
			matched = owner.MatchFrozenSelectedOriginal(i, r.Request.Context, t.Requested.Locator, r.Supplies[i], s)
		} else {
			for _, supply := range r.Supplies {
				var d sessionruntime.DocumentSupply
				if supply.URI == s.URI && json.Unmarshal(supply.Observation, &d) == nil && d.SessionID == s.SessionID && d.Generation == s.Generation && d.DocumentVersion == s.DocumentVersion && bytes.Equal(d.Content, s.Content) {
					matched = true
					break
				}
			}
		}
		if !matched {
			return ErrSelectedConsumerV3
		}
		q := qt.Query{OccurrenceID: target, URI: s.URI, Encoding: r.Request.Context.PositionEncoding, DocumentVersion: fmt.Sprint(s.DocumentVersion), SourceDigest: digest, SessionID: s.SessionID, Generation: s.Generation, Line: pos.Line, Character: pos.Character}
		sym, e := qt.SelectDocumentSymbolCandidateV1(q, p.Result)
		if e != nil {
			return e
		}
		dr, sr := sym.DisplayRange, sym.SelectionRange
		if sr.Start.Line != node.SelectionRange.Start.Line || sr.Start.Character != node.SelectionRange.Start.Character || sr.End.Line != node.SelectionRange.End.Line || sr.End.Character != node.SelectionRange.End.Character {
			return ErrSelectedConsumerV3
		}
		start, end, e := sourceposition.Offsets(s.Content, q.Encoding, sourceposition.Range{Start: sourceposition.Position(dr.Start), End: sourceposition.Position(dr.End)})
		if e != nil || end <= start {
			return ErrSelectedConsumerV3
		}
		wireID = int64(p.Key.ID)
		unit = tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, URI: q.URI, Workspace: lease.Workspace, SessionID: q.SessionID, Generation: q.Generation, PositionEncoding: q.Encoding, DocumentVersion: q.DocumentVersion, SourceDigest: digest, Revision: digest, SymbolID: sym.SymbolID, DisplayRange: dr, SelectionRange: sr, Body: string(s.Content[start:end]), ClaimCeiling: tp.PrivateSourceCeiling}
		return nil
	}()
	if err != nil {
		return zero, err
	}
	// Attribute occurrences through actual per-root method requests, including cached memberships.
	requests := map[string]bool{}
	for _, direction := range []acquisition.DirectionResult{t.Outgoing, t.Incoming} {
		for _, exp := range direction.Expansions {
			for _, m := range exp.Methods {
				if m.RequestID != "" {
					requests[m.RequestID] = true
				}
			}
		}
	}
	var rows []rg.PairContribution
	var preds []programc.FolderOccurrencePredecessor
	for i, p := range w.Predecessors {
		var ids []string
		for _, id := range p.RequestIDs {
			if requests[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			p.RequestIDs = ids
			rows = append(rows, w.Contributions[i])
			preds = append(preds, p)
		}
	}
	// Unbound locations are observations, not numerical contributions. Keep their
	// ordinals and ranges without publishing an absolute source URI.
	type referenceGap struct {
		RequestID, TargetNodeID, SourceURIHash, Reason string
		Ordinal                                        int
		Range                                          graph.Range
		BindingRequests                                []string
	}
	var gaps []referenceGap
	for _, ref := range r.References {
		if requests[ref.RequestID] && ref.BoundSourceNodeID == "" {
			gaps = append(gaps, referenceGap{ref.RequestID, ref.TargetNodeID, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(ref.SourceURI))), ref.Gap, ref.Ordinal, ref.SourceRange, ref.BindingRequests})
		}
	}
	var defs []acquisition.DefinitionGap
	for _, g := range r.DefinitionGaps {
		if requests[g.RequestID] {
			defs = append(defs, g)
		}
	}
	partition, err := w.RootPartition(i)
	if err != nil {
		return zero, err
	}
	packet := mixedPacket{Target: target, Root: node.ID, SessionID: lease.SessionID, Generation: lease.Generation, Outgoing: t.Outgoing.Expansions, Incoming: t.Incoming.Expansions, DownDepth: t.Requested.DownDepth, UpDepth: t.Requested.UpDepth, Partition: partition, Contributions: rows, Predecessors: preds, OutgoingFrontier: t.Outgoing.FrontierIDs, IncomingFrontier: t.Incoming.FrontierIDs, OutgoingStatus: t.Outgoing.Status, IncomingStatus: t.Incoming.Status}
	remainingBodyBytes := 1 << 20
	for _, community := range partition.Communities {
		for _, id := range community.Members {
			member, e := x.member(ctx, id, node.ID, unit, wireID)
			if e != nil {
				return zero, e
			}
			if len(member.Body) > remainingBodyBytes {
				return zero, ErrSelectedConsumerV3
			}
			remainingBodyBytes -= len(member.Body)
			packet.Members = append(packet.Members, member)
		}
	}
	trace, err := json.Marshal(struct {
		Target, Node, LeadID               string
		DownDepth, UpDepth                 int
		DocumentSymbolWireID               int64
		Contributions                      []rg.PairContribution
		Predecessors                       []programc.FolderOccurrencePredecessor
		Outgoing, Incoming                 []acquisition.Expansion
		OutgoingStatus, IncomingStatus     acquisition.ExpansionStatus
		SharedPartitionArcs                []graphkernel.Arc
		ReferenceGaps                      []referenceGap
		DefinitionGaps                     []acquisition.DefinitionGap
		RootPartition                      programc.PartitionMathPrivate
		OutgoingFrontier, IncomingFrontier []string
	}{target, node.ID, lead, t.Requested.DownDepth, t.Requested.UpDepth, wireID, rows, preds, t.Outgoing.Expansions, t.Incoming.Expansions, t.Outgoing.Status, t.Incoming.Status, w.Graph, gaps, defs, partition, t.Outgoing.FrontierIDs, t.Incoming.FrontierIDs})
	if err != nil || len(trace) > 1<<20 {
		return zero, ErrSelectedConsumerV3
	}
	if x.stored != nil {
		trace, err = x.stored.shareArcs(ctx, x.stored.root, trace, b)
		if err != nil {
			return zero, err
		}
	}
	unit.ID = fmt.Sprintf("sha256:%x", sha256.Sum256(trace))
	dl, ok := ctx.Deadline()
	if !ok {
		return zero, ErrSelectedConsumerV3
	}
	raw, err := json.Marshal(packet)
	if err != nil {
		return zero, err
	}
	req, err := describerequest.FormatMixedFolderRequest(unit, raw, int(min(time.Until(dl).Milliseconds(), 30000)), 1<<20)
	if err != nil {
		return zero, err
	}
	return MixedFolderSelection{unit: unit, request: req, trace: trace, target: target, packet: raw}, nil
}
