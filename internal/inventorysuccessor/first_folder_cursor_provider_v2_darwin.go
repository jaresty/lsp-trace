package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"runtime/trace"
	"slices"
)

// consumeDiscovery is the provider-facing consumer. It retains the original
// operation, not a synthetic completion or evidence copied from another range.
// Range accounting alone cannot be supplied to the caller-review controller.
func (q folderRangeClaim) consumeDiscovery(ctx context.Context, construction sessionruntime.PrivateDiscoveryConstruction, discover func(context.Context, *sessionruntime.PrivateDiscoverySession) error) (folderCursorState, PrivateDiscoveryOperationV2, error) {
	return q.consumeDiscoveryRecord(ctx, construction, discover, nil)
}
func (q folderRangeClaim) consumeDiscoveryRecord(ctx context.Context, construction sessionruntime.PrivateDiscoveryConstruction, discover func(context.Context, *sessionruntime.PrivateDiscoverySession) error, gaps *[]PartitionDefinitionGap) (folderCursorState, PrivateDiscoveryOperationV2, error) {
	var observed PrivateDiscoveryOperationV2
	if construction.PartitionOnlyRecovery {
		q.checkpoint = nil
	}
	ordinary := construction.FrozenCensusTraffic
	if ordinary != (q.state.TraversalMode == partitionTraversalMode) {
		return folderCursorState{}, observed, ErrDiscoveryProvenance
	}
	if ordinary {
		q.usage = new(partitionTraversalUsage)
	}
	var hold candidateRangeHold
	next, e := q.consumeWithHold(ctx, func(ctx context.Context, files []censusacquisition.SourceFile) error {
		if discover == nil || !construction.CaptureOwnedMethods || construction.CaptureCallDirections != sessionruntime.PrivateCallsIncoming|sessionruntime.PrivateCallsOutgoing {
			return ErrPrivateDiscoveryOperationV2
		}
		members := make([]sessionruntime.PrivateDiscoveryMember, len(files))
		for i, f := range files {
			members[i] = sessionruntime.PrivateDiscoveryMember{Path: f.Path, URI: f.URI, LanguageID: f.LanguageID}
		}
		if !slices.Equal(members, construction.Members) {
			return ErrPrivateDiscoveryOperationV2
		}
		root, e := q.owner.root.OpenPrivateChild(fmt.Sprintf("partition-%s-%06d", q.state.Run, q.state.Next), true)
		if e != nil {
			return e
		}
		construction.CapturePartitionCalls = true
		memberDigest, runtime := PrivateDiscoveryConstructionIdentityV2(construction)
		b := PrivateDiscoveryBindingV2{Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: hashLabelV2(q.state.Plan), DenominatorDigest: q.state.Denominator, MemberDigest: memberDigest, Workspace: construction.Start.Profile.Workspace().String(), RuntimeFingerprint: runtime, Deadline: construction.Deadline, Limits: construction.Limits}
		if ordinary {
			claim, _ := json.Marshal(q.state)
			b.Traversal = &partitionTraversalBinding{partitionTraversalMode, digest(claim), frozenTraversalDigest(construction), q.state.Next}
		}
		attempt := hashLabelV2(fmt.Sprintf("partition.v2/%s/%s/%d", q.state.Run, q.state.Plan, q.state.Next))
		setup := trace.StartRegion(ctx, "folder.range.provision-and-reserve")
		op, e := provisionLocalFolderRange(ctx, root, b, attempt, true, nil, q.checkpoint != nil && q.holdTransfer != nil && q.state.Limit == 1 && singleCandidateSource(files))
		setup.End()
		if e != nil {
			return errors.Join(e, root.Close())
		}
		var interval firstInterval
		if q.checkpoint != nil && q.holdTransfer != nil {
			predecessor, err := json.Marshal(q.state)
			if err != nil {
				return errors.Join(err, root.Close())
			}
			interval.Head = digest(predecessor)
			interval.deadline = b.Deadline
			for _, f := range files {
				if f.LanguageID == "go" && f.Path != "go.mod" {
					interval.URI = f.URI
				}
			}
			ctx = context.WithValue(ctx, firstIntervalKey{}, &interval)
		}
		runErr := op.Execute(claimedDocumentContext(ctx, root, ordinary), construction, discover)
		finish := trace.StartRegion(ctx, "folder.range.complete")
		finishErr := op.Complete(ctx)
		finish.End()
		if e := errors.Join(runErr, finishErr); e != nil {
			return errors.Join(e, root.Close())
		}
		if op.CompletionEvidence().record == nil {
			return errors.Join(ErrDiscoveryProvenance, root.Close())
		}
		var missing []PartitionDefinitionGap
		if gaps != nil {
			missing = *gaps
		}
		symbols := make([]string, 0, len(files))
		for _, f := range files {
			symbols = append(symbols, op.OwnedMethods().DocumentSymbolDisposition(f.URI))
		}
		// Freeze only descriptors of successful retained D/R exchanges. Never
		// consult a different range to fill a missing request or infer a target.
		var queries []pa.Query
		owned := op.OwnedMethods()
		for i := 0; i < owned.GroupingQueryCount(); i++ {
			g, ok := owned.GroupingQuery(i)
			if !ok {
				return errors.Join(ErrDiscoveryProvenance, root.Close())
			}
			if g.Method != "textDocument/definition" && g.Method != "textDocument/references" {
				continue
			}
			file := ""
			for _, f := range files {
				if f.URI == g.URI {
					file = f.Path
					break
				}
			}
			if file == "" {
				return errors.Join(ErrDiscoveryProvenance, root.Close())
			}
			status := "OBSERVED_NONEMPTY"
			if g.ObservedEmpty {
				status = "OBSERVED_EMPTY"
			}
			queries = append(queries, pa.Query{File: file, Method: g.Method, Line: g.Line, Character: g.Character, Disposition: status})
		}
		var calls []pa.Call
		for i := 0; i < owned.NativeCallCount(); i++ {
			c, ok := owned.OutgoingObservation(i)
			if !ok {
				continue
			}
			var caller, callee string
			for _, f := range files {
				if f.URI == c.CallerURI {
					caller = f.Path
				}
				if f.URI == c.CalleeURI {
					callee = f.Path
				}
			}
			if caller != "" && callee != "" {
				calls = append(calls, pa.Call{Method: "callHierarchy/outgoingCalls", Operation: c.RequestID, CallerFile: caller, CalleeFile: callee, CallerSelection: c.CallerSelection, CalleeSelection: c.CalleeSelection, Callsite: c.Callsite})
			}
		}
		var selections []pa.Selection
		for _, f := range files {
			for i := 0; ; i++ {
				v, ok := owned.PartitionSelectionAt(f.URI, i)
				if !ok {
					break
				}
				selections = append(selections, pa.Selection{File: f.Path, Name: v.Name, Span: v.Span, Operation: v.RequestID})
			}
		}
		var candidates *pa.CandidateCoverage
		if rows, partial, observed := op.state.observation.Candidates.Read(); observed {
			candidates = &pa.CandidateCoverage{Rows: rows, Partial: partial}
		}
		if ordinary {
			*q.usage = partitionTraversalUsage{partitionTraversalMode, op.state.firstPending.grantID, op.state.observation.TraversalRequests, op.state.observation.TraversalMessages}
		}
		record := struct {
			Documents                                  *sessionruntime.FrozenDocumentManifest `json:",omitempty"`
			Traversal                                  *partitionTraversalUsage               `json:",omitempty"`
			Candidates                                 *pa.CandidateCoverage                  `json:",omitempty"`
			SelectionPartial                           bool                                   `json:",omitempty"`
			Selections                                 []pa.Selection                         `json:",omitempty"`
			Schema, Run, Plan, Denominator, Completion string
			Ordinal                                    uint64
			Members                                    []censusacquisition.SourceFile
			DocumentSymbols                            []string
			UnavailableDefinitions                     []PartitionDefinitionGap
			Calls                                      []pa.Call  `json:",omitempty"`
			ObservedQueries                            []pa.Query `json:",omitempty"`
		}{owned.FrozenDocumentManifest(), q.usage, candidates, owned.PartitionSelectionsPartial(), selections, "lsp-trace.partition-observation.v2", q.state.Run, q.state.Plan, q.state.Denominator, op.CompletionEvidence().record.identity, q.state.Next, files, symbols, missing, calls, queries}
		raw, e := json.Marshal(record)
		paged := construction.FrozenCensusTraffic && candidates != nil && (len(raw) > folderPriorObservationMax || len(candidates.Rows) > sessionruntime.MaxFolderCandidateRows)
		if e != nil || len(raw) > observationTotalMax || candidates != nil && len(raw) > folderPriorObservationMax && !paged {
			return errors.Join(ErrDiscoveryProvenance, root.Close())
		}
		if candidates != nil {
			debit := &op.state.firstPending.observation
			if q.checkpoint != nil {
				debit = &q.checkpoint.observation
			}
			if paged {
				raw, e = debit.publishPagesForStatus(ctx, root, raw, record.Documents != nil && q.state.Next == 0)
			} else {
				e = debit.publish(root, raw, nil)
			}
		} else {
			_, e = publication.PublishBoundFile(root, "observation.json", raw, func(got []byte) error {
				if !bytes.Equal(got, raw) {
					return ErrDiscoveryProvenance
				}
				return nil
			})
		}
		if e = errors.Join(e, root.Close()); e != nil {
			return e
		}
		op.state.partitionReceipt = hashLabelV2(string(raw))
		if !construction.PartitionOnlyRecovery && singleCandidateSource(files) && q.state.Limit == 1 && candidates != nil && slices.ContainsFunc(candidates.Rows, func(r pa.Candidate) bool { return r.Outcome == "NOT_QUERIED" && r.Reason == "CANDIDATE_LIMIT" }) {
			var err error
			hold, err = q.captureHeldPrefix(ctx, op)
			if err == nil && interval.checked(candidates) {
				hold.AdmittedHead = interval.Head
				hold.Order = interval.Set
				hold.CheckedEnd = interval.End
				hold.Count = interval.Count
			} else if err == nil && construction.IndexedOrdinaryAckWait && construction.PreparedDirectCleanup {
				return ErrDiscoveryProvenance
			}
			if err != nil {
				return err
			}
		}
		observed = op
		return nil
	}, &hold)
	if e != nil {
		return folderCursorState{}, PrivateDiscoveryOperationV2{}, e
	}
	return next, observed, nil
}
