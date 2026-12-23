package retainedprojection

import (
	"lsp-trace/internal/sourceobject"
	"testing"
)

type overflowTrap struct{ t *testing.T }

func (s overflowTrap) Get(sourceobject.Identity) (sourceobject.Object, error) {
	s.t.Fatal("lookup occurred before overflow refusal")
	return sourceobject.Object{}, nil
}

func TestNativeSelectedAccountingOverflow(t *testing.T) {
	cache := mixedLookup{ctx: t.Context(), lookup: overflowTrap{t}, bytes: ^uint64(0) - 1, values: map[sourceobject.Identity]mixedObjectResult{}}
	// No caller quota is elected. Reject arithmetic overflow before any lookup.
	if _, err := cache.Get(sourceobject.Identity{ByteLength: 2}); err == nil {
		t.Fatal("selected byte accounting overflow accepted")
	}
	if cache.bytes != ^uint64(0)-1 {
		t.Fatal("accounting wrapped")
	}
}
