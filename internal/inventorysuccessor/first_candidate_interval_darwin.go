package inventorysuccessor

import (
	"context"
	pa "lsp-trace/internal/partitionaccounting"
	"time"
)

// Only the stack executing inside the spent range proof creates this callback.
// Its durable projection is an interval receipt, never authority to restart.
type firstIntervalKey struct{}
type firstInterval struct {
	Head, URI, Set  string
	Count, End      int
	deadline        time.Time
	successor, used bool
}

func CandidateContinuationRequired(ctx context.Context) bool {
	p, _ := ctx.Value(firstIntervalKey{}).(*firstInterval)
	return p != nil && p.successor
}
func FirstCandidateInterval(ctx context.Context) (string, func(context.Context, string, int) (int, int, error)) {
	p, _ := ctx.Value(firstIntervalKey{}).(*firstInterval)
	if p == nil {
		return "", nil
	}
	return p.URI, p.claim
}
func (p *firstInterval) claim(ctx context.Context, set string, count int) (int, int, error) {
	if p.successor {
		if ctx.Err() != nil || !time.Now().Before(p.deadline) || p.used || set != p.Set || count != p.Count {
			return 0, 0, ErrDiscoveryProvenance
		}
		p.used = true
		return p.End, min(p.Count, p.End+16), nil
	}
	if ctx.Err() != nil || !time.Now().Before(p.deadline) || p.Set != "" || !hashV2(set) || count <= 16 {
		return 0, 0, ErrDiscoveryProvenance
	}
	p.Set, p.Count, p.End = set, count, 16
	return 0, p.End, nil
}
func (p *firstInterval) checked(c *pa.CandidateCoverage) bool {
	if c == nil || p.Set == "" || len(c.Rows) != p.Count {
		return false
	}
	for i, r := range c.Rows {
		if r.URI != p.URI {
			return false
		}
		if i < p.End {
			if r.Outcome != "CONFIRMED" && !(r.Outcome == "QUERIED_NOT_CONFIRMED" && r.Reason == "NO_ITEM") {
				return false
			}
		} else if r.Outcome != "NOT_QUERIED" || r.Reason != "CANDIDATE_LIMIT" {
			return false
		}
	}
	return true
}
