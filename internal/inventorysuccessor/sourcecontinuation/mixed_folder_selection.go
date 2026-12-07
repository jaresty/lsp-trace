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
}
type mixedFolderEvidence struct {
	Schema, RunID, LeadID, Interpreter string
	Unit                               tp.PrivateSourceUnit
	Request                            describerequest.Record
	Host                               dw.ResponseHostV2
	Limits                             dw.SuppliedResponseLimits
	Trace                              json.RawMessage
}

func RetainMixedFolderDescribe(ctx context.Context, root *publication.Root, run, lead string, owner sessionruntime.PrivateDiscoveryOwnedMethods, interpreter string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	bad := func(e error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, e }
	if !durableID(run) || !smallSelectedV3(lead) || !smallSelectedV3(interpreter) || !limits.Valid() {
		return bad(ErrSelectedConsumerV3)
	}
	sel, e := PrepareMixedFolderSelection(ctx, owner, lead, b)
	if e != nil {
		return bad(e)
	}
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
	p := mixedFolderEvidence{"lsp-trace.mixed-folder-describe.v1", run, lead, interpreter, u, q, host, limits, sel.trace}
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
func PrepareMixedFolderSelection(ctx context.Context, owner sessionruntime.PrivateDiscoveryOwnedMethods, target string, b *CallerBudgetV3) (MixedFolderSelection, error) {
	var zero MixedFolderSelection
	id, n, ok := owner.SingleFolderSelection()
	if !ok || id != target || ctx == nil || ctx.Err() != nil || b == nil || n > 8<<20 || b.Reserve(ctx, n*16) != nil {
		return zero, ErrSelectedConsumerV3
	}
	w, err := programc.PartitionFolderMixed(owner, 1)
	if err != nil {
		return zero, err
	}
	r := w.Source
	t := r.Targets[0]
	if t.Admission != acquisition.Admitted || t.Resolution.Identity == nil || t.Resolution.Position == nil || t.Requested.ID != target {
		return zero, ErrSelectedConsumerV3
	}
	node := t.Resolution.Identity
	pos := t.Resolution.Position
	lease := owner.GroupingSession()
	if lease.SessionID != r.Request.Context.SessionID || lease.Generation != r.Request.Context.Generation {
		return zero, ErrSelectedConsumerV3
	}
	index := -1
	for i := 0; i < owner.GroupingQueryCount(); i++ {
		q, ok := owner.GroupingQuery(i)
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
	err = owner.ConsumeRetainedMethodV1(ctx, index, func(raw []byte, p sessionruntime.OwnedMethodPair) error {
		var orig struct{ Supply sessionruntime.DocumentSupply }
		if json.Unmarshal(raw, &orig) != nil || p.Source == nil || p.Method != "textDocument/documentSymbol" {
			return ErrSelectedConsumerV3
		}
		s := orig.Supply
		digest := fmt.Sprintf("sha256:%x", sha256.Sum256(s.Content))
		if p.SessionID != lease.SessionID || p.Generation != lease.Generation || s.SessionID != lease.SessionID || s.Generation != lease.Generation || s.URI != node.URI || p.Source.URI != s.URI || s.DocumentVersion != p.Source.Version || p.Source.SHA256 != digest {
			return ErrSelectedConsumerV3
		}
		matched := false
		for _, supply := range r.Supplies {
			var d sessionruntime.DocumentSupply
			if supply.URI == s.URI && json.Unmarshal(supply.Observation, &d) == nil && d.SessionID == s.SessionID && d.Generation == s.Generation && d.DocumentVersion == s.DocumentVersion && bytes.Equal(d.Content, s.Content) {
				matched = true
				break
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
	})
	if err != nil {
		return zero, err
	}
	trace, err := json.Marshal(struct {
		Target, Node         string
		DocumentSymbolWireID int64
		Contributions        []rg.PairContribution
		Predecessors         []programc.FolderOccurrencePredecessor
		Outgoing, Incoming   []acquisition.Expansion
	}{target, node.ID, wireID, w.Contributions, w.Predecessors, t.Outgoing.Expansions, t.Incoming.Expansions})
	if err != nil || len(trace) > 1<<20 {
		return zero, ErrSelectedConsumerV3
	}
	unit.ID = fmt.Sprintf("sha256:%x", sha256.Sum256(trace))
	dl, ok := ctx.Deadline()
	if !ok {
		return zero, ErrSelectedConsumerV3
	}
	req, err := describerequest.FormatPrivateSourceRequestCandidate(unit, int(min(time.Until(dl).Milliseconds(), 30000)), 1<<20)
	if err != nil {
		return zero, err
	}
	return MixedFolderSelection{unit, req, trace, target}, nil
}
