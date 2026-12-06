package sessionruntime

import (
	"crypto/sha256"
	json "encoding/json/v2"
	"lsp-trace/internal/lsp"
	sp "lsp-trace/internal/sourceposition"
)

// PrivateOutgoingObservation is display metadata, never a transferable original.
type PrivateOutgoingObservation struct {
	CallerURI, CalleeURI                       string
	RequestID                                  uint64
	CallerSelection, CalleeSelection, Callsite lsp.Range
}

func (o PrivateDiscoveryOwnedMethods) OutgoingObservation(index int) (PrivateOutgoingObservation, bool) {
	if index >= 0 && index < o.NativeCallCount() {
		if p := o.state.calls[index].observation; p != nil {
			return *p, true
		}
	}
	return PrivateOutgoingObservation{}, false
}

// Wire coordinates are required: missing line or character is not zero.
type observationPosition struct {
	Line      *uint32 `json:"line"`
	Character *uint32 `json:"character"`
}
type observationRange struct {
	Start observationPosition `json:"start"`
	End   observationPosition `json:"end"`
}

func (r observationRange) span() (lsp.Range, bool) {
	if r.Start.Line == nil || r.Start.Character == nil || r.End.Line == nil || r.End.Character == nil {
		return lsp.Range{}, false
	}
	return lsp.Range{Start: lsp.Position{Line: *r.Start.Line, Character: *r.Start.Character}, End: lsp.Position{Line: *r.End.Line, Character: *r.End.Character}}, true
}

type observationItem struct {
	URI       string           `json:"uri"`
	Name      string           `json:"name"`
	Selection observationRange `json:"selectionRange"`
}

// Caller holds the discovery window lock. Decode only a checked runtime exchange;
// require one returned endpoint and one occurrence, with locally supplied source.
func (w *privateDiscoveryWindow) observeSingletonOutgoing(s *privateDiscoveryOwnedMethods, v PrivateDirectionalEvidenceViewV2) (*PrivateOutgoingObservation, bool) {
	// The portable coordinates in this version are UTF-16. Other encodings
	// require an explicit wire contract, not reinterpretation of columns.
	if v.Metadata.PositionEncoding != "utf-16" {
		return nil, true
	}
	for _, r := range v.Requests {
		if r.Method != "callHierarchy/outgoingCalls" || r.RequestID == 0 || r.Generation != s.generation || len(r.Params) > 4096 || len(r.Result) > 4096 {
			continue
		}
		n := uint64(len(r.Params) + len(r.Result) + 256)
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, 32 * n}, privateDiscoveryCharge{&w.remaining.RetainedBytes, 16 * n}) {
			return nil, false
		}
		if r.Wire.RequestIDPrivate != r.RequestID || r.Wire.GenerationPrivate != s.generation || r.Wire.ResultSHA256Private != sha256.Sum256(r.Result) {
			continue
		}
		var p struct {
			Item observationItem `json:"item"`
		}
		var out []struct {
			To         observationItem    `json:"to"`
			FromRanges []observationRange `json:"fromRanges"`
		}
		if json.Unmarshal(r.Params, &p) != nil || json.Unmarshal(r.Result, &out) != nil || len(out) != 1 || len(out[0].FromRanges) != 1 || p.Item.URI != v.Supply.URI {
			continue
		}
		a, b := s.sources[p.Item.URI], s.sources[out[0].To.URI]
		if a == nil || b == nil || a.Generation != s.generation || b.Generation != s.generation || a.SessionID != s.sessionID || b.SessionID != s.sessionID {
			continue
		}
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, 32 * uint64(len(a.Content)+len(b.Content)+1)}) {
			return nil, false
		}
		slice := func(src []byte, r lsp.Range) ([]byte, bool) {
			lo, hi, e := sp.Offsets(src, v.Metadata.PositionEncoding, sp.Range{Start: sp.Position(r.Start), End: sp.Position(r.End)})
			if e != nil || lo >= hi {
				return nil, false
			}
			return src[lo:hi], true
		}
		if !nativeCallsQueryIntegrityV2(s, v) {
			continue
		}
		from, ok1 := p.Item.Selection.span()
		to, ok2 := out[0].To.Selection.span()
		site, ok3 := out[0].FromRanges[0].span()
		if !ok1 || !ok2 || !ok3 {
			continue
		}
		caller, ok := slice(a.Content, from)
		if !ok || string(caller) != p.Item.Name {
			continue
		}
		callee, ok := slice(b.Content, to)
		if !ok || string(callee) != out[0].To.Name {
			continue
		}
		if _, ok = slice(a.Content, site); !ok {
			continue
		}
		return &PrivateOutgoingObservation{p.Item.URI, out[0].To.URI, r.RequestID, from, to, site}, true
	}
	return nil, true
}
