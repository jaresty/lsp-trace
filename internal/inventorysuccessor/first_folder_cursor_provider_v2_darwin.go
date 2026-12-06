package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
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
	next, e := q.consume(ctx, func(ctx context.Context, files []censusacquisition.SourceFile) error {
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
		digest, runtime := PrivateDiscoveryConstructionIdentityV2(construction)
		b := PrivateDiscoveryBindingV2{Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: hashLabelV2(q.state.Plan), DenominatorDigest: q.state.Denominator, MemberDigest: digest, Workspace: construction.Start.Profile.Workspace().String(), RuntimeFingerprint: runtime, Deadline: construction.Deadline, Limits: construction.Limits}
		attempt := hashLabelV2(fmt.Sprintf("partition.v2/%s/%s/%d", q.state.Run, q.state.Plan, q.state.Next))
		op, e := OpenLocalFolderDiscoveryV1(ctx, root, b, attempt)
		if e != nil {
			return errors.Join(e, root.Close())
		}
		runErr := op.Execute(ctx, construction, discover)
		finishErr := op.Complete(ctx)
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
		record := struct {
			Schema, Run, Plan, Denominator, Completion string
			Ordinal                                    uint64
			Members                                    []censusacquisition.SourceFile
			DocumentSymbols                            []string
			UnavailableDefinitions                     []PartitionDefinitionGap
		}{"lsp-trace.partition-observation.v2", q.state.Run, q.state.Plan, q.state.Denominator, op.CompletionEvidence().record.identity, q.state.Next, files, symbols, missing}
		raw, e := json.Marshal(record)
		if e != nil || len(raw) > 1<<20 {
			return errors.Join(ErrDiscoveryProvenance, root.Close())
		}
		_, e = publication.PublishBoundFile(root, "observation.json", raw, func(got []byte) error {
			if !bytes.Equal(got, raw) {
				return ErrDiscoveryProvenance
			}
			return nil
		})
		if e = errors.Join(e, root.Close()); e != nil {
			return e
		}
		op.state.partitionReceipt = hashLabelV2(string(raw))
		observed = op
		return nil
	})
	if e != nil {
		return folderCursorState{}, PrivateDiscoveryOperationV2{}, e
	}
	return next, observed, nil
}
