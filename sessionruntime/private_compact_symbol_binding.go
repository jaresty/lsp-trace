package sessionruntime

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
)

// Stored on the issuing owner, never reconstructed from a presented record.
// Multiple scheduled requests may legitimately refer to the same wire pair.
type compactSymbolBinding struct {
	target          string
	context         acquisition.AcquisitionContext
	sourceDigest    [sha256.Size]byte
	request, supply string
	pairIndex       int
	original        [sha256.Size]byte
}

type compactSymbolBindings map[string]compactSymbolBinding

func (b *compactSymbolBindings) issue(token string, record compactSymbolBinding) bool {
	if token == "" || record.request == "" || record.supply == "" || record.pairIndex < 0 {
		return false
	}
	if _, exists := (*b)[token]; exists {
		return false
	}
	if *b == nil {
		*b = make(compactSymbolBindings)
	}
	(*b)[token] = record
	return true
}

// lookup does not retire the pair. Projection owns the retirement decision.
func (o PrivateDiscoveryOwnedMethods) lookupCompactSymbol(token, request, supply string) (compactSymbolBinding, bool) {
	if !o.Available() {
		return compactSymbolBinding{}, false
	}
	s := o.state
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	return o.lookupCompactSymbolLocked(token, request, supply)
}
func (o PrivateDiscoveryOwnedMethods) lookupCompactSymbolLocked(token, request, supply string) (compactSymbolBinding, bool) {
	s := o.state
	r, ok := s.symbolBindings[token]
	if !ok || !o.Available() || r.request != request || r.supply != supply || r.pairIndex >= len(s.pairs) || s.groupingTaken[r.pairIndex] {
		return compactSymbolBinding{}, false
	}
	if sha256.Sum256(s.pairs[r.pairIndex].Result) != r.original {
		return compactSymbolBinding{}, false
	}
	return r, true
}

// SymbolOriginal authenticates without retiring the pair used by projection.
func (o PrivateDiscoveryOwnedMethods) SymbolOriginal(rec acquisition.RequestRecord, id string, supply acquisition.Supply, limit int) ([]byte, error) {
	var token string
	if !o.Available() || rec.Method != "textDocument/documentSymbol" || json.Unmarshal(rec.Response, &token) != nil {
		return nil, ErrPrivateDiscovery
	}
	encoded, _ := json.Marshal(token)
	if !bytes.Equal(encoded, rec.Response) {
		return nil, ErrPrivateDiscovery
	}
	s := o.state
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	b, ok := s.symbolBindings[token]
	if !ok || b.pairIndex < 0 || b.pairIndex >= len(s.pairs) || len(s.pairs[b.pairIndex].Result) > limit {
		return nil, ErrPrivateDiscovery
	}
	b, ok = o.lookupCompactSymbolLocked(token, rec.ID, id)
	if !ok || b.context != rec.Context || b.target != rec.TargetID || sha256.Sum256(supply.Observation) != b.sourceDigest {
		return nil, ErrPrivateDiscovery
	}
	p := s.pairs[b.pairIndex]
	if p.Source == nil || p.Source.URI != supply.URI || p.Method != rec.Method || !bytes.Equal(p.Params, rec.Params) {
		return nil, ErrPrivateDiscovery
	}
	src := s.sources[p.Source.URI]
	if src == nil || src.URI != p.Source.URI || src.SessionID != s.sessionID || src.Generation != s.generation || src.DocumentVersion != p.Source.Version || p.SessionID != s.sessionID || p.Generation != s.generation || p.Key.Generation != s.generation || p.Key.ID == 0 || p.Source.SHA256 != fmt.Sprintf("sha256:%x", sha256.Sum256(src.Content)) {
		return nil, ErrPrivateDiscovery
	}
	return bytes.Clone(p.Result), nil
}
