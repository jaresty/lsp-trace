package acquisition

import ()

// ReplayInput is an in-memory observation boundary, not a serialized carrier.
// Records are actual ordered operation observations with their original evidence
// charges. Cache use and interruption declarations never create request records.
// Source/body de-embedding and live recording of declarations are later slices.
type ReplayInput struct {
	Request    Request
	Policy     string
	Records    []RequestRecord
	CacheStops []CacheQueryStop
	PathStop   *PathInterruption
}

// CacheQueryStop identifies a query scheduling coordinate. Visit is zero-based
// within target/direction and excludes frontier-only visits, which never query.
// It declares cancellation at an existing cache use, not a provider invocation.
type CacheQueryStop struct {
	TargetID  string
	Direction Direction
	Visit     int
	NodeID    string
	Reason    string
}

// PathInterruption declares an unfinished search prefix for one target. Work is
// the work consumed in that search (not cumulative work). Endpoints are derived
// from admitted resolutions. Cancellation stays sticky for following targets.
type PathInterruption struct {
	TargetID string
	Work     int
}
