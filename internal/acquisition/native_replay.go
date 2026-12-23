package acquisition

import (
	"context"
	"encoding/json"
	"errors"

	"lsp-trace/internal/sourceobject"
)

// SupplyMetadata describes an observed supply, not analyzed-source custody.
// VersionKnown distinguishes an absent version from a genuine zero version.
// Content is an identity only; selected-content verification is a separate gate.
type SupplyMetadata struct {
	OperationID                string
	URI, LanguageID, SessionID string
	Generation                 uint64
	Version                    int64
	VersionKnown               bool
	ObservationPresent         bool
	Status, NotificationMethod string
	Content                    *sourceobject.Identity
	EvidenceBytes              int
}

// SupplyMetadataAdmission is an owner-specific admission boundary. It must
// validate its original observation format, content identity and notification
// correspondence before returning metadata. It is never retained or called by
// native replay. No universal provider receipt schema is assumed here.
type SupplyMetadataAdmission func(RequestRecord, Supply) (SupplyMetadata, error)

// NativeReplayInput is sealed in memory after original-observation admission.
// It has no source resolver or body-bearing supply response. It is not a wire
// carrier; ordinary protocol payloads (including opaque snippets) remain exact.
type NativeReplayInput struct {
	input     ReplayInput
	supplies  map[string]SupplyMetadata
	order     []string
	admitted  bool
	protocols map[string]json.RawMessage
}

// Interruptions returns owned copies of cache stops in actual scheduling order
// and the first path interruption. It does not inspect any derived report.
func (n NativeReplayInput) Interruptions() ([]CacheQueryStop, *PathInterruption) {
	cache := append([]CacheQueryStop(nil), n.input.CacheStops...)
	var path *PathInterruption
	if n.input.PathStop != nil {
		v := *n.input.PathStop
		path = &v
	}
	return cache, path
}

// NativeSupplyObservations returns copies, in original operation order.
func (n NativeReplayInput) NativeSupplyObservations() []SupplyMetadata {
	out := make([]SupplyMetadata, 0, len(n.order))
	for _, id := range n.order {
		out = append(out, copySupplyMetadata(n.supplies[id]))
	}
	return out
}
func copySupplyMetadata(m SupplyMetadata) SupplyMetadata {
	if m.Content != nil {
		v := *m.Content
		m.Content = &v
	}
	return m
}

// AdmitNativeReplay validates the old byte-bearing observations once, then
// discards supply response bytes. This legacy entrance is not used by replay to
// reconstruct an old envelope. Compact-symbol admission retains its existing
// separate original-protocol-byte owner; native replay of compact symbols still
// requires that dependency and is refused here rather than silently fetching bodies.
func AdmitNativeReplay(in ReplayInput, admit SupplyMetadataAdmission) (NativeReplayInput, error) {
	return AdmitNativeReplayWithSymbolOwner(in, admit, nil)
}

// AdmitNativeReplayWithSymbolOwner resolves compact original protocol evidence
// during admission only. Its normalized protocol payload is retained separately
// from source metadata, never charged as newly acquired evidence.
func AdmitNativeReplayWithSymbolOwner(in ReplayInput, admit SupplyMetadataAdmission, owner SymbolOriginal) (NativeReplayInput, error) {
	n := NativeReplayInput{supplies: map[string]SupplyMetadata{}, protocols: map[string]json.RawMessage{}, admitted: true}
	var checkedOwner SymbolOriginal
	if owner != nil {
		checkedOwner = func(rec RequestRecord, predecessor string, s Supply, limit int) ([]byte, error) {
			raw, err := owner(rec, predecessor, s, limit)
			if err != nil {
				return nil, err
			}
			normalized, err := normalizedSymbolOriginal(rec, raw, limit)
			if err != nil {
				return nil, err
			}
			n.protocols[rec.ID] = append(json.RawMessage(nil), normalized...)
			return raw, nil
		}
	}
	if _, err := replayRecordsWithOwner(in, checkedOwner); err != nil {
		return NativeReplayInput{}, err
	}
	// Clone serializable intent without losing the existing private restrictions.
	n.input = in
	n.input.Request = cloneNativeRequest(in.Request)
	n.input.CacheStops = append([]CacheQueryStop(nil), in.CacheStops...)
	if in.PathStop != nil {
		v := *in.PathStop
		n.input.PathStop = &v
	}
	n.input.Records = make([]RequestRecord, len(in.Records))
	for i, rec := range in.Records {
		raw, err := json.Marshal(rec)
		if err != nil {
			return NativeReplayInput{}, err
		}
		if err = json.Unmarshal(raw, &n.input.Records[i]); err != nil {
			return NativeReplayInput{}, err
		}
		if rec.Method != "source/prepareDocument" || rec.Outcome != "SUCCESS" {
			continue
		}
		if admit == nil {
			return NativeReplayInput{}, errors.New("source metadata admission required")
		}
		var s Supply
		if err = json.Unmarshal(rec.Response, &s); err != nil {
			return NativeReplayInput{}, err
		}
		m, err := admit(rec, s)
		if err != nil {
			return NativeReplayInput{}, err
		}
		if m.OperationID != rec.ID || m.URI != s.URI || m.LanguageID != s.LanguageID || m.SessionID != rec.Context.SessionID || m.Generation != rec.Context.Generation || m.EvidenceBytes != rec.EvidenceBytes || m.ObservationPresent != (len(s.Observation) > 0) || (!m.VersionKnown && m.Version != 0) {
			return NativeReplayInput{}, errors.New("source metadata operation/context/charge mismatch")
		}
		n.supplies[rec.ID] = copySupplyMetadata(m)
		n.order = append(n.order, rec.ID)
		n.input.Records[i].Response = nil
	}
	return n, nil
}

// ReplayNative consumes admitted metadata and protocol observations only. There
// is intentionally no source lookup argument or retained admission callback.
// Result.Supplies contains metadata-backed scheduler views, not legacy receipts;
// use NativeSupplyObservations for explicit source occurrence metadata.
func ReplayNative(n NativeReplayInput) (ReplayedAcquisition, error) {
	if !n.admitted {
		return ReplayedAcquisition{}, errors.New("native replay input not admitted")
	}
	in, err := cloneNativeReplayInput(n.input)
	if err != nil {
		return ReplayedAcquisition{}, err
	}
	return replayRecordsWithMetadata(in, nil, n.supplies, n.protocols)
}

func cloneNativeReplayInput(in ReplayInput) (ReplayInput, error) {
	out := in
	out.Request = cloneNativeRequest(in.Request)
	out.Records = make([]RequestRecord, len(in.Records))
	for i, rec := range in.Records {
		raw, err := json.Marshal(rec)
		if err != nil {
			return out, err
		}
		if err = json.Unmarshal(raw, &out.Records[i]); err != nil {
			return out, err
		}
	}
	return out, nil
}

func cloneNativeRequest(in Request) Request {
	out := in
	cloneTarget := func(t Target) Target {
		if t.Locator.Line != nil {
			v := *t.Locator.Line
			t.Locator.Line = &v
		}
		if t.Locator.Character != nil {
			v := *t.Locator.Character
			t.Locator.Character = &v
		}
		if t.referenceSelection != nil {
			v := *t.referenceSelection
			t.referenceSelection = &v
		}
		return t
	}
	out.Root = cloneTarget(in.Root)
	if in.RequiredTargets != nil {
		out.RequiredTargets = make([]Target, len(in.RequiredTargets))
		copy(out.RequiredTargets, in.RequiredTargets)
	}
	for i := range out.RequiredTargets {
		out.RequiredTargets[i] = cloneTarget(out.RequiredTargets[i])
	}
	if in.Limits.MaxRequests != nil {
		v := *in.Limits.MaxRequests
		out.Limits.MaxRequests = &v
	}
	return out
}

// interruptionRecording is populated at scheduler decisions, not from reports.
type interruptionRecording struct {
	visits             map[string]int
	cache              []CacheQueryStop
	path               *PathInterruption
	acquisitionStopped bool
}

func (r *interruptionRecording) query(target string, d Direction) int {
	key := string(d) + ":" + target
	n := r.visits[key]
	r.visits[key] = n + 1
	return n
}

// AcquireNativeReplay records interrupts directly while acquiring through the
// existing owner. It returns the legacy result for comparison and sealed replay
// inputs for this prerequisite, without changing any public route or schema.
func AcquireNativeReplay(ctx context.Context, client Client, request Request, probe MixedLocationProbe, admit SupplyMetadataAdmission) (Result, NativeReplayInput, error) {
	recording := &interruptionRecording{visits: map[string]int{}}
	request.frozenFolderOwner = false
	result, err := acquireRecorded(ctx, client, request, probe, recording)
	if err != nil {
		return Result{}, NativeReplayInput{}, err
	}
	in := ReplayInput{Request: result.Request, Policy: result.Policy, Records: result.Requests, CacheStops: recording.cache, PathStop: recording.path}
	native, err := AdmitNativeReplay(in, admit)
	return result, native, err
}

func (s Supply) observationPresent() bool {
	if s.semanticSource != nil {
		return s.semanticSource.ObservationPresent
	}
	if s.metadata != nil {
		return s.metadata.ObservationPresent
	}
	return len(s.Observation) > 0
}
