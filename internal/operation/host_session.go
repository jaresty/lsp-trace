package operation

import (
	"fmt"
	"lsp-trace/internal/session"
)

// HostSession is process-local execution metadata, never decoded from a request
// or artifact. Only a host resolver can create a nonzero binding.
type HostSession struct {
	id         string
	generation uint64
}

func (b *HostSession) Selector() (string, uint64) {
	if b == nil {
		return "", 0
	}
	return b.id, b.generation
}
func (b *HostSession) Matches(id string, generation uint64) bool {
	return b != nil && b.id != "" && b.generation != 0 && b.id == id && b.generation == generation
}

func ResolveHostSession(resolver interface {
	ResolveSessionSelector(string, uint64) (string, uint64, session.Failure)
}, id string, generation uint64) (*HostSession, *Failure) {
	canonical, exact, f := resolver.ResolveSessionSelector(id, generation)
	if f != "" {
		return nil, &Failure{Code: string(f)}
	}
	if canonical == "" || exact == 0 || (generation != 0 && generation != exact) {
		return nil, &Failure{Code: FailureInvalidInput, Err: fmt.Errorf("host resolution must preserve exact generation")}
	}
	return &HostSession{id: canonical, generation: exact}, nil
}
