package inventorysuccessor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"slices"
)

// Only metadata needed by the EXISTING observation-to-coverage projection.
// No source list, source digests, observation payload or receipt chain is
// duplicated. The ordered window proof authenticates these transient inputs.
type FinalRangeWitness struct {
	ObservationBytes             uint64 `json:",omitempty"`
	Run                          string
	Ordinal                      int
	Eligible                     uint16
	Prefix, Page                 publication.StoredObject
	PrefixRevision, PageRevision [32]byte
	Observation, Completion      string
	Captured                     RangeCapture
}

func FinalRangeWitnessName(run string, i int) string {
	return fmt.Sprintf("folder-verified-%s-%06d", run, i)
}
func FinalRangeFold(prior string, raw []byte) string {
	return digest([]byte("verified-folder-order.v1/" + prior + "/" + digest(raw)))
}
func ReadFrozenAuditRow(ctx context.Context, r *publication.Root, s FrozenRangeSnapshot, x CapturedRangePrefix, prefix publication.StoredObject, rev [32]byte, pay ...func(uint64) error) (w FinalRangeWitness, caps uint64, err error) {
	bad := ErrDiscoveryProvenance
	i := x.Ordinal
	if !hashV2(x.Completion) || !hashV2(x.Observation) || !s.AuditV1 || i < 0 || i >= len(s.Pages)-1 || x.Observation != x.Captured.Observation {
		return w, 0, bad
	}
	return readAuditPage(ctx, r, s, x, prefix, rev, s.Pages[i], pay...)
}
func readAuditPage(ctx context.Context, r *publication.Root, s FrozenRangeSnapshot, x CapturedRangePrefix, prefix publication.StoredObject, rev [32]byte, ref publication.StoredObject, pay ...func(uint64) error) (w FinalRangeWitness, caps uint64, err error) {
	bad := ErrDiscoveryProvenance
	i := x.Ordinal
	if !ref.Valid() || ref.Bytes > folderRangePageMax {
		return w, 0, bad
	}
	var page frozenRangePage
	pr, e := publication.VisitVerifiedPage(ctx, r, "folder-frozen-page-"+ref.ID+".json", int64(ref.Bytes), "sha256:"+ref.ID, func(b []byte) error { return json.Unmarshal(b, &page) })
	if e != nil || page.Ordinal != i || len(page.Members) == 0 || len(page.Members) > 16 {
		return w, 0, bad
	}
	child, e := r.OpenPrivateChild(fmt.Sprintf("partition-%s-%06d", s.Run, i), false)
	if e != nil {
		return w, 0, e
	}
	stored, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, child, "observation.json", folderPriorObservationMax)
	var raw []byte
	var aggregate uint64
	var paged bool
	if e == nil {
		allowance := uint64(folderPriorObservationMax)
		if len(pay) >= 1 && pay[0] != nil {
			allowance, e = admitPreparedObservation(stored, x.Observation, pay[0])
			if e == nil {
				raw, aggregate, paged, e = expandAuthenticatedObservation(ctx, child, stored, allowance)
			}
		} else {
			raw, aggregate, paged, e = expandObservation(ctx, child, stored, x.Observation, allowance)
		}
	}
	if e == nil {
		var header struct {
			Documents *sessionruntime.FrozenDocumentManifest
		}
		e = json.Unmarshal(raw, &header)
		if e == nil && s.AuditV1 && (header.Documents != nil) != (x.Captured.DocumentReadWork != 0) {
			e = bad
		}
		if e == nil && header.Documents != nil {
			if len(pay) < 1 || pay[0] == nil {
				e = ErrDiscoveryProvenance
			} else {
				if s.AuditV1 && (x.Captured.DocumentReadWork == 0 || x.Captured.DocumentReadWork != header.Documents.ReadWork) {
					return w, 0, errors.Join(bad, child.Close())
				}
				if !s.AuditV1 {
					e = header.Documents.Verify(ctx, child, pay[0])
				} else {
					left := x.Captured.DocumentReadWork
					if len(pay) != 2 || pay[1] == nil {
						return w, 0, errors.Join(bad, child.Close())
					}
					e = pay[1](left)
					if e == nil {
						e = header.Documents.Verify(ctx, child, func(n uint64) error {
							if _, ok := PreparedPageCharge(n); !ok || n > left {
								return bad
							}
							left -= n
							return ctx.Err()
						})
						if e == nil && left != 0 {
							e = bad
						}
					}
				}
			}
		}
	}
	if e = errors.Join(e, child.Close()); e != nil {
		return w, 0, e
	}
	var o struct {
		Traversal                                  *partitionTraversalUsage
		Candidates                                 *pa.CandidateCoverage
		Schema, Run, Plan, Denominator, Completion string
		Ordinal                                    int
		Members                                    []censusacquisition.SourceFile
		DocumentSymbols                            []string
	}
	if json.Unmarshal(raw, &o) != nil || o.Schema != "lsp-trace.partition-observation.v2" || o.Run != s.Run || o.Plan != s.Plan.Identity || o.Denominator != s.Den || o.Completion != x.Completion || o.Ordinal != i || len(o.Members) != len(page.Members) || len(o.DocumentSymbols) != len(o.Members) {
		return w, 0, bad
	}
	var traffic struct {
		TraversalMode string
		LastTraversal partitionTraversalUsage
	}
	if len(x.Cursor) > 0 && json.Unmarshal(x.Cursor, &traffic) != nil {
		return w, 0, bad
	}
	if o.Traversal != nil || traffic.TraversalMode != "" {
		if o.Traversal == nil || traffic.TraversalMode != partitionTraversalMode || o.Traversal.Mode != traffic.TraversalMode || !hashV2(o.Traversal.Grant) || traffic.LastTraversal != *o.Traversal {
			return w, 0, bad
		}
	}
	if !validateFrozenCandidateRows(o.Candidates, page, paged) {
		return w, 0, bad
	}
	w = FinalRangeWitness{Run: s.Run, Ordinal: i, Prefix: prefix, Page: ref, PrefixRevision: rev, PageRevision: pr, Observation: x.Observation, Completion: x.Completion, Captured: x.Captured}
	if !s.AuditV1 {
		w.ObservationBytes = aggregate
	}
	for j, m := range page.Members {
		if m.File != o.Members[j] || m.Digest == ([32]byte{}) || m.Size == 0 {
			return w, 0, bad
		}
		caps += 4 * (1 + uint64(m.Size))
		if m.Eligible {
			w.Eligible |= 1 << j
		}
	}
	return w, caps, nil
}
func validFrozenCandidates(c *pa.CandidateCoverage, page frozenRangePage) bool {
	return validateFrozenCandidateRows(c, page, false)
}

func validateFrozenCandidateRows(c *pa.CandidateCoverage, page frozenRangePage, paged bool) bool {
	if c == nil {
		return !paged
	}
	if !paged && len(c.Rows) > sessionruntime.MaxFolderCandidateRows {
		return false
	}
	for i, r := range c.Rows {
		if r.Evidence != "" || r.Ordinal < 0 || i > 0 && c.Rows[i-1].Ordinal >= r.Ordinal || r.FileOrdinal < 0 || r.FileOrdinal >= len(page.Members) {
			return false
		}
		m := page.Members[r.FileOrdinal]
		if r.Path != m.File.Path || r.URI != m.File.URI || r.SourceDigest == ([32]byte{}) || r.SourceDigest != m.Digest {
			return false
		}
	}
	return true
}
func (p FolderPartitionsV2) readAuditWitness(ctx context.Context, i int) (w FinalRangeWitness, b []byte, e error) {
	bad := ErrDiscoveryProvenance
	b, e = publication.ReadVerifiedBoundFileCheckedContext(ctx, p.root, FinalRangeWitnessName(p.run, i), 2048)
	if e != nil || json.Unmarshal(b, &w) != nil || w.Ordinal != i || w.Run != p.run || !w.Prefix.Valid() || !w.Page.Valid() || !w.Captured.Ref.Valid() || w.Captured.Observation != w.Observation {
		return w, nil, bad
	}
	enc, _ := json.Marshal(w)
	if !slices.Equal(enc, b) {
		return w, nil, bad
	}
	for _, v := range []struct {
		name string
		rev  [32]byte
	}{{"folder-prefix-" + w.Prefix.ID + ".json", w.PrefixRevision}, {"folder-frozen-page-" + w.Page.ID + ".json", w.PageRevision}} {
		got, e := publication.PrivateFileRevision(ctx, p.root, v.name)
		if e != nil || got != v.rev {
			return w, nil, bad
		}
	}
	return w, b, nil
}
