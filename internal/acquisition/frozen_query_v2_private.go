package acquisition

import (
	errors "errors"
	utf8 "unicode/utf8"
)

// These private V2 metadata limits are not public acquisition defaults.
const (
	frozenQueryMembersPrivateV2    = 16
	frozenQueryURIBytesPrivateV2   = 8192
	frozenQueryTotalBytesPrivateV2 = 128 << 10
)

// FrozenQueryDeclarationPrivateV2 is immutable restrict-only query metadata.
// It grants no acquisition authorization, source custody, or Manager binding.
// Copies share immutable state; the zero value is invalid.
type FrozenQueryDeclarationPrivateV2 struct{ state *frozenQueryStatePrivateV2 }

type frozenQueryStatePrivateV2 struct {
	members []string
	seal    *frozenQuerySealPrivateV2
}

type frozenQuerySealPrivateV2 struct{ marker byte }

var frozenQuerySealV2 = &frozenQuerySealPrivateV2{marker: 1}

func validateFrozenMembersPrivateV2(members []string) error {
	// Preflight all lengths before UTF-8 checks, parsing, copying, or maps.
	if len(members) < 1 || len(members) > frozenQueryMembersPrivateV2 {
		return errors.New("private V2 frozen query member count must be 1..16")
	}
	total := 0
	for _, uri := range members {
		if len(uri) > frozenQueryURIBytesPrivateV2 || len(uri) > frozenQueryTotalBytesPrivateV2-total {
			return errors.New("private V2 frozen query metadata byte limit exceeded")
		}
		total += len(uri)
	}
	for i, uri := range members {
		if !utf8.ValidString(uri) || !canonicalURI(uri) || (i > 0 && members[i-1] >= uri) {
			return errors.New("private V2 frozen query declaration must be sorted canonical unique URIs")
		}
	}
	return nil
}

func (d FrozenQueryDeclarationPrivateV2) validate() error {
	if d.state == nil || d.state.seal != frozenQuerySealV2 {
		return errors.New("invalid private V2 frozen query declaration")
	}
	return validateFrozenMembersPrivateV2(d.state.members)
}

func (d FrozenQueryDeclarationPrivateV2) contains(uri string) bool {
	if d.validate() != nil {
		return false
	}
	for _, member := range d.state.members {
		if member == uri {
			return true
		}
	}
	return false
}
