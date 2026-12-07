package provisionalfeaturecatalog

import (
	"bytes"
	"context"
	"encoding/json"
)

// A binding is data, not a review grant. Its hash and byte count come from
// the description object's verified publication in the accepted Describe CAS.
type MixedDescriptionBinding struct {
	Lead, InputDigest, DescriptionDigest string
	DescriptionBytes                     int
}

// Upper bounds the same operations reserved below: global membership/index,
// locating the evidence array in the sealed encoding, and each commitment join.
func ReviewedBindingQuote(catalogBytes, descriptionBytes, items uint64) uint64 {
	return 2*catalogBytes + 4*descriptionBytes + items*8192 + 8192
}

// ReviewedMixedMembership returns flags in *Describe order*, not evidence ID
// order. The only source of membership is the one sealed corrected group set.
// No per-record operation interprets, amends, or publishes a judgment.
func (c NativeCatalogV3) ReviewedMixedMembership(ctx context.Context, bindings []MixedDescriptionBinding) ([]bool, error) {
	bad := func() ([]bool, error) { return nil, ErrNativeCatalogV3 }
	s := c.state
	if s == nil || !s.corrected || s.wire.Predecessor == "" || len(bindings) > 100 || len(bindings) != len(s.wire.Evidence) {
		return bad()
	}
	if s.budget.Reserve(ctx, 2*uint64(len(s.raw))+4096*uint64(len(bindings))+8192) != nil {
		return bad()
	}
	owners := make(map[string]int, len(bindings))
	for i, r := range bindings {
		if r.Lead == "" || len(r.Lead) > 256 || len(r.InputDigest) != 71 || len(r.DescriptionDigest) != 71 || r.DescriptionBytes < 1 || r.DescriptionBytes > 8<<20 {
			return bad()
		}
		if _, dup := owners[r.InputDigest]; dup {
			return bad()
		}
		owners[r.InputDigest] = i
	}
	members := map[string]bool{}
	for _, g := range s.wire.Groups {
		for _, id := range g.Members {
			if members[id] {
				return bad()
			}
			members[id] = true
		}
	}
	with, without := c.MembershipCounts()
	if with != len(members) || with+without != len(bindings) {
		return bad()
	}
	// sealNativeV3 canonically encodes the corrected wire. Find its evidence
	// array structurally, not by a substring which can occur in decision text.
	dec := json.NewDecoder(bytes.NewReader(s.raw))
	t, e := dec.Token()
	if e != nil || t != json.Delim('{') {
		return bad()
	}
	for {
		key, e := dec.Token()
		if e != nil {
			return bad()
		}
		if key == "evidence" {
			break
		}
		var discard json.RawMessage
		if e = dec.Decode(&discard); e != nil {
			return bad()
		}
	}
	t, e = dec.Token()
	if e != nil || t != json.Delim('[') {
		return bad()
	}
	offset := int(dec.InputOffset())
	flags := make([]bool, len(bindings))
	for i, ev := range s.wire.Evidence {
		pos, ok := owners[ev.HandoffID]
		if !ok {
			return bad()
		}
		r := bindings[pos]
		if i > 0 {
			if offset >= len(s.raw) || s.raw[offset] != ',' {
				return bad()
			}
			offset++
		}
		if r.DescriptionBytes > len(s.raw)-offset {
			return bad()
		}
		end := offset + r.DescriptionBytes
		if s.budget.Reserve(ctx, 4*uint64(r.DescriptionBytes)+4096) != nil {
			return bad()
		}
		if NativeDigestV3(s.raw[offset:end]) != r.DescriptionDigest || len(ev.MixedTrace) == 0 || NativeDigestV3(ev.MixedTrace) != ev.Unit.ID || ev.OriginalInputID != ev.Unit.ID || ev.CheckpointID != ev.Unit.ID {
			return bad()
		}
		var attr struct{ LeadID string }
		if json.Unmarshal(ev.MixedTrace, &attr) != nil || attr.LeadID != r.Lead {
			return bad()
		}
		offset = end
		delete(owners, ev.HandoffID)
		flags[pos] = members[ev.ID]
		delete(members, ev.ID)
	}
	if offset >= len(s.raw) || s.raw[offset] != ']' || len(owners) != 0 || len(members) != 0 {
		return bad()
	}
	return flags, nil
}
