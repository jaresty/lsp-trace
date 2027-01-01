package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"unicode/utf8"

	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceobject"
)

const CaptureVersion = "lsp-trace.provider-capture.v3"

// CaptureSource records retention independently of successful document supply.
// PositionChecks are acquisition receipts bound by the detached invocation;
// source-content verification (including those checks) remains deferred offline.
type CaptureSource struct {
	File           censusacquisition.SourceFile
	Object         *sourceobject.Identity // content identity only; not a sourceobject-store reference
	Git            *capturegit.Source
	RetentionError string
	PositionChecks []bool
}
type CaptureInvocation struct {
	Version   string
	Scope     Scope
	Files     []censusacquisition.SourceFile
	Plan      *CapturePlan
	Sources   []CaptureSource
	Refusal   string
	GitBefore capturegit.Observation
}
type CaptureAttempt struct {
	Attempted    bool // RequestResult was entered; false for skipped or pre-dispatch stop
	ContextStop  CaptureContextStop
	ID           string
	Method       string
	OperationKey string
	Path         string
	Query        int
	Preparation  string
	Component    string // exact originating call result component, or direct preparation row
	Item         int
	Params       []byte
	Result       []byte
	Error        string
	ErrorCode    *int
	Fatal        bool
	Outcome      string
	Reason       string
}
type CaptureState struct {
	SupportSources    []CaptureSupportSource
	Anchors           []CaptureAnchor
	Traversals        []CaptureTraversal
	GitAfter          capturegit.Observation
	FinalContextStops []CaptureContextStop // final error causes; never replaces the execution stop
	ContextBoundary   *CaptureStopBoundary
	ContextStop       CaptureContextStop
	Phase             string // initialization, supply, querying, or queried; empty before transport startup
	Initialization    lsp.InitializationObservation
	OpenErrors        []string
	OpenAttempted     []bool
	Attempts          []CaptureAttempt
	Failure           string
	Encoding          string
	EncodingBasis     string
}

// CaptureResult is deliberately not Record or MixedExecutionResult. Its private
// frozen bytes prevent caller mutation of the acquisition's detached invocation.
type CaptureResult struct{ invocation, state []byte }

func (r CaptureResult) Bytes() (invocation, state []byte) {
	return append([]byte(nil), r.invocation...), append([]byte(nil), r.state...)
}

// CaptureSession owns only selected sources. The caller owns initialization and
// transport cleanup and must pass that final error to Finish after cleanup.
type CaptureSession struct {
	invocation CaptureInvocation
	state      CaptureState
	bodies     map[string][]byte
	stopError  error // typed error underlying ContextStop; never reconstructed from diagnostics
	context    context.Context
	finished   *CaptureResult
}

// PrepareCapture selects pinned committed blobs before any DidOpen or method.
// The publisher remains an invocation dependency, but committed source is not published.
func PrepareCapture(ctx context.Context, scope Scope, plan *CapturePlan, publish func([]byte) (sourceobject.Identity, error)) (*CaptureSession, error) {
	s := &CaptureSession{invocation: CaptureInvocation{Version: CaptureVersion, Scope: cloneScope(scope), GitBefore: capturegit.Observation{Status: "not-run", Diagnostic: "preparation not admitted"}}, bodies: map[string][]byte{}, context: ctx}
	fail := func(err error) (*CaptureSession, error) { s.invocation.Refusal = err.Error(); return s, err }
	if ctx == nil || publish == nil {
		return fail(errors.New("capture: context and publisher required"))
	}
	if scope.DownDepth != 0 || scope.UpDepth != 0 || len(scope.ExplorationRoots) != 0 {
		return fail(errors.New("capture: depths and exploration must be specified in the recursive query plan"))
	}
	if err := captureScope(s.invocation); err != nil {
		return fail(err)
	}
	if err := ValidateExplorationPolicy(scope); err != nil {
		return fail(err)
	}
	if scope.Limits.MaxRequests != nil && *scope.Limits.MaxRequests < 0 {
		return fail(errors.New("capture: negative request budget"))
	}
	if plan != nil {
		raw, _ := json.Marshal(plan)
		p, err := DecodeCapturePlan(raw)
		if err != nil {
			return fail(err)
		}
		s.invocation.Plan = p
		s.invocation.Scope.DownDepth, s.invocation.Scope.UpDepth = p.DownDepth, p.UpDepth
		s.invocation.Scope.ExplorationRoots = append([]string(nil), p.ExplorationRoots...)
		if err := ValidateExplorationPolicy(s.invocation.Scope); err != nil {
			return fail(err)
		}
	}
	before, err := capturegit.Observe(ctx, scope.Workspace)
	s.invocation.GitBefore = before
	if err != nil {
		return fail(err)
	}
	files, entries, err := captureTree(ctx, s.invocation)
	if err != nil {
		return fail(err)
	}
	if err = applyLanguagePolicy(scope.LanguagePolicy, files); err != nil {
		return fail(err)
	}
	s.invocation.Files = files
	if err := captureScope(s.invocation); err != nil {
		return fail(err)
	}
	selected, err := censusacquisition.SelectedSourceFiles(scope.Workspace, files, scope.Filters)
	if err != nil {
		return fail(err)
	}
	var retentionErr error
	for _, f := range selected {
		rec := CaptureSource{File: f}
		entry := entries[f.Path]
		if e := capturegit.SelectedPath(*before.Repository, entry.Path); e != nil {
			return fail(e)
		}
		raw, e := capturegit.Blob(ctx, *before.Repository, entry)
		if e == nil {
			id := sourceobject.Identity{Digest: digest(raw), ByteLength: uint64(len(raw))}
			rec.Object = &id
			rec.Git = &capturegit.Source{Path: entry.Path, Mode: entry.Mode, Blob: entry.OID, Digest: id.Digest, ByteLength: id.ByteLength}
			s.bodies[f.Path] = raw
		}
		if e != nil {
			rec.RetentionError = e.Error()
			retentionErr = errors.Join(retentionErr, e)
		}
		if s.invocation.Plan != nil {
			for _, q := range s.invocation.Plan.Queries {
				rec.PositionChecks = append(rec.PositionChecks, q.Path == f.Path && rec.Object != nil && q.Digest == rec.Object.Digest && q.ByteLength == rec.Object.ByteLength && capturePosition(raw, q.Position))
			}
		}
		s.invocation.Sources = append(s.invocation.Sources, rec)
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
	}
	if retentionErr != nil {
		return fail(retentionErr)
	}
	// Reject the whole invalid plan before initialization/DidOpen/query dispatch.
	if s.invocation.Plan != nil {
		for i, q := range s.invocation.Plan.Queries {
			valid := false
			for _, rec := range s.invocation.Sources {
				if rec.File.Path == q.Path && rec.PositionChecks[i] {
					valid = true
				}
			}
			if !valid {
				return fail(fmt.Errorf("capture: refused query %d: source binding, selection or coordinates", i))
			}
		}
	}
	return s, nil
}

// PreparedInvocation returns a detached snapshot before transport startup. Context
// remains a caller label: restart supplies its binding through Scope at preparation.
func (s *CaptureSession) PreparedInvocation() (CaptureInvocation, error) {
	var out CaptureInvocation
	if s == nil || s.finished != nil || s.state.Phase != "" {
		return out, errors.New("capture: prepared unexecuted session required")
	}
	raw, err := json.Marshal(s.invocation)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

func (s *CaptureSession) Execute(ctx context.Context, client *lsp.Client, init lsp.InitializationObservation) (err error) {
	if s == nil || ctx == nil || client == nil {
		return errors.New("capture: session, client and context required")
	}
	if s.invocation.Scope.Limits.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.invocation.Scope.Limits.Timeout)
		defer cancel()
	}
	defer func() {
		if stop := captureStop(err); stop != "" {
			s.state.ContextStop = stop
			s.stopError = err
		}
	}()
	if s.finished != nil || len(s.state.OpenErrors) != 0 || len(s.state.Attempts) != 0 || len(s.state.Initialization.Params) != 0 {
		return errors.New("capture: session already executed")
	}
	s.state.Phase = "initialization"
	s.state.Initialization = init
	s.state.Encoding, s.state.EncodingBasis = CaptureEncoding(init.Result)
	if s.invocation.Refusal != "" {
		return errors.New(s.invocation.Refusal)
	}
	if init.RequestError != "" || init.DecodeError != "" || !init.NotificationAttempted || init.NotificationError != "" {
		return errors.New("capture: initialization incomplete")
	}
	s.state.Phase = "supply"
	s.state.OpenErrors = make([]string, len(s.invocation.Sources))
	s.state.OpenAttempted = make([]bool, len(s.invocation.Sources))
	for i := range s.state.OpenErrors {
		s.state.OpenErrors[i] = "not-attempted"
	}
	for i, src := range s.invocation.Sources {
		if src.Object == nil {
			s.state.OpenErrors[i] = "source-not-retained"
			continue
		}
		if err := ctx.Err(); err != nil {
			s.state.OpenErrors[i] = err.Error()
			return err
		}
		if !utf8.Valid(s.bodies[src.File.Path]) {
			err := errors.New("capture: retained source is not valid UTF-8; supply refused")
			s.state.OpenErrors[i] = err.Error()
			return err
		}
		s.state.OpenAttempted[i] = true
		if err := client.DidOpen(src.File.URI, src.File.LanguageID, string(s.bodies[src.File.Path])); err != nil {
			s.state.OpenErrors[i] = err.Error()
			return err
		}
		s.state.OpenErrors[i] = ""
	}
	next := func(want CaptureAttempt) (CaptureAttempt, error) {
		if err := ctx.Err(); err != nil {
			want.ContextStop, want.Error, want.Fatal = captureStop(err), err.Error(), true
			s.state.ContextBoundary = &CaptureStopBoundary{ID: want.ID, Attempted: false, ContextStop: want.ContextStop, Error: want.Error}
			want.Outcome = captureOutcome(want)
			s.state.Attempts = append(s.state.Attempts, want)
			return want, err
		}
		if want.Reason != "" {
			want.Outcome = "unqueried"
			s.state.Attempts = append(s.state.Attempts, want)
			return want, nil
		}
		want.Attempted = true
		requestCtx := ctx
		cancel := func() {}
		if s.invocation.Scope.Limits.RequestTimeout > 0 {
			requestCtx, cancel = context.WithTimeout(ctx, s.invocation.Scope.Limits.RequestTimeout)
		}
		raw, err := client.RequestResult(requestCtx, want.Method, json.RawMessage(want.Params))
		cancel()
		want.Result = append([]byte(nil), raw...)
		if err != nil {
			want.ContextStop = captureStop(err)
			if want.ContextStop != "" {
				s.state.ContextBoundary = &CaptureStopBoundary{ID: want.ID, Attempted: true, ContextStop: want.ContextStop, Error: err.Error()}
			}
			want.Error = err.Error()
			var rpc *jsonrpc.Error
			if errors.As(err, &rpc) {
				code := rpc.Code
				want.ErrorCode = &code
				want.Fatal = code == -32800 || code == -32802
			} else {
				want.Fatal = true
			}
		}
		want.Outcome = captureOutcome(want)
		s.state.Attempts = append(s.state.Attempts, want)
		if want.Fatal {
			return want, err
		}
		return want, nil
	}
	s.state.Phase = "querying"
	err = captureRecursiveWalk(s.invocation, &s.state, next, s.captureResolve(ctx, client))
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		s.state.Phase = "queried"
	}
	return err
}

func (s *CaptureSession) Finish(err error) CaptureResult {
	if s == nil {
		return CaptureResult{}
	}
	if s.finished != nil {
		return *s.finished
	}
	err = s.finishGit(err)
	s.state.FinalContextStops = captureStops(errors.Join(s.stopError, err))
	if err == nil {
		err = s.stopError
	}
	if err != nil {
		s.state.Failure = err.Error()
		if stop := captureStop(err); stop != "" && s.state.ContextStop == "" {
			s.state.ContextStop = stop
			s.stopError = err
		}
	}
	if s.invocation.Refusal != "" && s.state.Failure == "" {
		s.state.Failure = s.invocation.Refusal
	}
	inv, _ := json.Marshal(s.invocation)
	state, _ := json.Marshal(s.state)
	result := CaptureResult{inv, state}
	s.finished = &result
	return result
}

func captureOutcome(a CaptureAttempt) string {
	if a.ContextStop != "" {
		return "canceled"
	}
	if a.Reason != "" {
		return "unqueried"
	}
	if a.Error != "" {
		if a.ErrorCode != nil && (*a.ErrorCode == -32800 || *a.ErrorCode == -32802) {
			return "canceled"
		}
		if a.Fatal {
			return "fatal"
		}
		return "rpc-error"
	}
	if err := captureWire(a.Method, a.Result); err != nil {
		return "invalid-result"
	}
	var items []json.RawMessage
	if bytes.Equal(bytes.TrimSpace(a.Result), []byte("null")) {
		return "empty"
	}
	if json.Unmarshal(a.Result, &items) == nil && len(items) == 0 {
		return "empty"
	}
	return "nonempty"
}

// ValidatePreparedCaptureInvocation validates the shape and bindings of a successful
// detached preparation. It performs no I/O, creates no execution observations and
// does not verify source contents or the current workspace. It grants no dispatch
// authority; the caller must separately validate its retained intent.
func ValidatePreparedCaptureInvocation(inv CaptureInvocation) error {
	if inv.Refusal != "" || inv.GitBefore.Status != "clean" {
		return errors.New("capture: successful preparation required")
	}
	if err := captureGitInvocation(inv); err != nil {
		return err
	}
	return captureInvocation(inv)
}

// captureInvocation is shared by successful preparation admission and replay.
// Refused preparations may retain partial selections; their failure and absence
// of execution evidence are checked separately by ReplayCapture.
func captureInvocation(inv CaptureInvocation) error {
	if inv.Version != CaptureVersion {
		return errors.New("capture: unsupported capture version (v3 required; incompatible carriers are not migrated)")
	}
	if inv.Plan == nil {
		if inv.Scope.DownDepth != 0 || inv.Scope.UpDepth != 0 || len(inv.Scope.ExplorationRoots) != 0 {
			return errors.New("capture: recursive scope without plan")
		}
	} else if inv.Scope.DownDepth != inv.Plan.DownDepth || inv.Scope.UpDepth != inv.Plan.UpDepth || !slices.Equal(inv.Scope.ExplorationRoots, inv.Plan.ExplorationRoots) {
		return errors.New("capture: recursive plan/scope mismatch")
	}
	if err := captureScope(inv); err != nil {
		return err
	}
	if inv.Scope.Limits.MaxRequests != nil && *inv.Scope.Limits.MaxRequests < 0 && inv.Refusal == "" {
		return errors.New("capture: negative request budget")
	}
	if err := ValidateExplorationPolicy(inv.Scope); err != nil {
		return err
	}
	if err := validateLanguagePolicy(inv.Scope.LanguagePolicy, inv.Files); err != nil {
		return err
	}
	selected, err := censusacquisition.SelectedSourceFiles(inv.Scope.Workspace, inv.Files, inv.Scope.Filters)
	if err != nil {
		return err
	}
	if len(selected) != len(inv.Sources) && inv.Refusal == "" {
		return errors.New("capture: missing selected source")
	}
	for i, s := range inv.Sources {
		if s.RetentionError != "" && inv.Refusal == "" {
			return errors.New("capture: retention failure without failed preparation")
		}
		if i >= len(selected) || !reflect.DeepEqual(s.File, selected[i]) || (s.Object == nil) != (s.RetentionError != "") {
			return errors.New("capture: source correspondence")
		}
		if s.Object != nil && !captureDigest(s.Object.Digest) {
			return errors.New("capture: invalid source identity")
		}
	}
	if inv.Plan != nil {
		raw, _ := json.Marshal(inv.Plan)
		if _, err := DecodeCapturePlan(raw); err != nil {
			return err
		}
		for qi, q := range inv.Plan.Queries {
			matched := false
			for _, s := range inv.Sources {
				if len(s.PositionChecks) != len(inv.Plan.Queries) {
					return errors.New("capture: coordinate receipt count")
				}
				binding := s.File.Path == q.Path && s.Object != nil && s.Object.Digest == q.Digest && s.Object.ByteLength == q.ByteLength
				if s.PositionChecks[qi] && !binding {
					return errors.New("capture: position receipt outside source binding")
				}
				if binding && s.PositionChecks[qi] {
					matched = true
				}
			}
			if !matched && inv.Refusal == "" {
				return errors.New("capture: plan binding")
			}
		}
	}
	return nil
}

// ReplayCapture re-derives exact expected traffic, dependency IDs, original item
// parameters and method outcomes without reading source bodies or a workspace.
// It does not authenticate origin or verify source-content position receipts.
func ReplayCapture(invRaw, stateRaw []byte) (CaptureInvocation, CaptureState, error) {
	var inv CaptureInvocation
	var state CaptureState
	fail := func(e error) (CaptureInvocation, CaptureState, error) { return inv, state, e }
	if err := captureDecode(invRaw, &inv); err != nil {
		return fail(err)
	}
	if inv.Version != CaptureVersion {
		return fail(errors.New("capture: unsupported capture version (v3 required; incompatible carriers are not migrated)"))
	}
	if err := captureDecode(stateRaw, &state); err != nil {
		return fail(err)
	}
	canonicalInv, _ := json.Marshal(inv)
	canonicalState, _ := json.Marshal(state)
	if !bytes.Equal(invRaw, canonicalInv) || !bytes.Equal(stateRaw, canonicalState) {
		return fail(errors.New("capture: noncanonical internal admission record"))
	}
	if err := captureGitCorrespondence(inv, state); err != nil {
		return fail(err)
	}
	if err := captureValidateSupport(inv, state); err != nil {
		return fail(err)
	}
	if err := captureInvocation(inv); err != nil {
		return fail(err)
	}
	if state.Phase != "querying" && state.Phase != "queried" && (len(state.Traversals) != 0 || len(state.Anchors) != 0 || len(state.SupportSources) != 0) {
		return fail(errors.New("capture: recursive evidence outside query phase"))
	}
	if state.ContextBoundary != nil && (state.ContextStop == "" || state.Phase != "querying") {
		return fail(errors.New("capture: context boundary outside stopped query"))
	}
	if !captureValidStops(state.FinalContextStops) || len(state.FinalContextStops) != 0 && (state.Failure == "" || state.ContextStop == "") {
		return fail(errors.New("capture: invalid final context causes"))
	}
	if !state.ContextStop.valid() || state.ContextStop != "" && state.Failure == "" {
		return fail(errors.New("capture: context stop without failure"))
	}
	if state.ContextStop != "" && !slices.Contains(state.FinalContextStops, state.ContextStop) {
		return fail(errors.New("capture: execution stop absent from final context causes"))
	}
	for _, s := range inv.Sources {
		if s.RetentionError != "" && state.Failure == "" {
			return fail(errors.New("capture: retention failure without failed preparation"))
		}
	}
	if inv.Refusal != "" {
		if !captureUnstarted(state) {
			return fail(errors.New("capture: refusal has initialization evidence"))
		}
		if state.Phase != "" {
			return fail(errors.New("capture: refusal phase"))
		}
		if state.Failure == "" || len(state.Attempts) != 0 || len(state.Initialization.Params) != 0 || len(state.OpenErrors) != 0 || len(state.OpenAttempted) != 0 {
			return fail(errors.New("capture: refusal dispatched"))
		}
		return inv, state, nil
	}
	if len(state.Initialization.Params) == 0 {
		if !captureUnstarted(state) {
			return fail(errors.New("capture: unstarted initialization has evidence"))
		}
		if state.Phase != "" {
			return fail(errors.New("capture: missing initialization phase"))
		}
		if state.Failure == "" || len(state.Attempts) != 0 || len(state.OpenErrors) != 0 || len(state.OpenAttempted) != 0 {
			return fail(errors.New("capture: missing initialization"))
		}
		return inv, state, nil
	}
	var params lsp.InitializeParams
	if err := captureDecode(state.Initialization.Params, &params); err != nil {
		return fail(err)
	}
	// The exact params are separately retained; validate the authoritative scope
	// and UTF-16 offer rather than consulting any current provider configuration.
	var offer struct {
		General struct {
			PositionEncodings []string `json:"positionEncodings"`
		} `json:"general"`
	}
	caps, _ := json.Marshal(params.Capabilities)
	_ = json.Unmarshal(caps, &offer)
	if params.RootURI != fileuri.FromPath(inv.Scope.Workspace) || !reflect.DeepEqual(offer.General.PositionEncodings, []string{"utf-16"}) {
		return fail(errors.New("capture: initialization params mismatch"))
	}
	enc, basis := CaptureEncoding(state.Initialization.Result)
	if enc != state.Encoding || basis != state.EncodingBasis {
		return fail(errors.New("capture: encoding mismatch"))
	}
	init := state.Initialization
	if err := captureInitializationCorrespondence(init); err != nil {
		return fail(err)
	}
	if init.RequestError != "" || init.DecodeError != "" || !init.NotificationAttempted || init.NotificationError != "" {
		if state.Phase != "initialization" {
			return fail(errors.New("capture: failed initialization phase"))
		}
		if state.Failure == "" || len(state.Attempts) != 0 || len(state.OpenErrors) != 0 || len(state.OpenAttempted) != 0 {
			return fail(errors.New("capture: failed initialization queried"))
		}
		return inv, state, nil
	}
	if len(state.OpenErrors) != len(inv.Sources) || len(state.OpenAttempted) != len(inv.Sources) {
		return fail(errors.New("capture: supply count"))
	}
	for i, e := range state.OpenErrors {
		if e == "" && (!state.OpenAttempted[i] || inv.Sources[i].Object == nil) {
			return fail(errors.New("capture: supply success without attempt/source"))
		}
		if e == "source-not-retained" && (state.OpenAttempted[i] || inv.Sources[i].Object != nil) {
			return fail(errors.New("capture: retention/supply contradiction"))
		}
		if e != "" && e != "source-not-retained" && state.Failure == "" {
			return fail(errors.New("capture: fatal supply reported success"))
		}
	}
	if state.Phase == "supply" {
		stopped := false
		for i, source := range inv.Sources {
			e := state.OpenErrors[i]
			if stopped {
				if state.OpenAttempted[i] || e != "not-attempted" {
					return fail(errors.New("capture: supply continued after fatal failure"))
				}
				continue
			}
			if source.Object == nil && e == "source-not-retained" {
				continue
			}
			if e == "not-attempted" || e == "source-not-retained" {
				return fail(errors.New("capture: supply stop lacks failing observation"))
			}
			if e != "" {
				stopped = true
			}
		}
		if !stopped {
			return fail(errors.New("capture: supply failure without failing observation"))
		}
		if len(state.Attempts) != 0 || state.Failure == "" {
			return fail(errors.New("capture: incomplete supply queried"))
		}
		return inv, state, nil
	}
	if state.Phase != "querying" && state.Phase != "queried" {
		return fail(errors.New("capture: invalid phase"))
	}
	for i, e := range state.OpenErrors {
		if inv.Sources[i].Object != nil && e != "" {
			return fail(errors.New("capture: queried after failed supply"))
		}
	}
	n := 0
	derived := state
	derived.Traversals = nil
	anchorIndex := 0
	resolver := captureReplayResolver(inv, state, &anchorIndex)
	err := captureRecursiveWalk(inv, &derived, func(want CaptureAttempt) (CaptureAttempt, error) {
		if n >= len(state.Attempts) {
			return want, errors.New("capture: missing observation")
		}
		got := state.Attempts[n]
		n++
		expected := want
		expected.Attempted = want.Reason == ""
		if got.ContextStop != "" && !got.Attempted {
			expected.Attempted = false
		}
		expected.ContextStop = got.ContextStop
		expected.Result = got.Result
		expected.Error = got.Error
		expected.ErrorCode = got.ErrorCode
		expected.Fatal = got.Fatal
		expected.Outcome = captureOutcome(expected)
		if !reflect.DeepEqual(expected, got) {
			return got, errors.New("capture: observation correspondence")
		}
		if got.ContextStop != "" && (state.ContextBoundary == nil || state.ContextBoundary.ID != got.ID || state.ContextBoundary.Attempted != got.Attempted || state.ContextBoundary.ContextStop != got.ContextStop || state.ContextBoundary.Error != got.Error) {
			return got, errors.New("capture: changed context-stop attempt boundary")
		}
		if !got.ContextStop.valid() || got.ContextStop != "" && (got.Error == "" || got.ErrorCode != nil || !got.Fatal || state.ContextStop != got.ContextStop) {
			return got, errors.New("capture: invalid context stop correspondence")
		}
		if got.Error != "" && len(got.Result) != 0 {
			return got, errors.New("capture: simultaneous result and error")
		}
		if got.Reason != "" && (got.Attempted || len(got.Result) != 0 || got.ErrorCode != nil || got.ContextStop == "" && (got.Error != "" || got.Fatal)) {
			return got, errors.New("capture: unqueried has result")
		}
		expectedFatal := got.ErrorCode == nil || got.ErrorCode != nil && (*got.ErrorCode == -32800 || *got.ErrorCode == -32802)
		if got.Error == "" && (got.ErrorCode != nil || got.Fatal) || got.Error != "" && got.Fatal != expectedFatal {
			return got, errors.New("capture: error classification")
		}
		if got.Fatal {
			return got, errCaptureFatal
		}
		return got, nil
	}, resolver)
	if !captureSameJSON(derived.Traversals, state.Traversals) || anchorIndex != len(state.Anchors) {
		return fail(errors.New("capture: traversal/admission correspondence"))
	}
	if errors.Is(err, errCaptureFatal) && state.Failure != "" && state.Phase == "querying" {
		err = nil
	} else if state.Phase != "queried" && !(state.Phase == "querying" && err == nil && state.ContextStop != "") {
		return fail(errors.New("capture: query termination mismatch"))
	}
	if err != nil {
		return fail(err)
	}
	if state.ContextBoundary != nil && (n == 0 || state.Attempts[n-1].ContextStop == "") {
		return fail(errors.New("capture: context boundary without final stopped observation"))
	}
	if n != len(state.Attempts) {
		return fail(errors.New("capture: surplus observation"))
	}
	return inv, state, nil
}

var errCaptureFatal = errors.New("capture: fatal observation")
