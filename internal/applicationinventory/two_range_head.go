package applicationinventory

import (
	"context"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

// An additional byte debit from the existing acquisition balance. The bounded
// subprotocol admits exactly one manifest and two ordinal operations; it does
// not change the enumeration, capture, task or provider packet ceilings.
type twoRangeHead struct {
	Stage            string
	Debit            uint64
	Deadline         int64
	Snapshot, Prefix publication.StoredObject
}

func (x twoRangeHead) valid() bool {
	if x.Debit < 4<<20 || x.Debit > 64<<20 || x.Deadline <= 0 {
		return false
	}
	switch x.Stage {
	case "FREEZING":
		return x.Snapshot == (publication.StoredObject{}) && x.Prefix == (publication.StoredObject{})
	case "NEXT_1", "SPENT_1":
		return x.Snapshot.Valid() && x.Snapshot.Bytes <= 128<<10 && x.Prefix.Valid() && x.Prefix.Bytes <= 16384
	}
	return false
}
func (s DurableStore) TwoRangeReady(ctx context.Context, run, expected string) bool {
	h, b, e := s.headContext(ctx, run)
	return e == nil && h.Status == "CLAIMED" && h.TwoRange != nil && h.TwoRange.Stage == "NEXT_1" && time.Now().UnixNano() < h.TwoRange.Deadline && cat.NativeDigestV3(b) == expected
}
