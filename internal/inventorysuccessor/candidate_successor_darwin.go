package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/lsp"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"time"
)

type CandidateBoundary struct {
	Eligible uint16 `json:",omitempty"`
	Join     bool   `json:",omitempty"`
	Cursor   string
	Deadline int64
	Frozen   [16][32]byte
	Caps     [16]uint32
}

type candidateSuffixReceipt struct {
	Grant, Predecessor, Order string
	Start                     int
	Rows                      []pa.Candidate
	Original                  *publication.StoredObject              `json:",omitempty"`
	Originals                 []publication.StoredObject             `json:",omitempty"`
	Remaining                 *sessionruntime.PrivateDiscoveryLimits `json:",omitempty"`
	Previous                  string                                 `json:",omitempty"`
}

// CandidateBatchHandoff is issued only after the checked cursor CAS.
type CandidateBatchHandoff struct{ run, outer, checked string }

func (p CandidateBatchHandoff) Bound(run string) (string, string, bool) {
	return p.outer, p.checked, p.run != "" && p.run == run
}

type CandidateRefusal string

func (e CandidateRefusal) Error() string { return string(e) }

// Bound the repeated identity serialization to the precharged control slice,
// including JSON escaping and the two fixed source arrays.
func candidateIdentityFits(c sessionruntime.PrivateDiscoveryConstruction) bool {
	n := 8192
	take := func(v string) bool {
		if len(v) > (65536-n)/6 {
			return false
		}
		n += 6*len(v) + 32
		return n <= 65536
	}
	for _, v := range []string{c.Start.Profile.Workspace().String(), c.Start.Profile.SessionKey().String(), c.Start.LanguageID, c.Start.BootstrapAlias, c.Start.Process.Path, c.Start.Process.Dir} {
		if !take(v) {
			return false
		}
	}
	for _, list := range [][]string{c.Start.Process.Args, c.Start.Process.Env, c.Start.RelationProviders} {
		for _, v := range list {
			if !take(v) {
				return false
			}
		}
	}
	for _, m := range c.Members {
		if !take(m.Path) || !take(m.URI) || !take(m.LanguageID) {
			return false
		}
	}
	return true
}
func (e *CommittedCursorTransferError) CandidateBoundary() CandidateBoundary { return e.candidate }
func ExecuteCandidateSuccessor(ctx context.Context, r *publication.Root, run string, b CandidateBoundary, proof publication.BoundFileCommit, makeC func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, capture func(context.Context, RangeCapture, string) error, stage func(context.Context, RangeCapture, sessionruntime.PrivateDiscoveryOwnedMethods, []pa.Candidate, int) ([]publication.StoredObject, error), advance func(context.Context, CandidateBatchHandoff) error, finish func(context.Context, CandidateSealOwner) error) error {
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, b.Deadline))
	defer cancel()
	root, k, old, newRaw, e := proof.Take(ctx)
	if e != nil || root != r || k != "inventory-run-"+run+".json" {
		return ErrDiscoveryProvenance
	}
	var a, z struct {
		RunID, Phase, Status string
		Candidate            struct {
			CandidateBoundary
			Spent bool
		}
	}
	var before, after struct {
		Digest  string
		Content json.RawMessage
	}
	if json.Unmarshal(old, &before) != nil || json.Unmarshal(newRaw, &after) != nil || digest(before.Content) != before.Digest || digest(after.Content) != after.Digest {
		return errors.New("candidate outer envelope mismatch")
	}
	if json.Unmarshal(before.Content, &a) != nil || json.Unmarshal(after.Content, &z) != nil || a.RunID != run || a.Phase != "FirstFolderPartitionsV2" || a.Status != "CLAIMED" || a.Candidate.CandidateBoundary != b || a.Candidate.Spent {
		return ErrDiscoveryProvenance
	}
	a.Candidate.Spent = true
	if a != z {
		return ErrDiscoveryProvenance
	}
	key := "inventory-folder-cursor-v2-" + run + ".json"
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, key, 8192)
	var s folderCursorState
	if e != nil || digest(raw) != b.Cursor || json.Unmarshal(raw, &s) != nil || (s.Phase != "CANDIDATE_HELD" && s.Phase != "CANDIDATE_BATCH_CHECKED") || s.Run != run || s.Limit != 1 || s.Next != 0 || s.Spent != 1 || s.Charged != s.Ceiling || s.Ceiling != NewInventoryNativeProfileV1().Allocation {
		return errors.New("candidate checkpoint mismatch")
	}
	h := s.CandidateHold
	prior := s
	prior.CandidateOffset = 0
	prior.CandidateReceipt = ""
	prior.CandidateReceiptBytes = 0
	prior.Phase = "CLAIMED"
	prior.CandidateHold = candidateRangeHold{}
	prev, _ := json.Marshal(prior)
	if h.AdmittedHead != digest(prev) || h.Deadline != b.Deadline || h.CheckedEnd != 16 || h.Count <= 16 || h.Count > sessionruntime.MaxFolderCandidateRows || !hashV2(h.Order) {
		return errors.New("candidate prefix mismatch")
	}
	child, e := r.OpenPrivateChild("partition-"+run+"-000000", false)
	if e != nil {
		return e
	}
	defer child.Close()
	attempt := hashLabelV2(fmt.Sprintf("partition.v2/%s/%s/0", run, s.Plan))
	j := jobV2{StableID: hashLabelV2("local-folder-acquisition.v1/" + attempt)}
	read := func(k string, n int64, id string) ([]byte, error) {
		v, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, child, k, n)
		if e != nil || digest(v) != id {
			return nil, ErrDiscoveryProvenance
		}
		return v, nil
	}
	graw, e := read(initialSelectorV2(j), 32768, h.Grant)
	var g partitionOriginalGrant
	if e != nil || !verifyPartitionGrant(graw) || json.Unmarshal(graw, &g) != nil || g.RuntimeShares == nil || g.Binding.PlanIdentity != hashLabelV2(s.Plan) || g.Binding.DenominatorDigest != s.Denominator || g.Attempt != attempt || g.Binding.Deadline.UnixNano() != h.Deadline {
		return errors.New("candidate grant mismatch")
	}
	sel, e := read(currentSelectorV2(j), 4096, h.Completion)
	var terminal partitionSelected
	if e != nil || json.Unmarshal(sel, &terminal) != nil || terminal.Grant != h.Grant || terminal.Disposition != "OBSERVED" {
		return errors.New("candidate terminal mismatch")
	}
	obs, e := read("observation.json", folderPriorObservationMax, h.Observation)
	var o struct {
		Run, Plan, Completion string
		Members               []censusacquisition.SourceFile
		Candidates            *pa.CandidateCoverage
	}
	if e != nil || json.Unmarshal(obs, &o) != nil || o.Run != run || o.Plan != s.Plan || o.Completion != h.Completion || !singleCandidateSource(o.Members) || len(o.Members) > 16 {
		return errors.New("candidate observation mismatch")
	}
	var members []sessionruntime.PrivateDiscoveryMember
	var uri string
	for _, f := range o.Members {
		members = append(members, sessionruntime.PrivateDiscoveryMember{Path: f.Path, URI: f.URI, LanguageID: f.LanguageID})
		if f.Path != "go.mod" {
			uri = f.URI
		}
	}
	interval := firstInterval{URI: uri, Set: h.Order, Count: h.Count, End: h.CheckedEnd, deadline: g.Binding.Deadline}
	if !interval.checked(o.Candidates) || h.Capture.Observation != h.Observation {
		return ErrDiscoveryProvenance
	}
	if e = capture(ctx, h.Capture, s.Plan); e != nil {
		return fmt.Errorf("candidate original capture: %w", e)
	}
	var previous candidateSuffixReceipt
	start := h.CheckedEnd
	limits := g.RuntimeShares.Successor
	if s.Phase == "CANDIDATE_BATCH_CHECKED" {
		ref := publication.StoredObject{ID: s.CandidateReceipt, Bytes: s.CandidateReceiptBytes}
		if !ref.Valid() || ref.Bytes > folderPriorObservationMax {
			return ErrDiscoveryProvenance
		}
		data, e := publication.ReadObject(r, "candidate-suffix-", ref)
		if e != nil || json.Unmarshal(data, &previous) != nil || previous.Remaining == nil || previous.Grant != h.Grant || previous.Order != h.Order || previous.Start != h.CheckedEnd || s.CandidateOffset >= uint64(h.Count) || s.CandidateOffset != uint64(previous.Start+len(previous.Rows)) || len(previous.Rows)%16 != 0 || len(previous.Rows) == 0 {
			return ErrDiscoveryProvenance
		}
		start = int(s.CandidateOffset)
		interval.End = start
		if g.Schema != "lsp-trace.partition-range-grant.v3" {
			return ErrDiscoveryProvenance
		}
		for n := 0; n < len(previous.Rows); n += 16 {
			limits = partitionCandidateRuntime(limits, 2).Successor
		}
		if limits != *previous.Remaining {
			return ErrDiscoveryProvenance
		}
		if !limits.Valid() {
			return ErrDiscoveryProvenance
		}
	}
	c, e := makeC(0, members)
	if e != nil {
		return e
	}
	c.CapturePartitionCalls = true
	c.FrozenReadCaps = b.Caps
	c.FrozenDigests = b.Frozen
	// Execute matches the complete construction to the original member and runtime
	// fingerprints before startup. Do not compute (and charge for) a second copy.
	if !candidateIdentityFits(c) || !c.Deadline.Equal(g.Binding.Deadline) || c.Limits != g.Binding.Limits {
		return errors.New("candidate runtime identity mismatch")
	}
	s.Phase = "CANDIDATE_SUCCESSOR_SPENT"
	spent, _ := json.Marshal(s)
	// The live monotonic anchor belongs to B's own debit. Its absolute expiry
	// is still A's original persisted deadline; this cannot buy additional time.
	anchor := time.Now()
	claim, e := publication.CommitBoundFile(ctx, r, key, raw, spent)
	if e != nil {
		return e
	}
	_, _, _, v, e := claim.Take(ctx)
	if e != nil || !bytes.Equal(v, spent) {
		return ErrDiscoveryProvenance
	}
	// A no-replace witness also strands a previously consumed grant if stale
	// selected-head bytes are restored. Never remove it or reuse its grant key.
	markerName := "candidate-successor-spent.json"
	if start != h.CheckedEnd {
		markerName = fmt.Sprintf("candidate-successor-%d-spent.json", start)
	}
	marker, err := publication.PublishBoundFile(child, markerName, []byte(b.Cursor), func(v []byte) error {
		if !bytes.Equal(v, []byte(b.Cursor)) {
			return ErrDiscoveryProvenance
		}
		return ctx.Err()
	})
	if err != nil || marker == nil || !marker.NamespaceAtomic || marker.VerificationStatus != "VERIFIED" || marker.DirectorySyncStatus != publication.DirectorySyncComplete || marker.CloseStatus != publication.CloseComplete {
		return ErrDiscoveryProvenance
	}
	interval.successor = true
	ctx = context.WithValue(ctx, firstIntervalKey{}, &interval)
	c.Limits = limits
	end := min(h.Count, start+16)
	var remaining *sessionruntime.PrivateDiscoveryLimits
	if end < h.Count {
		if g.Schema != "lsp-trace.partition-range-grant.v3" {
			return CandidateRefusal("legacy grant has no repeated batch authority")
		}
		shares := partitionCandidateRuntime(c.Limits, 2)
		if !shares.First.Valid() || !shares.Successor.Valid() {
			return ErrDiscoveryProvenance
		}
		c.Limits = shares.First
		remaining = &shares.Successor
	}
	// Only this CAS winner can construct the operation. Its terminal record is
	// the range cursor, not another grant or a second PENDING journal.
	binding := g.Binding
	binding.Limits = c.Limits
	op := PrivateDiscoveryOperationV2{&privateDiscoveryOperationV2{binding: binding, diagnosticAnchor: anchor}}
	if err := op.Execute(ctx, c, discover(o.Members, func(string, lsp.Position) error { return nil })); err != nil {
		return CandidateRefusal("candidate runtime refused")
	}
	rows, _, ok := op.state.observation.Candidates.Read()
	if !ok || !interval.used || len(rows) != h.Count {
		return CandidateRefusal("candidate suffix observation incomplete")
	}
	for i := start; i < end; i++ {
		v := rows[i]
		prior := o.Candidates.Rows[i]
		if v.SourceDigest != prior.SourceDigest || v.URI != prior.URI || v.Selection != prior.Selection || !(v.Outcome == "QUERIED_NOT_CONFIRMED" && v.Reason == "NO_ITEM" || v.Outcome == "CONFIRMED") {
			return CandidateRefusal("candidate suffix not checked")
		}
	}
	var original *publication.StoredObject
	var originals []publication.StoredObject
	var confirmed []pa.Candidate
	if b.Join {
		for _, row := range rows[start:end] {
			if row.Outcome != "CONFIRMED" {
				continue
			}
			confirmed = append(confirmed, row)
		}
		if len(confirmed) > 0 {
			if stage == nil {
				return ErrDiscoveryProvenance
			}
			priorBytes := 0
			priorRefs := previous.Originals
			if previous.Original != nil {
				priorRefs = []publication.StoredObject{*previous.Original}
			}
			for _, ref := range priorRefs {
				if !ref.Valid() || ref.Bytes > 1<<20-priorBytes {
					return ErrDiscoveryProvenance
				}
				priorBytes += ref.Bytes
			}
			refs, e := stage(ctx, h.Capture, op.state.observation.OwnedMethods, confirmed, priorBytes)
			if e != nil {
				return fmt.Errorf("successor originals: %w", e)
			}
			if len(refs) != len(confirmed) {
				return ErrDiscoveryProvenance
			}
			if len(refs) == 1 {
				original = &refs[0]
			} else {
				originals = refs
			}
		}
	}
	allRows := append(previous.Rows, rows[start:end]...)
	if previous.Original != nil {
		previous.Originals = append(previous.Originals, *previous.Original)
	}
	if len(previous.Originals) > 0 {
		if original != nil {
			originals = append(originals, *original)
			original = nil
		}
		originals = append(previous.Originals, originals...)
	}
	receipt, err := json.Marshal(candidateSuffixReceipt{Grant: h.Grant, Predecessor: b.Cursor, Order: h.Order, Start: h.CheckedEnd, Rows: allRows, Original: original, Originals: originals, Remaining: remaining, Previous: s.CandidateReceipt})
	if err != nil || len(receipt) > folderPriorObservationMax {
		return ErrDiscoveryProvenance
	}
	ref, err := publication.StoreObject(r, "candidate-suffix-", receipt)
	if err != nil {
		return err
	}
	s.Phase = "CANDIDATE_SUFFIX_CHECKED"
	if remaining != nil {
		s.Phase = "CANDIDATE_BATCH_CHECKED"
	}
	s.CandidateOffset = uint64(end)
	s.CandidateReceipt, s.CandidateReceiptBytes = ref.ID, ref.Bytes
	checked, _ := json.Marshal(s)
	checkpoint, err := publication.CommitBoundFile(ctx, r, key, spent, checked)
	if err != nil || !b.Join {
		return err
	}
	if remaining != nil {
		_, _, _, verified, e := checkpoint.Take(ctx)
		if e != nil || !bytes.Equal(verified, checked) || advance == nil {
			return ErrDiscoveryProvenance
		}
		return advance(ctx, CandidateBatchHandoff{run, digest(newRaw), digest(verified)})
	}
	if finish == nil {
		return ErrDiscoveryProvenance
	}
	_, _, _, verified, err := checkpoint.Take(ctx)
	if err != nil || !bytes.Equal(verified, checked) {
		return ErrDiscoveryProvenance
	}
	op.state.owner = &PrivateDiscoveryOwnerV2{k: &kernelV2{root: child}}
	op.state.attempt = attempt
	op.state.completed = true
	op.state.partitionReceipt = h.Observation
	op.state.completion = &completionRecord{identity: digest(verified)}
	return finish(ctx, CandidateSealOwner{op: op, outer: digest(newRaw), checked: digest(verified), run: run, root: r, bound: b, cap: h.Capture, suffix: ref})
}
