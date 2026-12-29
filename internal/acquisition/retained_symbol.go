package acquisition

type symbolOwnerKey struct{}

type symbolOfferKey struct{}

type SymbolOffer struct {
	RequestID, TargetID string
	OriginalLimit       int
	Token               string
}
