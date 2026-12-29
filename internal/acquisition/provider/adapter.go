package provider

import (
	context "context"
	sha256 "crypto/sha256"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	acquisition "lsp-trace/internal/acquisition"
	censusacquisition "lsp-trace/internal/censusacquisition"
	jsonrpc "lsp-trace/internal/jsonrpc"
	lsp "lsp-trace/internal/lsp"
	"lsp-trace/internal/scopejob"
	source "lsp-trace/internal/source"
	os "os"
	filepath "path/filepath"
	reflect "reflect"
)

// Scope selects source files and finite relation depths. Context is a caller
// label, not a managed-session grant. Limits and Traversal are existing executor
// settings, not product-scope declarations or inventory quotas. Reaching them
// never authorizes dropping source members or claiming whole-root completion.
// Resolution grouping is owned internally by the acquisition executor; callers
// submit the entire logical scope and never split its discovered denominator.
type Scope struct {
	LanguagePolicy     *scopejob.LanguagePolicy `json:",omitempty"`
	Workspace          string
	Roots              []string
	ExplorationRoots   []string `json:",omitempty"` // Explicit execution envelope; never discovery seeds.
	PrunedDirectories  []string `json:",omitempty"`
	Filters            censusacquisition.Filters
	Context            acquisition.AcquisitionContext
	DownDepth, UpDepth int
	Limits             acquisition.Limits
	Traversal          source.Limits
}

type Source struct {
	Kind                          string `json:",omitempty"` // Empty: selected relative path; returned source: strict absolute URI-path descriptor.
	Path, URI, LanguageID, Digest string
	Content                       []byte
}

// Observation records the exact result token returned by RequestResult (without
// re-marshaling). Params are the submitted JSON parameters, not original wire
// bytes. ID is a run-local evidence link, never a JSON-RPC transport request ID.
// Error is a client-observed error, not an original error-envelope observation.
type Observation struct {
	ReturnedSources   []ResultSourceReceipt `json:",omitempty"`
	ID, Phase, Method string
	Params, Result    json.RawMessage
	Digest, Error     string
	ErrorCode         *int
	ContextStop       acquisition.ContextStopCause `json:",omitempty"`
}

// Evidence is an in-memory result. Its private invocation snapshot binds the
// actual enumerator inputs/output and scheduler request, including settings.
// It is not an authenticated or portable carrier; JSON copies cannot recreate
// this binding. Validate does not re-enumerate a possibly changed filesystem.
type Evidence struct {
	BindingVersion string `json:",omitempty"`
	invocation     *invocationBinding
	Scope          Scope
	Files          []censusacquisition.SourceFile
	Discovery      censusacquisition.Discovery
	Sources        []Source
	Observations   []Observation
	Execution      acquisition.MixedExecutionResult
	Failure        string // terminal acquisition error; partial observations remain available
}

// Complete is bounded to the selected source scope and requested relation depths.
func (e Evidence) Complete() bool {
	return e.Failure == "" && e.Discovery.Complete && e.Execution.AcquisitionComplete && e.Validate() == nil
}

func digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

// Acquire does not start, initialize, close or concurrently use client. The
// caller must exclusively own its document lifecycle for this run and arrange
// transport shutdown if a write fails or blocks. No goroutines are created here.
// Successful returns have passed Validate; provider failures remain evidence,
// while cancellation returns partial evidence AND the caller's context error.
func Acquire(ctx context.Context, client *lsp.Client, scope Scope) (out Evidence, err error) {
	scope = cloneScope(scope)
	out = Evidence{BindingVersion: ResultSourceVersion, Scope: cloneScope(scope), invocation: &invocationBinding{}}
	defer func() {
		if err != nil {
			out.Failure = err.Error()
		}
	}()
	if ctx == nil || client == nil {
		return out, errors.New("context and initialized client required")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if scope.DownDepth < 0 || scope.UpDepth < 0 {
		return out, errors.New("depth must be nonnegative")
	}
	// Capture the exact inputs used below, not reconstructed claims at return.
	input, err := json.Marshal(scope)
	if err != nil {
		return out, err
	}
	out.invocation.scope = string(input)
	if err := ValidateExplorationPolicy(scope); err != nil {
		return out, err
	}
	files, err := censusacquisition.EnumerateWorkspaceUnbounded(ctx, scope.Workspace, scope.Roots, source.LanguageID, scope.Filters, scope.PrunedDirectories...)
	if err != nil {
		return out, err
	}
	out.Files = files
	if err = applyLanguagePolicy(scope.LanguagePolicy, files); err != nil {
		raw, marshalErr := json.Marshal(files)
		out.invocation.files = string(raw)
		return out, errors.Join(err, marshalErr)
	}
	output, err := json.Marshal(files)
	if err != nil {
		return out, err
	}
	out.invocation.files = string(output) // only a successfully returned enumeration
	out.Files = files
	selected, err := censusacquisition.SelectedSourceFiles(scope.Workspace, files, out.Scope.Filters)
	if err != nil {
		return out, err
	}
	if err := rejectSourceAliases(ctx, scope.Workspace, selected); err != nil {
		return out, err
	}
	owner := &owner{client: client, out: &out, files: map[string]censusacquisition.SourceFile{}, sources: map[string]Source{}, slots: map[string]*slot{}}
	for _, f := range selected {
		owner.files[f.URI] = f
	}
	dc := &discoveryClient{owner: owner}
	out.Discovery, err = (censusacquisition.DiscoveryAdapter{Workspace: scope.Workspace, Filters: out.Scope.Filters, Files: censusacquisition.StaticFiles(files), Supplier: owner, Client: dc}).DiscoverUnbounded(ctx, censusacquisition.SessionIdentity{SessionID: scope.Context.SessionID, Generation: scope.Context.Generation})
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if err != nil {
		return out, err
	}
	if len(out.Discovery.Targets) == 0 {
		return out, errors.New("provider acquisition requires discovered targets")
	}
	request := acquisition.Request{Mode: acquisition.Slice, RootTraversalPolicy: acquisition.CensusFrontiersV1, CompletionPolicy: acquisition.CensusEvidenceV1, Context: scope.Context, Limits: scope.Limits}
	for i, t := range out.Discovery.Targets {
		line, col := t.SelectionRange.Start.Line, t.SelectionRange.Start.Character
		target := acquisition.Target{ID: fmt.Sprintf("selected-%d", t.CensusOrdinal), Locator: acquisition.Locator{URI: t.URI, LanguageID: t.LanguageID, Line: &line, Character: &col}, DownDepth: scope.DownDepth, UpDepth: scope.UpDepth}
		if i == 0 {
			target.ID = "root"
			request.Root = target
		} else {
			request.RequiredTargets = append(request.RequiredTargets, target)
		}
	}
	actualRequest, err := json.Marshal(request)
	if err != nil {
		return out, err
	}
	out.invocation.request = string(actualRequest)
	out.Execution, err = acquisition.AcquireMixedScopeWithBoundary(ctx, request, owner)
	if ctx.Err() != nil {
		return out, errors.Join(err, ctx.Err())
	}
	if err != nil {
		return out, err
	}
	if err = out.Validate(); err != nil {
		return out, fmt.Errorf("provider evidence: %w", err)
	}
	return out, nil
}

type owner struct {
	client  *lsp.Client
	out     *Evidence
	files   map[string]censusacquisition.SourceFile
	sources map[string]Source
	opened  map[string]bool // successful selected DidOpen, never implied by captured bytes
	slots   map[string]*slot
	next    int
}

type slot struct {
	op      acquisition.ScheduledOperation
	binding acquisition.OperationBinding
	result  *acquisition.OperationResult
}

type native func(context.Context) acquisition.OperationResult

func (f native) Execute(ctx context.Context) acquisition.OperationResult { return f(ctx) }

func (o *owner) Supply(ctx context.Context, f censusacquisition.SourceFile) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	admitted, err := queryAdmission(o.out.Scope, o.files, "execution", f.URI)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(admitted, f) {
		return errors.New("OUTSIDE_SOURCE_SCOPE")
	}
	_, selected := o.files[f.URI]
	prior, captured := o.sources[f.URI]
	if !selected && (!captured || prior.Kind != returnedSourceKind) {
		return errors.New("RETURNED_SOURCE_REQUIRED")
	}
	if o.opened[f.URI] {
		return nil
	}
	path := filepath.Join(o.out.Scope.Workspace, filepath.FromSlash(f.Path))
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	workspace, err := filepath.EvalSymlinks(o.out.Scope.Workspace)
	if err != nil {
		return err
	}
	if resolved != filepath.Join(workspace, filepath.FromSlash(f.Path)) {
		return errors.New("source symlink changed")
	}
	content, _, err := readStableSource(ctx, resolved, nil)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// Returned capture is not a selected supply. Re-read before opening and
	// refuse a revision/language change instead of overwriting prior evidence.
	if prior, ok := o.sources[f.URI]; ok && (prior.Digest != digest(content) || prior.LanguageID != f.LanguageID) {
		return errors.New("SOURCE_CHANGED")
	}
	if err = o.client.DidOpen(f.URI, f.LanguageID, string(content)); err != nil {
		return err
	}
	s := Source{Path: f.Path, URI: f.URI, LanguageID: f.LanguageID, Digest: digest(content), Content: content}
	if !selected {
		// Preserve the absolute returned descriptor and its causal receipt. A
		// BEFORE_QUERY supply does not promote context into discovery selection.
		s = prior
	}
	if o.sources == nil {
		o.sources = map[string]Source{}
	}
	o.sources[f.URI] = s
	if captured {
		// One content identity per URI; earlier AFTER_RESULT receipts keep their
		// original absolute descriptor. This row records the later selected supply.
		for i := range o.out.Sources {
			if o.out.Sources[i].URI == f.URI {
				o.out.Sources[i] = s
				break
			}
		}
	} else {
		o.out.Sources = append(o.out.Sources, s)
	}
	if o.opened == nil {
		o.opened = map[string]bool{}
	}
	o.opened[f.URI] = true
	return ctx.Err()
}

func (o *owner) query(ctx context.Context, phase, id, method string, params json.RawMessage) (acquisition.OperationValue, error) {
	raw, err := o.client.RequestResult(ctx, method, params)
	ob := Observation{ID: id, Phase: phase, Method: method, Params: append(json.RawMessage(nil), params...), Result: append(json.RawMessage(nil), raw...), Digest: digest(raw)}
	var value acquisition.OperationValue
	if err == nil {
		value, err = acquisition.DecodeOperationPayload(method, raw)
	}
	if err != nil {
		ob.Error = err.Error()
		_, ob.ContextStop = acquisition.ContextStop(err)
		var server *jsonrpc.Error
		if errors.As(err, &server) {
			code := server.Code
			ob.ErrorCode = &code
		}
	}
	if err == nil && o.out.BindingVersion == ResultSourceVersion {
		ob.ReturnedSources = o.captureReturned(ctx, ob, value)
	}
	o.out.Observations = append(o.out.Observations, ob)
	return value, err
}

type discoveryClient struct{ owner *owner }

func (d *discoveryClient) SupportsDocumentSymbols() bool {
	return d.owner.client.SupportsDocumentSymbols()
}

func (d *discoveryClient) SupportsCallHierarchy() bool { return d.owner.client.SupportsCallHierarchy() }

func (d *discoveryClient) query(ctx context.Context, m string, p any) (acquisition.OperationValue, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return acquisition.OperationValue{}, err
	}
	return d.owner.query(ctx, "discovery", fmt.Sprintf("discovery-%d", len(d.owner.out.Observations)), m, raw)
}

func (d *discoveryClient) DocumentSymbols(ctx context.Context, p lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	v, e := d.query(ctx, "textDocument/documentSymbol", p)
	if e != nil {
		return nil, e
	}
	return *v.Symbols, nil
}

func (d *discoveryClient) PrepareCallHierarchy(ctx context.Context, p lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	v, e := d.query(ctx, "textDocument/prepareCallHierarchy", p)
	if e != nil {
		return nil, e
	}
	return *v.Prepared, nil
}

func (o *owner) Reserve(ctx context.Context, op acquisition.ScheduledOperation) (acquisition.OperationAdmission, error) {
	if err := ctx.Err(); err != nil {
		return acquisition.OperationAdmission{}, err
	}
	o.next++
	use := fmt.Sprintf("use-%d", o.next)
	key := op.Method + "\x00" + string(op.Params)
	if s := o.slots[key]; s != nil {
		if s.result == nil {
			return acquisition.OperationAdmission{}, errors.New("operation already in flight")
		}
		r := *s.result
		b := s.binding
		b.UseID = use
		b.Disposition = acquisition.OperationReused
		if r.Outcome != "SUCCESS" {
			b.Disposition = acquisition.OperationSpent
		}
		return acquisition.OperationAdmission{Binding: b, Completed: &r}, nil
	}
	b := acquisition.OperationBinding{ExecutionID: fmt.Sprintf("execution-%d", o.next), UseID: use, Disposition: acquisition.OperationIssued}
	s := &slot{op: op, binding: b}
	o.slots[key] = s
	return acquisition.OperationAdmission{Binding: b, Native: native(func(ctx context.Context) acquisition.OperationResult {
		if s.result != nil {
			return acquisition.OperationResult{Outcome: "FAILED", Reason: "operation already executed"}
		}
		r := o.execute(ctx, op, b.ExecutionID)
		s.result = &r
		return r
	})}, nil
}

func (o *owner) execute(ctx context.Context, op acquisition.ScheduledOperation, id string) acquisition.OperationResult {
	r := acquisition.OperationResult{Outcome: "SUCCESS", CaptureComplete: true}
	var address struct {
		URI          string                     `json:"uri"`
		TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
		Item         *lsp.CallHierarchyItem     `json:"item"`
	}
	err := json.Unmarshal(op.Params, &address)
	uri := address.URI
	if address.TextDocument.URI != "" {
		uri = address.TextDocument.URI
	}
	if address.Item != nil {
		uri = address.Item.URI
	}
	ob := Observation{ID: id, Phase: "execution", Method: op.Method, Params: append(json.RawMessage(nil), op.Params...)}
	var file censusacquisition.SourceFile
	if err == nil {
		file, err = queryAdmission(o.out.Scope, o.files, "execution", uri)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		if _, selected := o.files[uri]; !selected {
			// Even call-hierarchy queries must not follow filesystem aliases.
			local := filepath.Join(o.out.Scope.Workspace, filepath.FromSlash(file.Path))
			resolved, resolveErr := filepath.EvalSymlinks(local)
			if resolveErr != nil {
				err = resolveErr
			} else if resolved != local {
				err = errors.New("SOURCE_ALIAS")
			}
		}
	}
	if err == nil && op.Method == "source/prepareDocument" {
		err = o.Supply(ctx, file)
		if err == nil {
			s := o.sources[uri]
			current, e := os.ReadFile(filepath.Join(o.out.Scope.Workspace, filepath.FromSlash(file.Path)))
			if e != nil {
				err = e
			} else if digest(current) != s.Digest {
				err = errors.New("source changed since discovery")
			}
			if err == nil {
				raw, _ := json.Marshal(s)
				r.Value.Supply = &acquisition.Supply{URI: uri, LanguageID: s.LanguageID, Observation: raw}
				ob.Result = raw
			}
		}
	} else if err == nil {
		index := len(o.out.Observations)
		r.Value, err = o.query(ctx, "execution", id, op.Method, op.Params)
		ob = o.out.Observations[index]
		o.out.Observations = o.out.Observations[:index]
	}
	if err != nil {
		r.Outcome = "FAILED"
		if outcome, cause := acquisition.ContextStop(err); cause != "" {
			r.Outcome = outcome
			r.ContextStop = cause
			ob.ContextStop = cause
		}
		r.Reason = err.Error()
		r.CaptureComplete = false
		r.Value = acquisition.OperationValue{}
		ob.Error = err.Error()
	}
	ob.Digest = digest(ob.Result)
	o.out.Observations = append(o.out.Observations, ob)
	r.ResponseBytes = len(ob.Result)
	r.EvidenceBytes = len(op.Params) + len(ob.Result)
	return r
}

// Validate checks source identity/digests and exact payload-to-operation binding,
// then replays existing discovery and scheduling without a provider and compares
// their results. This is functional correspondence, not authenticated origin or
// validation of any native frame carrier. Discovery remains provider-reported.
func (e Evidence) Validate() error {
	if err := e.validateInvocation(); err != nil {
		return err
	}
	return e.validateContents()
}

func (e Evidence) validateContents() error { return e.validateContentsWith(embeddedSourceValidation{}) }

func (e Evidence) validateContentsWith(sourceCheck sourceValidation) error {
	if err := validateLanguagePolicy(e.Scope.LanguagePolicy, e.Files); err != nil {
		return err
	}
	if err := e.validateReturnedSources(sourceCheck); err != nil {
		return err
	}
	if !reflect.DeepEqual(e.Scope.Limits, e.Execution.Request.Limits) || e.Discovery.Session.SessionID != e.Scope.Context.SessionID || e.Discovery.Session.Generation != e.Scope.Context.Generation {
		return errors.New("recorded scope settings mismatch")
	}
	if err := e.Discovery.Accounting.Validate(); err != nil {
		return err
	}
	selected, err := censusacquisition.SelectedSourceFiles(e.Scope.Workspace, e.Files, e.Scope.Filters)
	if err != nil {
		return err
	}
	allowed := map[string]censusacquisition.SourceFile{}
	for _, f := range selected {
		allowed[f.URI] = f
	}
	if e.Execution.Request.Context != e.Scope.Context {
		return errors.New("context mismatch")
	}
	sources := map[string]Source{}
	for _, s := range e.Sources {
		f, ok := allowed[s.URI]
		if s.Kind != returnedSourceKind && (!ok || f.Path != s.Path || f.LanguageID != s.LanguageID) {
			return errors.New("source identity mismatch")
		}
		if sourceCheck.source(s) != nil || sources[s.URI].URI != "" {
			return errors.New("source digest or duplicate")
		}
		sources[s.URI] = s
	}
	if len(e.Discovery.Targets) != len(e.Execution.Targets) {
		return errors.New("selected target count")
	}
	for i, t := range e.Discovery.Targets {
		if sources[t.URI].URI == "" {
			return errors.New("selected source absent")
		}
		a := e.Execution.Targets[i].Requested
		id := fmt.Sprintf("selected-%d", t.CensusOrdinal)
		if i == 0 {
			id = "root"
		}
		if a.ID != id || a.Locator.URI != t.URI || a.Locator.Line == nil || *a.Locator.Line != t.SelectionRange.Start.Line || a.Locator.Character == nil || *a.Locator.Character != t.SelectionRange.Start.Character || a.DownDepth != e.Scope.DownDepth || a.UpDepth != e.Scope.UpDepth {
			return errors.New("selected target mismatch")
		}
	}
	observations := map[string]Observation{}
	for _, o := range e.Observations {
		if o.Digest != digest(o.Result) || observations[o.ID].ID != "" {
			return errors.New("payload digest or duplicate")
		}
		if o.Error == "" && o.Method != "source/prepareDocument" {
			if _, err := acquisition.DecodeOperationPayload(o.Method, o.Result); err != nil {
				return err
			}
		}
		observations[o.ID] = o
	}
	used := map[string]bool{}
	events := append([]acquisition.OperationEvent(nil), e.Execution.Operations...)
	for index, event := range events {
		used[event.Result.Binding.ExecutionID] = true
		o, ok := observations[event.Result.Binding.ExecutionID]
		if !ok {
			return errors.New("operation observation missing")
		}
		if o.Phase != "execution" || o.Method != event.Scheduled.Method || string(o.Params) != string(event.Scheduled.Params) {
			return errors.New("operation payload binding")
		}
		if event.Result.Outcome == "SUCCESS" {
			var v acquisition.OperationValue
			if o.Method == "source/prepareDocument" {
				var err error
				v, err = sourceCheck.supply(o, sources)
				if err != nil {
					return err
				}
			} else {
				var err error
				v, err = acquisition.DecodeOperationPayload(o.Method, o.Result)
				if err != nil {
					return err
				}
			}
			if o.Error != "" || !equalJSON(v, event.Result.Value) {
				return errors.New("typed result mismatch")
			}
			// Re-derive nonserialized parser state from the original payload, not
			// from a private execution capability or a caller-authored graph.
			events[index].Result.Value = v
		} else if o.Error == "" || o.Error != event.Result.Reason || o.ContextStop != event.Result.ContextStop {
			return errors.New("failure mismatch")
		}
	}
	discovery := censusacquisition.RetainedDiscovery{Workspace: e.Scope.Workspace, Session: e.Discovery.Session, Filters: e.Scope.Filters, Files: e.Files}
	for _, s := range e.Sources {
		if s.Kind == "" {
			discovery.Sources = append(discovery.Sources, allowed[s.URI])
		}
	}
	for _, o := range e.Observations {
		if o.Phase == "discovery" {
			discovery.Observations = append(discovery.Observations, censusacquisition.RetainedDiscoveryObservation{Method: o.Method, Params: o.Params, Result: o.Result, Error: o.Error, ErrorCode: o.ErrorCode})
		} else if o.Phase != "execution" || !used[o.ID] {
			return errors.New("unbound observation")
		}
	}
	d, err := censusacquisition.ReplayDiscovery(discovery)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(d, e.Discovery) {
		return errors.New("discovery replay mismatch")
	}
	replay := &replay{events: events}
	got, err := acquisition.AcquireMixedScopeWithBoundary(context.Background(), e.Execution.Request, replay)
	if err != nil {
		return err
	}
	actual, marshalErr := marshalExecution(got)
	expected, expectedErr := marshalExecution(e.Execution)
	if marshalErr != nil || expectedErr != nil || replay.next != len(replay.events) || string(actual) != string(expected) {
		return errors.New("scheduler replay mismatch")
	}
	return nil
}

type replay struct {
	events []acquisition.OperationEvent
	next   int
}

func (r *replay) Reserve(_ context.Context, op acquisition.ScheduledOperation) (acquisition.OperationAdmission, error) {
	if r.next >= len(r.events) {
		return acquisition.OperationAdmission{}, errors.New("replay exhausted")
	}
	event := r.events[r.next]
	r.next++
	if !equalJSON(op, event.Scheduled) {
		return acquisition.OperationAdmission{}, errors.New("replay scheduled operation mismatch")
	}
	a := acquisition.OperationAdmission{Binding: event.Result.Binding}
	if a.Binding.Disposition == acquisition.OperationIssued {
		a.Native = native(func(context.Context) acquisition.OperationResult { return event.Result })
	} else {
		a.Completed = &event.Result
	}
	return a, nil
}
