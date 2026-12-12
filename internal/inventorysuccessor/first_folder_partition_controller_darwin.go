package inventorysuccessor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"

	"net/url"
	"path/filepath"
	"runtime/trace"
	"slices"
)

// The receipt is derived from each committed observation and matched against
// both the verified full plan and its live operation. A prefix cannot issue it.
func (p FolderPartitionsV2) WithController(ctx context.Context, root *publication.Root, done []PartitionExecutionV2, bounds [14]uint64, fn func(DiscoveryProducer, DiscoveryCompletion, []string) error) error {
	if len(done) == 0 {
		return ErrDiscoveryProvenance
	}
	final := done[len(done)-1].operation
	var workspace string
	if final.state != nil {
		workspace = final.state.binding.Workspace
	}
	return p.projectController(ctx, done, workspace, func(record *completionRecord, coverage []string) error {
		if fn == nil {
			return ErrDiscoveryProvenance
		}
		err := withBoundFolderController(ctx, root, final, bounds, true, func(_ [14]uint64, _ string, producer DiscoveryProducer) error {
			if _, e := producer.TakeCompletion(final.CompletionEvidence()); e != nil {
				return e
			}
			return issueProjectedFolder(record, coverage, fn)
		})
		if err == nil {
			state := final.state
			state.mu.Lock()
			record.controllerHead, record.charge = state.controllerCompletion, state.controllerCharge
			state.mu.Unlock()
		}
		return err
	})
}

func issueProjectedFolder(record *completionRecord, coverage []string, fn func(DiscoveryProducer, DiscoveryCompletion, []string) error) error {
	slot := &producerSlot{expected: record}
	defer slot.spent.Store(true)
	return fn(DiscoveryProducer{slot}, DiscoveryCompletion{record}, coverage)
}

func (p FolderPartitionsV2) projectController(ctx context.Context, done []PartitionExecutionV2, workspace string, fn func(*completionRecord, []string) error) error {
	audited := p.auditRoot != ""
	if (audited && (len(done) != 1 || done[0].Ordinal != p.Count()-1)) || (!audited && len(done) != p.Count()) || len(done) == 0 || fn == nil {
		return ErrDiscoveryProvenance
	}
	account := pa.Coverage{Run: p.run, Plan: p.plan.Identity, Denominator: p.den}
	paths := map[string]string{}
	if !audited {
		for _, f := range p.plan.Files {
			paths[f.URI] = f.Path
		}
	}
	var coverage []string

	var captured []RangeCapture
	var observationBytes uint64
	var fold string
	var unresolved map[string]string
	if audited {
		account.Ranges = make([]pa.Range, p.Count())
		captured = make([]RangeCapture, p.Count())
		unresolved = map[string]string{}
	}
	for j := 0; j < p.Count(); j++ {
		i := j
		var d PartitionExecutionV2
		var w FinalRangeWitness
		fromWitness := false
		if audited {
			i = p.Count() - 1 - j
			if j == 0 {
				d = done[0]
			} else {
				var blob []byte
				var e error
				w, blob, e = p.readAuditWitness(ctx, i)
				if e != nil {
					return e
				}
				fold = FinalRangeFold(fold, blob)
				d = PartitionExecutionV2{Ordinal: i, observation: w.Observation, completion: w.Completion, captured: w.Captured}
				fromWitness = true
			}
		} else {
			d = done[i]
		}

		if d.Ordinal != i || d.observation == "" || d.completion == "" {
			return ErrDiscoveryProvenance
		}
		r, e := p.root.OpenPrivateChild(fmt.Sprintf("partition-%s-%06d", p.run, i), false)
		if e != nil {
			return e
		}
		limit := int64(1 << 20)
		if p.preparedExpiry != nil {
			limit = folderPriorObservationMax
			if fromWitness {
				if w.ObservationBytes == 0 || w.ObservationBytes > observationTotalMax+folderPriorObservationMax {
					r.Close()
					return ErrDiscoveryProvenance
				}
				limit = int64(w.ObservationBytes)
			}
		}
		objectLimit := limit
		if fromWitness {
			objectLimit = min(limit, folderPriorObservationMax)
		}
		stored, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, "observation.json", objectLimit)
		var raw []byte
		var aggregate uint64
		if e == nil {
			raw, aggregate, _, e = expandObservation(ctx, r, stored, d.observation, uint64(limit))
			if e == nil && fromWitness && p.preparedExpiry != nil && aggregate != w.ObservationBytes {
				e = ErrDiscoveryProvenance
			}
		}
		if e = errors.Join(e, r.Close()); e != nil {
			return e
		}
		var rec struct {
			Candidates                                 *pa.CandidateCoverage
			SelectionPartial                           bool
			Selections                                 []pa.Selection
			Schema, Run, Plan, Denominator, Completion string
			Ordinal                                    int
			Members                                    []censusacquisition.SourceFile
			DocumentSymbols                            []string
			UnavailableDefinitions                     []PartitionDefinitionGap
			Calls                                      []pa.Call
			ObservedQueries                            []pa.Query
		}
		if json.Unmarshal(raw, &rec) != nil || len(rec.DocumentSymbols) != len(rec.Members) || rec.Schema != "lsp-trace.partition-observation.v2" || rec.Run != p.run || rec.Ordinal != i || rec.Plan != p.plan.Identity || rec.Denominator != p.den || rec.Completion != d.completion || (!fromWitness && !slices.Equal(rec.Members, p.plan.Partitions[i-p.windowBase].Members)) {
			return ErrDiscoveryProvenance
		}
		observationBytes += aggregate
		part := pa.Range{Ordinal: i, Completion: rec.Completion, Selections: rec.Selections, SelectionPartial: rec.SelectionPartial, Calls: rec.Calls, ObservedQueries: rec.ObservedQueries}
		if rec.Candidates != nil {
			part.Candidates = rec.Candidates
			part.Observation = d.observation
		}
		for j, f := range rec.Members {
			eligible := p.eligible[f.URI]
			if fromWitness {
				eligible = w.Eligible&(1<<j) != 0
			}
			if eligible {
				account.EligibleSources++
			}
			account.PlanMembers++
			part.Members = append(part.Members, pa.Member{File: f.Path, EligibleSource: eligible, DocumentSymbols: rec.DocumentSymbols[j]})
		}
		for _, g := range rec.UnavailableDefinitions {
			file := paths[g.URI]
			if audited {
				file = g.URI
				unresolved[file] = "OUTSIDE_FROZEN_PLAN"
			} else if file == "" {
				file = "OUTSIDE_FROZEN_PLAN"
			}
			part.Unavailable = append(part.Unavailable, pa.Gap{Method: "textDocument/definition", File: file, Line: g.Position.Line, Character: g.Position.Character})
		}
		if d.captured.Ref.Valid() {
			if d.captured.Observation != d.observation {
				return ErrDiscoveryProvenance
			}
			if audited {
				captured[i] = d.captured
			} else {
				captured = append(captured, d.captured)
			}
		} else {
			return ErrDiscoveryProvenance
		}
		if audited {
			account.Ranges[i] = part
		} else {
			account.Ranges = append(account.Ranges, part)
		}
	}
	if audited {
		if fold != p.auditRoot || workspace == "" {
			return ErrDiscoveryProvenance
		}
		if len(unresolved) > 0 {
			for _, part := range account.Ranges {
				for _, m := range part.Members {
					uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(workspace, m.File))}).String()
					if _, ok := unresolved[uri]; ok {
						unresolved[uri] = m.File
					}
				}
			}
			for i := range account.Ranges {
				for j, g := range account.Ranges[i].Unavailable {
					account.Ranges[i].Unavailable[j].File = unresolved[g.File]
				}
			}
		}
		if trace.IsEnabled() {
			trace.Logf(ctx, "folder.final.semantic-coverage", "observations=%d bytes=%d members=%d", p.Count(), observationBytes, account.PlanMembers)
		}
	}
	coverage = append(coverage, "Semantic input unavailable where CALLS endpoints were not supplied together; no feature absence is inferred.")
	if len(captured) != p.Count() {
		return ErrDiscoveryProvenance
	}
	h := newPartitionDigest("complete-captured-folder-partitions.final-owner.v2/")
	for i, r := range captured {
		appendPartitionDigest(h, i, sealedPartitionRange{r.Observation, r.Ref, r.Members})
	}
	record := &completionRecord{observationBytes: observationBytes, captured: captured, coverage: &account, identity: finishPartitionDigest(h)}
	if p.preparedExpiry != nil {
		record.preparedExpiry = p.preparedExpiry
		record.identity = preparedCompletionID(p.run, p.plan.Identity, p.auditRoot, p.Count(), captured[len(captured)-1])
	}
	return fn(record, coverage)
}
