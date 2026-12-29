package acquisition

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
