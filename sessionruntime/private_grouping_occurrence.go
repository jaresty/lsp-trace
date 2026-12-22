package sessionruntime

import (
	"encoding/json"
	"fmt"
	methodsyntax "lsp-trace/internal/adr0011methodsyntax"
	qt "lsp-trace/internal/adr0011querytarget"
	"lsp-trace/internal/strictjson"
)

// SelectPrivateDefinitionOccurrenceV1 is a pure revalidation of historical
// evidence, not a custody issuer. A containing symbol is context, not the
// definition target and not proof that the occurrence is a call.
func SelectPrivateDefinitionOccurrenceV1(q qt.Query, symbols []byte, pair OwnedMethodPair) (qt.Candidate, error) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Position struct{ Line, Character *uint32 } `json:"position"`
	}
	if pair.Method != "textDocument/definition" || pair.SessionID != q.SessionID || pair.Generation != q.Generation || pair.Source == nil || pair.Source.URI != q.URI || pair.Source.SHA256 != q.SourceDigest || fmt.Sprint(pair.Source.Version) != q.DocumentVersion || strictjson.RejectDuplicates(pair.Params) != nil || json.Unmarshal(pair.Params, &p) != nil || p.TextDocument.URI != q.URI || p.Position.Line == nil || p.Position.Character == nil || *p.Position.Line != q.Line || *p.Position.Character != q.Character {
		return qt.Candidate{}, ErrPrivateGroupingOwned
	}
	result, failure := methodsyntax.ParseRaw(pair.Method, pair.Result, 256)
	if failure != nil || len(result.Items) == 0 {
		return qt.Candidate{}, ErrPrivateGroupingOwned
	}
	return qt.SelectOccurrenceContainerV1(q, symbols)
}

// ReselectPrivateGroupingTargetV1 preserves declaration-only selection unless
// the retained view explicitly carries the separate occurrence representation.
func ReselectPrivateGroupingTargetV1(v PrivateGroupingOwnedView) (qt.Candidate, error) {
	if v.Target.Version != qt.OccurrenceCandidateVersionV1 {
		return qt.SelectDocumentSymbolCandidateV1(v.Query, v.Symbol.Result)
	}
	if len(v.Methods) != 1 {
		return qt.Candidate{}, ErrPrivateGroupingOwned
	}
	return SelectPrivateDefinitionOccurrenceV1(v.Query, v.Symbol.Result, v.Methods[0])
}
