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

// The receipt is derived from each committed observation and matched against
// both the verified full plan and its live operation. A prefix cannot issue it.
func (p FolderPartitionsV2) WithController(ctx context.Context, root *publication.Root, done []PartitionExecutionV2, bounds [14]uint64, fn func(DiscoveryProducer, DiscoveryCompletion, []string) error) error {
	if len(done) != p.Count() || len(done) < 2 || fn == nil {
		return ErrDiscoveryProvenance
	}
	account := pa.Coverage{Run: p.run, Plan: p.plan.Identity, Denominator: p.den}
	paths := map[string]string{}
	for _, f := range p.plan.Files {
		paths[f.URI] = f.Path
	}
	var coverage []string
	var digests []string
	var mixed []sessionruntime.PrivateDiscoveryOwnedMethods
	for i, d := range done {
		op := d.Operation
		if d.Ordinal != i || op.state == nil || op.CompletionEvidence().record == nil {
			return ErrDiscoveryProvenance
		}
		r, e := p.root.OpenPrivateChild(fmt.Sprintf("partition-%s-%06d", p.run, i), false)
		if e != nil {
			return e
		}
		raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, "observation.json", 1<<20)
		if e = errors.Join(e, r.Close()); e != nil {
			return e
		}
		var rec struct {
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
		if hashLabelV2(string(raw)) != op.state.partitionReceipt || json.Unmarshal(raw, &rec) != nil || len(rec.DocumentSymbols) != len(rec.Members) || rec.Schema != "lsp-trace.partition-observation.v2" || rec.Run != p.run || rec.Ordinal != i || rec.Plan != p.plan.Identity || rec.Denominator != p.den || rec.Completion != op.CompletionEvidence().record.identity || !slices.Equal(rec.Members, p.plan.Partitions[i].Members) {
			return ErrDiscoveryProvenance
		}
		digests = append(digests, hashLabelV2(string(raw)))
		part := pa.Range{Ordinal: i, Completion: rec.Completion, Selections: rec.Selections, SelectionPartial: rec.SelectionPartial, Calls: rec.Calls, ObservedQueries: rec.ObservedQueries}
		for j, f := range rec.Members {
			eligible := p.eligible[f.URI]
			if eligible {
				account.EligibleSources++
			}
			account.PlanMembers++
			part.Members = append(part.Members, pa.Member{File: f.Path, EligibleSource: eligible, DocumentSymbols: rec.DocumentSymbols[j]})
		}
		for _, g := range rec.UnavailableDefinitions {
			file := paths[g.URI]
			if file == "" {
				file = "OUTSIDE_FROZEN_PLAN"
			}
			part.Unavailable = append(part.Unavailable, pa.Gap{Method: "textDocument/definition", File: file, Line: g.Position.Line, Character: g.Position.Character})
		}
		mixed = append(mixed, op.OwnedMethods())
		account.Ranges = append(account.Ranges, part)
	}
	coverage = append(coverage, "Semantic input unavailable where CALLS endpoints were not supplied together; no feature absence is inferred.")
	raw, _ := json.Marshal(digests)
	record := &completionRecord{coverage: &account, identity: hashLabelV2("complete-folder-partitions.v2/" + string(raw))}
	err := withBoundFolderController(ctx, root, done[0].Operation, bounds, true, func(_ [14]uint64, _ string, first DiscoveryProducer) error {
		if _, e := first.TakeCompletion(done[0].Operation.CompletionEvidence()); e != nil {
			return e
		}
		slot := &producerSlot{expected: record, mixed: mixed}
		defer slot.spent.Store(true)
		return fn(DiscoveryProducer{slot}, DiscoveryCompletion{record}, coverage)
	})
	if err == nil {
		state := done[0].Operation.state
		state.mu.Lock()
		record.controllerHead, record.charge = state.controllerCompletion, state.controllerCharge
		state.mu.Unlock()
	}
	return err
}
