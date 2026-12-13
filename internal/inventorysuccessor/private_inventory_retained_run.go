//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"sync/atomic"
	"time"
)

// These are retained evidence descriptors, never live-original issuance tokens.
// Original preserves actual source bytes and request/response identity. Proof
// and Composite are present only after the existing native converter succeeds.
type InventoryRetainedFamilyV1 struct {
	OriginalEncoding           string `json:",omitempty"`
	RetentionDisposition       string `json:",omitempty"`
	Family, Disposition, URI   string
	Symbol                     int
	Position                   lsp.Position
	Ordinal                    uint64
	RequestID, Generation      uint64
	Original, Proof, Composite publication.StoredObject
	ConversionUnavailable      bool
}
type InventoryRetainedBatchEvidenceV1 struct {
	LinuxPreparation                       *InventoryLinuxPreparationHistoryV1 `json:",omitempty"`
	Schema, RunID, ParentHead, Denominator string
	BatchOrdinal                           int
	Families                               []InventoryRetainedFamilyV1
	Unknown                                bool
	ReservationBefore, ReservationClaim    []byte
}
type InventoryRetainedResultV1 struct{ state *inventoryRetainedResultV1 }
type inventoryRetainedResultV1 struct {
	stageMixed    bool
	selection     *retainedPreparationInput
	used          atomic.Bool
	terminalTaken atomic.Bool
	totalMembers  int
	root          *publication.Root
	claimed       []byte
	deadline      time.Time
	evidence      InventoryRetainedBatchEvidenceV1
}

// Take verifies actual immutable objects and retires the result before delivery.
// There is no constructor from a descriptor, stored JSON, or reopened head.
func (r InventoryRetainedResultV1) Take(ctx context.Context, root *publication.Root, claimed []byte) (InventoryRetainedBatchEvidenceV1, error) {
	if r.state == nil || !r.state.used.CompareAndSwap(false, true) {
		return InventoryRetainedBatchEvidenceV1{}, ErrPrivateDiscoveryOperationV2
	}
	s := r.state
	if ctx == nil || ctx.Err() != nil || root != s.root || !bytes.Equal(claimed, s.claimed) || !time.Now().Before(s.deadline) {
		return InventoryRetainedBatchEvidenceV1{}, ErrPrivateDiscoveryOperationV2
	}
	for _, f := range s.evidence.Families {
		if f.Disposition == "OBSERVED" || f.Disposition == "OBSERVED_EMPTY" {
			if !f.Original.Valid() || f.RequestID == 0 || f.Generation == 0 {
				return InventoryRetainedBatchEvidenceV1{}, ErrPrivateDiscoveryOperationV2
			}
		}
		for _, ref := range []publication.StoredObject{f.Original, f.Proof, f.Composite} {
			if ref == (publication.StoredObject{}) {
				continue
			}
			if ref.Bytes > 16<<20 {
				return InventoryRetainedBatchEvidenceV1{}, ErrPrivateDiscoveryOperationV2
			}
			if _, e := publication.ReadObject(root, "inventory-retained-original-", ref); e != nil {
				return InventoryRetainedBatchEvidenceV1{}, e
			}
		}
	}
	out := s.evidence
	out.Families = append([]InventoryRetainedFamilyV1(nil), out.Families...)
	out.ReservationBefore = bytes.Clone(out.ReservationBefore)
	out.ReservationClaim = bytes.Clone(out.ReservationClaim)
	return out, nil
}

type retainedDiscoveryClientV1 interface {
	Supply(context.Context, string, string) error
	SupportsDocumentSymbols() bool
	SupportsDefinitions() bool
	SupportsReferences() bool
	SupportsCallHierarchy() bool
	DocumentSymbols(context.Context, lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error)
	Definition(context.Context, string, lsp.Position) (json.RawMessage, error)
	References(context.Context, string, lsp.Position) ([]lsp.Location, error)
	PrepareCallHierarchy(context.Context, lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error)
}

func retainedEmptyV1(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return bytes.Equal(raw, []byte("[]")) || bytes.Equal(raw, []byte("null"))
}

// This scheduling core has no issuance or storage authority. The only production
// entry supplies the actual funded discovery session, not caller evidence DTOs.
func ObserveRetainedQueriesV1(ctx context.Context, r retainedDiscoveryClientV1, m sessionruntime.PrivateDiscoveryMember, limit uint64) ([]InventoryRetainedFamilyV1, error) {
	if limit < 1 || limit > 128 {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	if e := r.Supply(ctx, m.URI, m.LanguageID); e != nil {
		return nil, e
	}
	out := []InventoryRetainedFamilyV1{}
	add := func(f string, symbol int, pos lsp.Position, d string) {
		out = append(out, InventoryRetainedFamilyV1{Family: f, Symbol: symbol, Position: pos, URI: m.URI, Disposition: d})
	}
	if !r.SupportsDocumentSymbols() {
		add("SYMBOLS", 0, lsp.Position{}, "UNSUPPORTED")
		return out, nil
	}
	symbols, e := r.DocumentSymbols(ctx, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: m.URI}})
	if e != nil {
		return nil, e
	}
	disposition := "OBSERVED"
	if len(symbols) == 0 {
		disposition = "OBSERVED_EMPTY"
	}
	add("SYMBOLS", 0, lsp.Position{}, disposition)
	used := uint64(1)
	nodes := 0
	truncated := false
	seen := map[lsp.Position]bool{}
	le := func(a, b lsp.Position) bool { return a.Line < b.Line || a.Line == b.Line && a.Character <= b.Character }
	var visit func([]lsp.DocumentSymbol, int) error
	visit = func(ss []lsp.DocumentSymbol, depth int) error {
		if depth > 64 {
			return ErrPrivateDiscoveryOperationV2
		}
		for _, symbol := range ss {
			if truncated {
				return nil
			}
			if nodes >= 1024 {
				truncated = true
				add("SYMBOLS", nodes, lsp.Position{}, "UNATTEMPTED")
				return nil
			}
			index := nodes
			nodes++
			p := symbol.SelectionRange.Start
			supported := symbol.Kind == 6 || symbol.Kind == 9 || symbol.Kind == 12 // LSP Method, Constructor, Function
			validRange := le(symbol.Range.Start, symbol.SelectionRange.Start) && le(symbol.SelectionRange.Start, symbol.SelectionRange.End) && le(symbol.SelectionRange.End, symbol.Range.End)
			if supported && (!validRange || seen[p] || symbol.LocationURI != "" && symbol.LocationURI != m.URI) {
				for _, f := range []string{"D", "R", "INCOMING", "OUTGOING"} {
					add(f, index, p, "UNAVAILABLE")
				}
			} else if !supported {
				for _, f := range []string{"D", "R", "INCOMING", "OUTGOING"} {
					add(f, index, p, "UNSUPPORTED")
				}
			} else {
				seen[p] = true
				for _, f := range []string{"D", "R"} {
					if used == limit {
						add(f, index, p, "UNATTEMPTED")
						continue
					}
					if f == "D" && !r.SupportsDefinitions() || f == "R" && !r.SupportsReferences() {
						add(f, index, p, "UNSUPPORTED")
						continue
					}
					used++
					empty := false
					var err error
					if f == "D" {
						var raw json.RawMessage
						raw, err = r.Definition(ctx, m.URI, p)
						empty = retainedEmptyV1(raw)
					} else {
						var locations []lsp.Location
						locations, err = r.References(ctx, m.URI, p)
						empty = len(locations) == 0
					}
					d := "OBSERVED"
					if err != nil {
						d = "UNAVAILABLE"
					} else if empty {
						d = "OBSERVED_EMPTY"
					}
					add(f, index, p, d)
				}
				if !r.SupportsCallHierarchy() {
					add("INCOMING", index, p, "UNSUPPORTED")
					add("OUTGOING", index, p, "UNSUPPORTED")
				} else if limit-used < 3 {
					add("INCOMING", index, p, "UNATTEMPTED")
					add("OUTGOING", index, p, "UNATTEMPTED")
				} else {
					used += 3 // prepare + incoming + outgoing, acquired once by the owned API
					items, err := r.PrepareCallHierarchy(ctx, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: m.URI}, Position: p})
					d := "ACQUIRED_CALLS"
					if err != nil || len(items) != 1 {
						d = "UNAVAILABLE"
					}
					add("INCOMING", index, p, d)
					add("OUTGOING", index, p, d)
				}
			}
			if e := visit(symbol.Children, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(symbols, 0); e != nil {
		return nil, e
	}
	return out, nil
}

// AcquireRetainedInventoryBatchV1 is the connected, one-owner path. The fresh
// parent CAS funded both native work and every bounded conversion before Execute.
// No M/P/S, semantic admission, or provider request occurs during conversion.
func AcquireRetainedInventoryBatchV1(ctx context.Context, o InventoryFundedDiscoveryV1, c sessionruntime.PrivateDiscoveryConstruction) (InventoryRetainedResultV1, error) {
	boundary := RetainedBatchInput
	bad := func(e error) (InventoryRetainedResultV1, error) {
		recordRetainedQualification(boundary, e)
		if e == nil {
			e = ErrPrivateDiscoveryOperationV2
		}
		return InventoryRetainedResultV1{}, e
	}
	if o.state == nil || (o.state.permit.schema != InventoryRetainedHeadVersionV1 && o.state.permit.schema != InventoryLinuxHeadVersionV1) || len(c.Members) != 1 {
		return bad(nil)
	}
	s := o.state
	parent, fields, e := inventoryParentDecodeV1(s.permit.claimed)
	if e != nil {
		return bad(e)
	}
	var progress retainedProgressV1
	if json.Unmarshal(fields["Acquisition"], &progress) != nil || progress.Slot == nil {
		return bad(nil)
	}
	var families []InventoryRetainedFamilyV1
	boundary = RetainedBatchExecute
	e = o.Execute(ctx, c, func(ctx context.Context, r *sessionruntime.PrivateDiscoverySession) error {
		var err error
		// The callback is synchronous. Compile out its diagnostic capture in
		// the ordinary build; never add a field to funded construction identity.
		if retainedQualificationEnabled {
			boundary = RetainedBatchQueries
		}
		families, err = ObserveRetainedQueriesV1(ctx, r, c.Members[0], progress.BatchQueries)
		if retainedQualificationEnabled && err == nil {
			boundary = RetainedBatchAfterQueries
		}
		return err
	})
	completion := o.Complete(ctx)
	recordRetainedOutcomes(e, completion)
	if e != nil {
		return bad(e)
	}
	if completion != nil {
		boundary = RetainedBatchComplete
		return bad(completion)
	}
	boundary = RetainedBatchMaterialize
	methods := o.OwnedMethods()
	if !methods.Available() {
		// Unsupported document symbols has no completed method original to transfer.
		if len(families) != 1 || families[0].Disposition != "UNSUPPORTED" {
			return bad(nil)
		}
	}
	// Freeze the exact parent claim before any conversion effects.
	current, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, s.permit.root, s.permit.selector, int64(len(s.permit.claimed)))
	if e != nil || !bytes.Equal(current, s.permit.claimed) {
		return bad(e)
	}
	var pick *retainedPreparationInput
	prepare := s.permit.selectLivePair && s.permit.schema == InventoryRetainedHeadVersionV1
	var ambiguous bool
	// On the opt-in path convert C before retiring D/R. Keep at most one
	// converted candidate, and never reorder the durable evidence sequence.
	var order []int
	if prepare {
		order = make([]int, 0, len(families))
		for _, native := range []bool{true, false} {
			for i, f := range families {
				if (f.Family == "INCOMING" || f.Family == "OUTGOING") == native {
					order = append(order, i)
				}
			}
		}
	}
	published := map[int]publication.StoredObject{}
	nativePublished := map[int]PrivateRetainedNativeSummaryV1{}
	generation := methods.GroupingSession().Generation
	unknown := false
	for i := range families {
		if prepare {
			i = order[i]
		}
		f := &families[i]
		f.Ordinal = progress.Next.Ordinal + uint64(i)
		if f.Ordinal < progress.Next.Ordinal {
			return bad(nil)
		}
		if f.Disposition == "UNSUPPORTED" || f.Disposition == "UNAVAILABLE" || f.Disposition == "UNATTEMPTED" || f.Disposition == "UNCERTAIN_SPENT" {
			unknown = true
			continue
		}
		if f.Family == "INCOMING" || f.Family == "OUTGOING" {
			index := -1
			for j := 0; j < methods.NativeCallCount(); j++ {
				q, ok := methods.GroupingQuery(methods.GroupingCallBase() + j)
				if ok && q.URI == f.URI && q.Line == f.Position.Line && q.Character == f.Position.Character {
					if index != -1 {
						return bad(nil)
					}
					index = j
				}
			}
			if index < 0 {
				f.Disposition = "UNAVAILABLE"
				unknown = true
				continue
			}
			summary, ok := nativePublished[index]
			if !ok {
				child, e := s.permit.root.OpenPrivateChild(fmt.Sprintf("inventory-retain-%s-%06d-%06d", s.permit.claim.RunID, s.permit.claim.Ordinal, index), true)
				if e != nil {
					return bad(e)
				}
				funding := inventorySelectedFundingV1{decision: hashLabelV2(string(s.permit.claimed)), ceiling: countersFromV2(retentionProfileForPolicyV3(s.permit.originalRetention).Child)}
				var retention *retainedOriginalBindingV2
				if s.permit.originalRetention == InventoryOriginalRetentionPolicyV2 || s.permit.originalRetention == InventoryOriginalRetentionPolicyV3 {
					retention = &retainedOriginalBindingV2{Policy: s.permit.originalRetention, RunID: s.permit.claim.RunID, ParentHead: hashLabelV2(string(s.permit.claimed)), ConfigID: parent.State.ID, BatchOrdinal: s.permit.claim.Ordinal}
				}
				converted, err := transferLocalFolderNativeCallsPolicyV2(ctx, child, s.operation, index, &funding, retention)
				if err != nil {
					if closeErr := child.Close(); closeErr != nil {
						return bad(closeErr)
					}
					// The transfer has retired its original. Preserve independent
					// D/R evidence, but never try this native slot a second time.
					for j := i; j < len(families); j++ {
						if families[j].Symbol == f.Symbol && (families[j].Family == "INCOMING" || families[j].Family == "OUTGOING") {
							families[j].Disposition = "UNCERTAIN_SPENT"
						}
					}
					unknown = true
					continue
				}
				summary, ok = converted.Summary()
				if !ok {
					_ = child.Close()
					return bad(nil)
				}
				original, err := publication.ReadObject(child, "inventory-retained-original-", summary.Original)
				if err == nil {
					summary.Original, err = publication.StoreObject(s.permit.root, "inventory-retained-original-", original)
				}
				var proof, composite []byte
				if err == nil && !summary.ConversionUnavailable {
					proof, err = publication.ReadVerifiedBoundFileCheckedContext(ctx, child, summary.ProofSelector, 16<<20)
				}
				if err == nil && !summary.ConversionUnavailable {
					composite, err = publication.ReadVerifiedBoundFileCheckedContext(ctx, child, summary.CompositeSelector, 16<<20)
				}
				if err == nil && !summary.ConversionUnavailable {
					f.Proof, err = publication.StoreObject(s.permit.root, "inventory-retained-original-", proof)
				}
				if err == nil && !summary.ConversionUnavailable {
					f.Composite, err = publication.StoreObject(s.permit.root, "inventory-retained-original-", composite)
				}
				closeErr := child.Close()
				if err != nil {
					return bad(err)
				}
				if closeErr != nil {
					return bad(closeErr)
				}
				// Both family records refer to the exact same original triplet and proof.
				for j := i; j < len(families); j++ {
					if families[j].Symbol == f.Symbol && (families[j].Family == "INCOMING" || families[j].Family == "OUTGOING") {
						families[j].Proof = f.Proof
						families[j].Composite = f.Composite
					}
				}
				if prepare && !ambiguous && !summary.ConversionUnavailable && (!summary.IncomingEmpty || !summary.OutgoingEmpty) {
					for j := 0; j < methods.GroupingQueryCount(); j++ {
						q, ok := methods.GroupingQuery(j)
						if !ok {
							return bad(nil)
						}
						if q.ObservedEmpty || q.URI != f.URI || q.Line != f.Position.Line || q.Character != f.Position.Character || q.Method != "textDocument/references" && q.Method != "textDocument/definition" {
							continue
						}
						if pick != nil {
							pick = nil
							ambiguous = true
							break
						}
						pick = &retainedPreparationInput{methodIndex: j, native: converted}
					}
				}
				nativePublished[index] = summary
			}
			f.Original = summary.Original
			f.ConversionUnavailable = summary.ConversionUnavailable
			f.RetentionDisposition = summary.RetentionDisposition
			f.OriginalEncoding = summary.OriginalEncoding
			unknown = unknown || summary.ConversionUnavailable
			f.Generation = summary.Generation
			f.Disposition = "OBSERVED"
			if f.Family == "INCOMING" {
				f.RequestID = summary.OriginalRequestIDs[1]
				if summary.IncomingEmpty {
					f.Disposition = "OBSERVED_EMPTY"
				}
			} else {
				f.RequestID = summary.OriginalRequestIDs[2]
				if summary.OutgoingEmpty {
					f.Disposition = "OBSERVED_EMPTY"
				}
			}
			continue
		}
		method := map[string]string{"SYMBOLS": "textDocument/documentSymbol", "D": "textDocument/definition", "R": "textDocument/references"}[f.Family]
		index := -1
		for j := 0; j < methods.GroupingQueryCount(); j++ {
			q, ok := methods.GroupingQuery(j)
			if ok && q.Method == method && q.URI == f.URI && (f.Family == "SYMBOLS" || q.Line == f.Position.Line && q.Character == f.Position.Character) {
				if index != -1 {
					return bad(nil)
				}
				index = j
			}
		}
		if index < 0 {
			return bad(nil)
		}
		if _, duplicate := published[index]; duplicate {
			return bad(nil)
		}
		retain := func(raw []byte, p sessionruntime.OwnedMethodPair) error {
			if p.Method != method || p.Source == nil || p.Source.URI != f.URI || p.Generation != generation {
				return ErrPrivateDiscoveryOperationV2
			}
			ref, err := publication.StoreObject(s.permit.root, "inventory-retained-original-", raw)
			if err != nil {
				return err
			}
			got, err := publication.ReadObject(s.permit.root, "inventory-retained-original-", ref)
			if err != nil || !bytes.Equal(raw, got) {
				return ErrPrivateDiscoveryOperationV2
			}
			f.Original = ref
			f.RequestID = p.Key.ID
			f.Generation = p.Generation
			published[index] = ref
			empty := retainedEmptyV1(p.Result)
			if (f.Disposition == "OBSERVED_EMPTY") != empty {
				return ErrPrivateDiscoveryOperationV2
			}
			return nil
		}
		if pick != nil && pick.methodIndex == index {
			pick.method, e = methods.TransferRetainedGrouping(ctx, index, retain)
			pick.ordinal = f.Ordinal
		} else {
			e = methods.ConsumeRetainedMethodV1(ctx, index, retain)
		}
		if e != nil {
			return bad(e)
		}
	}
	if ctx.Err() != nil || !time.Now().Before(s.permit.claim.Binding.Deadline) {
		return bad(nil)
	}
	result := InventoryRetainedBatchEvidenceV1{LinuxPreparation: s.permit.linuxHistory, Schema: retainedBatchSchemaForPolicyV2(s.permit.originalRetention), RunID: s.permit.claim.RunID, ParentHead: hashLabelV2(string(s.permit.claimed)), Denominator: s.permit.claim.Binding.DenominatorDigest, BatchOrdinal: s.permit.claim.Ordinal, Families: families, Unknown: unknown, ReservationBefore: bytes.Clone(s.permit.before), ReservationClaim: bytes.Clone(s.permit.claimed)}
	recordRetainedQualification(RetainedBatchResult, nil)
	return InventoryRetainedResultV1{&inventoryRetainedResultV1{stageMixed: s.permit.stageMixed, selection: pick, root: s.permit.root, claimed: bytes.Clone(s.permit.claimed), deadline: s.permit.claim.Binding.Deadline, evidence: result, totalMembers: s.permit.retainedMembers}}, nil
}
