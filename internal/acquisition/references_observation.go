package acquisition

import (
	context "context"
)

// ReferencesObservation describes only what this invocation's client observed.
type ReferencesObservation string

const (
	ReferencesLocal    ReferencesObservation = "local_unsent"
	ReferencesProvider ReferencesObservation = "provider_error"
	ReferencesDecode   ReferencesObservation = "reply_decode_failure"
	ReferencesUnknown  ReferencesObservation = "transport_unknown"
)

func (v ReferencesObservation) valid() bool {
	switch v {
	case ReferencesLocal, ReferencesProvider, ReferencesDecode, ReferencesUnknown:
		return true
	}
	return false
}

type referencesObservationKey struct{}

// ObserveReferencesPrivate records a synchronous call-local fact, not a session's last RPC.
func ObserveReferencesPrivate(ctx context.Context, v ReferencesObservation) {
	if ctx == nil {
		return
	}
	if slot, ok := ctx.Value(referencesObservationKey{}).(*ReferencesObservation); ok {
		if !v.valid() {
			v = ReferencesUnknown
		}
		*slot = v
	}
}
