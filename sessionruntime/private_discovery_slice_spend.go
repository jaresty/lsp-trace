package sessionruntime

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Slice attribution counts retained-byte reservations, not replies or decoder calls.
// The direct selector only issues prepare. Mixed method names are classified at
// the exchange, never retained. Zero buckets are omitted from the diagnostic.
type PrivateDiscoverySliceSpend struct {
	DirectPrepare PrivateDiscoverySliceBucket `json:"direct_prepare,omitzero"`
	MixedPrepare  PrivateDiscoverySliceBucket `json:"mixed_prepare,omitzero"`
	MixedSymbols  PrivateDiscoverySliceBucket `json:"mixed_symbols,omitzero"`
	MixedIncoming PrivateDiscoverySliceBucket `json:"mixed_incoming,omitzero"`
	MixedOutgoing PrivateDiscoverySliceBucket `json:"mixed_outgoing,omitzero"`
	Other         PrivateDiscoverySliceBucket `json:"other,omitzero"`
}

type PrivateDiscoverySliceBucket struct {
	Charges uint64 `json:"charges,omitempty"`
	Bytes   uint64 `json:"bytes,omitempty"`
	Hits    uint64 `json:"hits,omitempty"`
}

type sliceConsumer uint8

const (
	directSelector sliceConsumer = iota + 1
	mixedAcquisition
)

func (s *PrivateDiscoverySliceSpend) bucket(consumer sliceConsumer, method string) *PrivateDiscoverySliceBucket {
	if consumer == directSelector && method == "textDocument/prepareCallHierarchy" {
		return &s.DirectPrepare
	}
	if consumer == mixedAcquisition {
		switch method {
		case "textDocument/prepareCallHierarchy":
			return &s.MixedPrepare
		case "textDocument/documentSymbol":
			return &s.MixedSymbols
		case "callHierarchy/incomingCalls":
			return &s.MixedIncoming
		case "callHierarchy/outgoingCalls":
			return &s.MixedOutgoing
		}
	}
	return &s.Other
}

// An absent table is a legacy record. An explicitly present empty table must
// not be able to bypass reconciliation by decoding to the legacy zero value.
func (s *PrivateDiscoverySliceSpend) UnmarshalJSON(raw []byte) error {
	type fields PrivateDiscoverySliceSpend
	var v fields
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil || v == (fields{}) {
		return errors.New("invalid private discovery slice attribution")
	}
	*s = PrivateDiscoverySliceSpend(v)
	return nil
}

func (s PrivateDiscoverySliceSpend) valid(total uint64) bool {
	if s == (PrivateDiscoverySliceSpend{}) {
		return true
	} // legacy: no attribution
	for _, b := range [...]PrivateDiscoverySliceBucket{s.DirectPrepare, s.MixedPrepare, s.MixedSymbols, s.MixedIncoming, s.MixedOutgoing, s.Other} {
		if b.Bytes > total || (b.Charges == 0) != (b.Bytes == 0) || b.Charges > b.Bytes {
			return false
		}
		total -= b.Bytes
	}
	return total == 0
}
