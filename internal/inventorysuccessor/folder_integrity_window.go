//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
)

// The persisted claim describes the complete schedule, not completed work.
type IntegrityWindowPlan struct{ Count, Peak uint64 }

func (p IntegrityWindowPlan) Valid(total uint64, claims int) bool {
	return claims > 0 && p.Count > 0 && p.Count <= uint64(claims) && p.Count >= (uint64(claims)+63)/64 && p.Peak > 0 && p.Peak <= scopejob.SegmentBytes && p.Peak <= total && p.Count >= (total-1)/p.Peak+1
}
func nextWindow(chain []segmentWitness, start int) (int, uint64) {
	i := start
	var n uint64
	for i < len(chain) && i-start < 64 {
		v := chain[i].length
		if v == 0 || v > scopejob.SegmentBytes {
			return start, 0
		}
		if v > scopejob.SegmentBytes-n {
			break
		}
		n += v
		i++
	}
	return i, n
}
func (x *FolderMembershipIndex) WindowPlan() (p IntegrityWindowPlan, ok bool) {
	if x == nil || x.failed || !x.done || x.policy != scopejob.InventoryReadbackFunding {
		return
	}
	var total uint64
	for i := 0; i < len(x.chain); {
		end, cost := nextWindow(x.chain, i)
		if cost == 0 || cost > x.total-total {
			return
		}
		total += cost
		p.Count++
		p.Peak = max(p.Peak, cost)
		i = end
	}
	return p, total == x.total && p.Valid(total, len(x.chain))
}

type readbackWindows struct{ count, peak, spent uint64 }

// The READY -> CLAIMED CAS retires the entire transfer, not just the first
// window. Neither this loop nor after() writes a resumable checkpoint. A
// failure returns no projection; no cursor or provider exists at this point.
func verifyReadbackWindows(ctx context.Context, child *publication.Root, chain []segmentWitness, total, reserve uint64, after func(uint64) error) (uint64, readbackWindows, error) {
	var w readbackWindows
	bad := ErrPrivateDiscoveryOperationV2
	if len(chain) == 0 || !scopejob.ReadbackReserveValid(scopejob.InventoryReadbackFunding, len(chain), reserve) || total == 0 || total > reserve {
		return 0, w, bad
	}
	var verified uint64
	observed := sha256.New()
	for i := 0; i < len(chain); {
		start := i
		end, cost := nextWindow(chain, start)
		i = end
		if ctx.Err() != nil || cost == 0 || cost > total-w.spent {
			return verified, w, bad
		}
		w.spent += cost
		w.count++
		w.peak = max(w.peak, cost)
		for k := start; k < i; k++ {
			v := chain[k]
			rev, e := publication.VerifyPrivateStreamRevision(ctx, child, fmt.Sprintf("segment-%08d.json", k), int64(v.length), fmt.Sprintf("sha256:%x", v.digest))
			if e != nil {
				return verified, w, e
			}
			observed.Write(rev[:])
			verified += v.length
		}
		if after != nil {
			if e := after(w.count); e != nil {
				return verified, w, e
			}
		}
	}
	if verified != total || w.spent != total {
		return verified, w, bad
	}
	audit := sha256.New()
	for i := range chain {
		rev, e := publication.PrivateFileRevision(ctx, child, fmt.Sprintf("segment-%08d.json", i))
		if e != nil {
			return verified, w, e
		}
		audit.Write(rev[:])
	}
	if !bytes.Equal(observed.Sum(nil), audit.Sum(nil)) || ctx.Err() != nil {
		return verified, w, bad
	}
	return verified, w, nil
}
