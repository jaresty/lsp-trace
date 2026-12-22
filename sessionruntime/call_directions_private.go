package sessionruntime

// PrivateCallDirections selects the shared directional API's requested edges.
// Zero requests both directions.
type PrivateCallDirections uint8

const (
	PrivateCallsIncoming PrivateCallDirections = 1 << iota
	PrivateCallsOutgoing
)
