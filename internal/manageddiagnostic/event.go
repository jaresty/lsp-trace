package manageddiagnostic

// Event is the portable diagnostic DTO. Operation storage and producer/consumer
// lifetimes belong to the acquisition scope in sessionruntime, not a second
// collector or a physical representation qualification.
type EventKind uint8

const (
	EventOperation EventKind = iota + 1
	EventTerminal
)

type Event struct {
	Sequence  uint64
	ElapsedNS int64
	Kind      EventKind
	Code      uint16
	Count     int64
	Flag      bool
}

type EventSnapshot struct {
	Events  []Event
	Omitted uint64
	Late    uint64
	Closed  bool
}
