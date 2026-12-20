package inventorysuccessor

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
	"time"
)

type PreparedIndex struct {
	Plan                  StagedNativePlan
	Cursor                NativePrepCursor
	Stage                 string
	Deadline              int64
	InitialClaimDeadline  int64
	PreparedDirectCleanup bool
	OperationOnly         bool
	OperationWindow       time.Duration
}
type PreparedMember struct {
	Ordinal  uint64 `json:",omitempty"`
	File     censusacquisition.SourceFile
	Size     uint32
	Eligible bool
	Digest   [32]byte
}

// Read-only lookup, not acquisition permission. The caller supplies the paid
// byte allowance. Charge every content-addressed read before opening it. Only
// intersecting subtrees are opened. Empty subtrees are never visited.
func LookupPreparedOrdinal(ctx context.Context, read func(publication.StoredObject) ([]byte, error), run string, x *PreparedIndex, ordinal, allow uint64) ([]PreparedMember, uint64, error) {
	bad := ErrDiscoveryProvenance
	if read == nil || x == nil || x.Stage != "PREPARED" || x.Plan.PrepPageBound <= 0 || x.Cursor.Ranges != x.Plan.Ranges || ordinal >= x.Plan.Ranges {
		return nil, 0, bad
	}
	var out []PreparedMember
	var spent, visits uint64
	var walk func([]PrepPeak, uint64) error
	walk = func(ps []PrepPeak, total uint64) error {
		if len(ps) > 41 || total > 1<<40 {
			return bad
		}
		for _, v := range ps {
			if v.Pages == 0 || v.Pages > total || v.Pages&(v.Pages-1) != 0 || v.End > x.Plan.Ranges || v.First > v.End {
				return bad
			}
			total -= v.Pages
			if ordinal < v.First || ordinal >= v.End {
				continue
			}
			if !v.Ref.Valid() || v.Ref.Bytes > x.Plan.PrepPageBound || ctx.Err() != nil {
				return bad
			}
			q := 2*uint64(v.Ref.Bytes+1) + 512
			if q > allow-spent || visits >= 16*41 {
				return bad
			}
			spent += q
			visits++
			b, e := read(v.Ref)
			var p struct {
				Run, Plan string
				Children  []PrepPeak
				Members   []PreparedMember
			}
			if e != nil || json.Unmarshal(b, &p) != nil || p.Run != run || p.Plan != x.Plan.Identity || len(p.Members) > 128 {
				return bad
			}
			if e = walk(p.Children, v.Pages-1); e != nil {
				return e
			}
			for _, m := range p.Members {
				if m.Ordinal == ordinal {
					if len(out) >= 16 || len(out) > 0 && out[len(out)-1].File.Path >= m.File.Path {
						return bad
					}
					out = append(out, m)
				}
			}
		}
		if total != 0 {
			return bad
		}
		return nil
	}
	if e := walk(x.Cursor.Peaks, x.Cursor.Pages); e != nil || len(out) == 0 || ctx.Err() != nil {
		return nil, spent, bad
	}
	return out, spent, nil
}
