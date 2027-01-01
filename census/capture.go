package census

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

const CaptureVersion = "lsp-trace.census-capture.v3"
const CaptureArtifactPrefix = "census-capture-"
const CaptureQualification = Qualification + " Source-content verification DEFERRED. Consumer readiness NOT_EVALUATED; symbols, graph, numerical grouping, inventory and refactoring NOT_ADMITTED."

type CaptureManifest struct {
	Version       string
	Status        string
	Failure       string
	Evidence      *Reference
	Qualification string
}

// CaptureCarrier is distinct from the discovery/scheduler carrier. Invocation and
// state are independently retained immutable objects. No source object is a global
// inspect dependency; every global reference is checked afresh through Lookup.
type CaptureCarrier struct {
	Version    string
	Status     string
	Failure    string
	Invocation sourceobject.Identity
	State      sourceobject.Identity
	Originals  CaptureOriginals
}
type CaptureInspection struct {
	SnapshotToken      string           `json:",omitempty"`
	Successor          *RestartRecovery `json:",omitempty"`
	Manifest           CaptureManifest
	Invocation         *provider.CaptureInvocation
	State              *provider.CaptureState
	SourceVerification string
	ConsumerReadiness  string
}
type CaptureAcquire func(context.Context) (provider.CaptureResult, error)

func captureRetain(ctx context.Context, result provider.CaptureResult, d Dependencies, status, failure string) (Reference, error) {
	inv, state := result.Bytes()
	_, replayed, replayErr := provider.ReplayCapture(inv, state)
	if replayErr != nil {
		return Reference{}, replayErr
	}
	if (status == "completed" && replayed.Failure != "") || (status == "failed" && replayed.Failure == "") {
		return Reference{}, ErrInvalid
	}
	originals, err := retainCaptureOriginals(replayed, d.Objects)
	if err != nil {
		return Reference{}, err
	}
	if err := verifyCaptureOriginals(ctx, originals, replayed, d.Objects); err != nil {
		return Reference{}, err
	}
	invID, err := d.Objects.Publish(inv)
	if err != nil {
		return Reference{}, err
	}
	stateID, err := d.Objects.Publish(state)
	if err != nil {
		return Reference{}, err
	}
	// Never trust a store return that does not identify the submitted bytes.
	lookup := Lookup{ctx, d.Objects}
	for _, pair := range []struct {
		id  sourceobject.Identity
		raw []byte
	}{{invID, inv}, {stateID, state}} {
		got, e := lookup.Get(pair.id)
		if e != nil {
			return Reference{}, e
		}
		if string(got.Bytes) != string(pair.raw) {
			return Reference{}, ErrInvalid
		}
	}
	carrier := CaptureCarrier{CaptureVersion, status, failure, invID, stateID, originals}
	raw, _ := json.Marshal(carrier)
	return publication.StoreObjectContext(ctx, d.Artifacts, CaptureArtifactPrefix, raw)
}

// CaptureIndependent publishes acquiring before the owned callback and a bound
// terminal outcome only after its cleanup. It does not admit any old consumer.
func CaptureIndependent(ctx context.Context, path string, d Dependencies, acquire CaptureAcquire) (CaptureManifest, error) {
	m := CaptureManifest{Version: CaptureVersion, Status: "acquiring", Qualification: CaptureQualification}
	if ctx == nil || path == "" || acquire == nil {
		return m, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return m, err
	}
	if err := d.Validate(); err != nil {
		return m, err
	}
	raw, _ := json.Marshal(m)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return m, err
	}
	_, err = f.Write(raw)
	err = errors.Join(err, f.Close())
	if err != nil {
		return m, err
	}
	result, acquireErr := acquire(ctx)
	err = errors.Join(acquireErr, ctx.Err())
	_, stateRaw := result.Bytes()
	var state provider.CaptureState
	if e := decode(stateRaw, &state); e != nil {
		err = errors.Join(err, e)
	} else if state.Failure != "" {
		err = errors.Join(err, errors.New(state.Failure))
	}
	m.Status = "completed"
	if err != nil {
		m.Status = "failed"
		m.Failure = "capture failed; retained diagnostics are partial"
	}
	if ctx.Err() != nil {
		m.Status = "canceled"
		m.Failure = ctx.Err().Error()
	}
	ref, retainErr := captureRetain(context.WithoutCancel(ctx), result, d, m.Status, m.Failure)
	if retainErr != nil {
		err = errors.Join(err, retainErr)
		m.Status = "failed"
		m.Failure = "capture retention failed; no usable reference"
	} else {
		m.Evidence = &ref
	}
	if ctx.Err() != nil && m.Status == "completed" {
		m.Status = "canceled"
		m.Failure = ctx.Err().Error()
		err = errors.Join(err, ctx.Err())
		ref, e := captureRetain(context.WithoutCancel(ctx), result, d, m.Status, m.Failure)
		if e != nil {
			m.Evidence = nil
			err = errors.Join(err, e)
		} else {
			m.Evidence = &ref
		}
	}
	raw, _ = json.Marshal(m)
	if e := replace(path, raw); e != nil {
		m.Evidence = nil
		m.Status = "failed"
		m.Failure = "terminal publication failed; inspect existing manifest"
		err = errors.Join(err, e)
	}
	return m, err
}

// InspectCapture has no workspace/provider access and deliberately never resolves
// source bodies. It checks all retained global bytes, replay and terminal binding.
func InspectCapture(ctx context.Context, path string, d Dependencies) (CaptureInspection, error) {
	out := CaptureInspection{SourceVerification: "DEFERRED", ConsumerReadiness: "NOT_EVALUATED / NOT_ADMITTED"}
	if ctx == nil {
		return out, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return out, err
	}
	if !info.Mode().IsRegular() {
		return out, ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	out.SnapshotToken = CaptureSnapshotToken(raw)
	if err := decode(raw, &out.Manifest); err != nil {
		return out, err
	}
	m := out.Manifest
	if m.Version != CaptureVersion {
		return out, errors.New("capture: unsupported capture version (v3 required; incompatible carriers are not migrated)")
	}
	if m.Qualification != CaptureQualification {
		return out, ErrInvalid
	}
	switch m.Status {
	case "acquiring":
		if m.Evidence != nil || m.Failure != "" {
			return out, ErrInvalid
		}
		out.Manifest.Status = "interrupted"
		out.Manifest.Failure = "capture outcome unknown; no automatic retry"
		return out, nil
	case "completed":
		if m.Evidence == nil || m.Failure != "" {
			return out, ErrInvalid
		}
	case "failed", "canceled":
		if m.Failure == "" {
			return out, ErrInvalid
		}
	default:
		return out, ErrInvalid
	}
	if m.Evidence == nil {
		return out, nil
	}
	verified, err := InspectCaptureReference(ctx, *m.Evidence, d)
	if err != nil {
		return out, err
	}
	if verified.Manifest.Version != m.Version || verified.Manifest.Status != m.Status || verified.Manifest.Failure != m.Failure || verified.Manifest.Qualification != m.Qualification {
		return out, ErrInvalid
	}
	verified.SnapshotToken = out.SnapshotToken
	return verified, nil
}

// InspectCaptureReference reopens immutable capture evidence without trusting a
// mutable manifest pathname. It retains the same global replay and original-byte
// checks as InspectCapture; it grants no source or downstream readiness authority.
func InspectCaptureReference(ctx context.Context, ref Reference, d Dependencies) (CaptureInspection, error) {
	out := CaptureInspection{SourceVerification: "DEFERRED", ConsumerReadiness: "NOT_EVALUATED / NOT_ADMITTED"}
	if ctx == nil || !ref.Valid() {
		return out, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if err := d.Validate(); err != nil {
		return out, err
	}
	raw, err := publication.ReadObjectExactContext(ctx, d.Artifacts, CaptureArtifactPrefix, ref)
	if err != nil {
		return out, err
	}
	var carrier CaptureCarrier
	if err := decode(raw, &carrier); err != nil {
		return out, err
	}
	if carrier.Version != CaptureVersion {
		return out, errors.New("capture: unsupported carrier version (v3 required)")
	}
	m := CaptureManifest{Version: CaptureVersion, Status: carrier.Status, Failure: carrier.Failure, Evidence: &ref, Qualification: CaptureQualification}
	switch m.Status {
	case "completed":
		if m.Failure != "" {
			return out, ErrInvalid
		}
	case "failed", "canceled":
		if m.Failure == "" {
			return out, ErrInvalid
		}
	default:
		return out, ErrInvalid
	}
	out.Manifest = m
	lookup := Lookup{ctx, d.Objects}
	inv, err := lookup.Get(carrier.Invocation)
	if err != nil {
		return out, err
	}
	state, err := lookup.Get(carrier.State)
	if err != nil {
		return out, err
	}
	invocation, replayed, err := provider.ReplayCapture(inv.Bytes, state.Bytes)
	if err != nil {
		return out, err
	}
	if err := verifyCaptureOriginals(ctx, carrier.Originals, replayed, d.Objects); err != nil {
		return out, err
	}
	if m.Status == "failed" && replayed.Failure == "" {
		return out, ErrInvalid
	}
	if m.Status == "canceled" && m.Failure != context.Canceled.Error() && m.Failure != context.DeadlineExceeded.Error() {
		return out, ErrInvalid
	}
	if m.Status == "completed" && replayed.Failure != "" {
		return out, ErrInvalid
	}
	out.Invocation = &invocation
	out.State = &replayed
	return out, ctx.Err()
}
