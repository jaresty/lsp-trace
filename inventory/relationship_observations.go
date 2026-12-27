package inventory

import (
	json "encoding/json"
	graph "lsp-trace/internal/graph"
)

// ProviderCallObservation is one original entry of one retained execution.
// Consumers attributes every matching selected operation use, in operation order;
// reuse does not repeat entries. Execution IDs are unique within validated evidence.
// Query and Endpoint are provider-reported items, not inferred graph identities.
// Incoming reports Endpoint calling Query; outgoing reports Query calling Endpoint.
// RawEntry retains the original JSON entry, including opaque endpoint data.
type ProviderCallObservation struct {
	ExecutionID     string
	Consumers       []RelationshipConsumer
	Method          string
	Direction       string
	Query           RelationshipSymbol
	Endpoint        RelationshipSymbol
	EntryOrdinal    int
	Sites           []RelationshipSite
	RawEntry        json.RawMessage
	RelationBinding string
	Qualification   string
}

// RelationshipConsumer is selected use attribution, not another observation.
// Query is the exact selected graph node; it does not prove provider item binding.
type RelationshipConsumer struct {
	UseID            string
	OperationOrdinal int
	TargetID         string
	Method           string
	Disposition      string
	State            string
	Query            RelationshipSymbol
}

type RelationshipSite struct {
	Ordinal int
	URI     string
	Range   graph.Range
}
