package censusacquisition

import (
	"context"
	"encoding/json"
	"errors"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/directionalraw"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourcepolicy"
	native "lsp-trace/internal/workspaceacquisition/sessionclient"
	"reflect"
)

// MixedSourceBoundary has no execution ID or native result. Strict replay
// requires nil Scheduled.Source; Scheduled.Params retains query identity only.
// NativeAttempts is an explicit zero assertion, not an execution/write receipt.
type MixedSourceBoundary struct {
	Scheduled      MixedScheduled           `json:"scheduled"`
	ID             string                   `json:"id"`
	UseID          string                   `json:"use_id"`
	Epoch          string                   `json:"epoch"`
	PolicySHA256   string                   `json:"policy_sha256"`
	URI            string                   `json:"uri"`
	Reason         sourcepolicy.Disposition `json:"reason"`
	Reused         bool                     `json:"reused"`
	NativeAttempts uint64                   `json:"native_attempts"`
}

func sourceBoundaryDTO(e ac.SourceBoundaryEvent) MixedSourceBoundary {
	return MixedSourceBoundary{scheduledDTO(e.Scheduled), e.ID, e.UseID, e.Epoch, e.PolicySHA256, e.URI, e.Reason, e.Reused, e.NativeAttempts}
}
func sourceBoundaryDTOs(events []ac.SourceBoundaryEvent) []MixedSourceBoundary {
	if len(events) == 0 {
		return nil
	}
	out := make([]MixedSourceBoundary, len(events))
	for i, e := range events {
		out[i] = sourceBoundaryDTO(e)
	}
	return out
}
func (r *mixedReplay) CheckSourceBoundary(ctx context.Context, op ac.ScheduledOperation) (*ac.SourceBoundaryEvent, error) {
	if r.collection.Version != MixedCollectionVersionV4 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	uri, err := native.SourceMethodAddressRetained(op.Method, op.Params)
	if err != nil {
		return nil, err
	}
	n := r.collection.Namespace
	if op.Context.SessionID != n.SessionID || op.Context.Generation != n.Generation || op.Context.PositionEncoding != n.PositionEncoding {
		return nil, errors.New("boundary namespace mismatch")
	}
	p := r.collection.ScopePolicy
	if p == nil {
		return nil, errors.New("boundary policy missing")
	}
	reason, err := p.ClassifyRetained(uri)
	if err != nil {
		return nil, err
	}
	if reason == sourcepolicy.Permitted {
		return nil, nil
	}
	if op.Source != nil {
		return nil, errors.New("boundary cannot claim source proof")
	}
	for _, d := range op.Dependencies {
		if d.Method == "source/prepareDocument" || (op.Method != "callHierarchy/incomingCalls" && op.Method != "callHierarchy/outgoingCalls") {
			return nil, errors.New("unexpected scope source dependency")
		}
		origin, ok := r.executions[d.ExecutionID]
		if !ok || !r.issued[d.ExecutionID] || origin.Query.Method != d.Method || origin.Result.Outcome != "SUCCESS" {
			return nil, errors.New("boundary dependency not previously completed")
		}
	}
	if op.Method == "callHierarchy/incomingCalls" || op.Method == "callHierarchy/outgoingCalls" {
		h, ok := op.ItemCapability.(*mixedEvidenceItem)
		if !ok || h.owner != r {
			return nil, errors.New("boundary opaque origin missing")
		}
		var origin *ac.OperationDependency
		for i := range op.Dependencies {
			if op.Dependencies[i].Method != "source/prepareDocument" {
				if origin != nil {
					return nil, errors.New("multiple boundary origins")
				}
				origin = &op.Dependencies[i]
			}
		}
		if origin == nil || *origin != h.origin {
			return nil, errors.New("boundary origin substitution")
		}
		e := r.executions[h.origin.ExecutionID]
		if e.Pair == nil {
			return nil, errors.New("boundary origin pair missing")
		}
		token, err := directionalraw.ItemToken(e.Pair.Result, h.origin.Method, h.origin.Ordinal)
		if err != nil {
			return nil, err
		}
		var provided struct {
			Item lsp.CallHierarchyItem `json:"item"`
		}
		var retained lsp.CallHierarchyItem
		if json.Unmarshal(op.Params, &provided) != nil || json.Unmarshal(token, &retained) != nil || !equalDTO(provided.Item, retained) {
			return nil, errors.New("boundary native endpoint mismatch")
		}
	} else if op.ItemCapability != nil {
		return nil, errors.New("unexpected boundary capability")
	}
	if r.boundaryIndex >= len(r.boundaries) || r.globalBoundary >= len(r.collection.SourceBoundaries) {
		return nil, errors.New("missing source boundary use")
	}
	event := r.boundaries[r.boundaryIndex]
	global := r.collection.SourceBoundaries[r.globalBoundary]
	reused := false
	id := ac.SourceBoundaryID(op.Context, n.CollectionEpoch, p.Digest(), uri, reason)
	for _, old := range r.collection.SourceBoundaries[:r.globalBoundary] {
		if old.ID == id {
			reused = true
			break
		}
	}
	expected := MixedSourceBoundary{Scheduled: scheduledDTO(op), ID: id, UseID: event.UseID, Epoch: n.CollectionEpoch, PolicySHA256: p.Digest(), URI: uri, Reason: reason, Reused: reused}
	if !reflect.DeepEqual(event, expected) || !reflect.DeepEqual(event, global) {
		return nil, errors.New("source boundary identity/reason/accounting substitution")
	}
	if err = r.nextUse(ac.OperationBinding{UseID: event.UseID}); err != nil {
		return nil, err
	}
	r.boundaryIndex++
	r.globalBoundary++
	return &ac.SourceBoundaryEvent{Scheduled: op, ID: event.ID, UseID: event.UseID, Epoch: event.Epoch, PolicySHA256: event.PolicySHA256, URI: event.URI, Reason: event.Reason, Reused: event.Reused}, nil
}
