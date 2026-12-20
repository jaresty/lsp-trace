//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"time"
)

// Checks cancellation between bounded in-memory original-copy chunks. This
// makes no claim to preempt an underlying OS syscall.
type rangeOriginalContextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r rangeOriginalContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > 32<<10 {
		p = p[:32<<10]
	}
	n, err := r.source.Read(p)
	if err == nil {
		err = r.ctx.Err()
	}
	return n, err
}

type rangeCompactBinding struct {
	Request, Supply string
	Observation     [32]byte
	Original        publication.StoredObject
}
type rangeQueryOriginal struct {
	Query    sessionruntime.PrivateDiscoveryGroupingQuery
	Wire     int64
	Original publication.StoredObject
}
type rangeOriginalSeal struct {
	Schema, Run, Plan, Observation, Membership string
	Ordinal                                    int
	Deadline, OwnerDeadline                    int64
	Session                                    sessionruntime.SessionLeaseRequest
	Result                                     publication.StoredObject
	Compact                                    []rangeCompactBinding
	Queries                                    []rangeQueryOriginal
}

// A seal records observed inputs only. It is not a range claim or capture.
func (c *FolderRangeCapture) storeRangeOriginals(ctx context.Context, ordinal int, run, plan, obs, members string, deadline time.Time, owner sessionruntime.PrivateDiscoveryOwnedMethods) (publication.StoredObject, error) {
	var zero publication.StoredObject
	s := rangeOriginalSeal{Schema: "lsp-trace.range-originals.v1", Run: run, Plan: plan, Observation: obs, Membership: members, Ordinal: ordinal, Deadline: rangeTimeMetadata(c.Deadline), OwnerDeadline: rangeTimeMetadata(deadline), Session: owner.GroupingSession()}
	if ctx.Err() != nil || s.Session.SessionID == "" || s.Session.Generation == 0 || members == "" {
		return zero, ErrDurableInventory
	}
	put := func(prefix string, raw []byte) (publication.StoredObject, error) {
		if e := ctx.Err(); e != nil {
			return zero, e
		}
		n := uint64(len(raw))
		if e := c.checkTransferBytes(ordinal, n); e != nil {
			return zero, e
		}
		c.used += n
		ref, e := publication.StoreObjectContext(ctx, c.Root, prefix, raw)
		if e != nil {
			return zero, e
		}
		if e = ctx.Err(); e != nil {
			return zero, e
		}
		return ref, nil
	}
	result, e := programc.TakeValidatedFolderMixed(owner, func(req, supply string, digest [32]byte, r *bytes.Reader) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if e := c.checkTransferBytes(ordinal, uint64(r.Len())); e != nil {
			return e
		}
		raw, e := io.ReadAll(rangeOriginalContextReader{ctx, r})
		if e != nil {
			return e
		}
		ref, e := put("folder-original-", raw)
		if e == nil {
			s.Compact = append(s.Compact, rangeCompactBinding{req, supply, digest, ref})
		}
		return e
	})
	if e != nil {
		return zero, e
	}
	raw, e := json.Marshal(result)
	if e != nil {
		return zero, e
	}
	s.Result, e = put("folder-result-", raw)
	if e != nil {
		return zero, e
	}
	count := owner.GroupingQueryCount()
	for i := 0; i < count; i++ {
		if e := ctx.Err(); e != nil {
			return zero, e
		}
		q, ok := owner.GroupingQuery(i)
		if !ok {
			return zero, ErrDurableInventory
		}
		v := rangeQueryOriginal{Query: q}
		if q.Method == "textDocument/documentSymbol" {
			e = owner.ConsumeRetainedMethodV1(ctx, i, func(raw []byte, p sessionruntime.OwnedMethodPair) error {
				if p.Source == nil || p.Source.URI != q.URI || p.Method != q.Method || p.Key.ID == 0 || p.Key.Generation != s.Session.Generation {
					return ErrDurableInventory
				}
				v.Wire = int64(p.Key.ID)
				var err error
				v.Original, err = put("folder-original-", raw)
				return err
			})
			if e != nil {
				return zero, e
			}
		}
		s.Queries = append(s.Queries, v)
	}
	raw, e = json.Marshal(s)
	if e != nil {
		return zero, e
	}
	return put("folder-original-seal-", raw)
}
