package sessionruntime

import (
	"bytes"
	"lsp-trace/internal/acquisition"
)

// The ordered bindings and original byte table are transferred only after seal
// verified them on disk. No partition handle survives discovery teardown.
type frozenSelectedOriginals struct {
	bindings  []censusDiskBinding
	originals censusDocuments
}

// MatchFrozenSelectedOriginal spends the one replay prepaid during capture. A
// rejected comparison consumes the slot as well; callers cannot retry it.
func (o PrivateDiscoveryOwnedMethods) MatchFrozenSelectedOriginal(i int, ac acquisition.AcquisitionContext, l acquisition.Locator, supply acquisition.Supply, want DocumentSupply) bool {
	if o.state == nil || o.state.documentManifest == nil {
		return false
	}
	o.state.nativeMu.Lock()
	defer o.state.nativeMu.Unlock()
	x := o.state.selectedOriginals
	if x == nil || i < 0 || i >= len(x.bindings) {
		return false
	}
	b := x.bindings[i]
	x.bindings[i] = censusDiskBinding{}
	if b.Bytes == 0 || b.Bytes != len(supply.Observation) || supply.URI != l.URI || supply.LanguageID != l.LanguageID {
		return false
	}
	work := uint64(b.Bytes + censusOriginalMax)
	got, e := x.originals.replay(b.Digest, supply.Observation, ac, l, &work)
	return e == nil && got.URI == want.URI && got.DocumentVersion == want.DocumentVersion && got.SessionID == want.SessionID && got.Generation == want.Generation && got.Classification == want.Classification && got.Method == want.Method && bytes.Equal(got.Content, want.Content) && bytes.Equal(got.Params, want.Params)
}
