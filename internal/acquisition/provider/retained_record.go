package provider

import (
	bytes "bytes"
	context "context"
	hex "encoding/hex"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	io "io"
	acquisition "lsp-trace/internal/acquisition"
	censusacquisition "lsp-trace/internal/censusacquisition"
	graph "lsp-trace/internal/graph"
	sourceobject "lsp-trace/internal/sourceobject"
	strictjson "lsp-trace/internal/strictjson"
	sg "lsp-trace/internal/structuralgrouping"
	strings "strings"
)

const RetainedRecordVersion = "lsp-trace.provider-native-references.v2"
const ResultSourceRetainedVersion = "lsp-trace.provider-native-references.v3"

// RetainedSource is a source identity, not an analyzed-version receipt.
type RetainedSource struct {
	Kind                  string `json:",omitempty"`
	Path, URI, LanguageID string
	Object                sourceobject.Identity
}

// Supply replaces the adapter-local Source JSON result, not a protocol token.
// Every other result and all protocol/request parameters remain exact objects.
type RetainedObservation struct {
	ID     string
	Params sourceobject.Identity
	Result *sourceobject.Identity `json:",omitempty"`
	Supply *RetainedSource        `json:",omitempty"`
}

type RetainedRecord struct {
	Version      string
	State        sourceobject.Identity
	Sources      []RetainedSource
	Observations []RetainedObservation
}

type RetainedLookup interface {
	Get(sourceobject.Identity) (sourceobject.Object, error)
}

type referenceInputs struct {
	Scope   *Scope
	Files   *[]censusacquisition.SourceFile
	Request *acquisition.Request
}

type referenceObservation struct {
	ReturnedSources                  []ResultSourceReceipt `json:",omitempty"`
	ID, Phase, Method, Digest, Error string
	ErrorCode                        *int
	ContextStop                      acquisition.ContextStopCause
}

// Native scheduler state is an explicit global semantic dependency. Bound event
// params/results are derived from observation refs, never stored a second time.
// Opaque provider data in this state or protocol tokens may contain snippets.
type referenceState struct {
	BindingVersion string `json:",omitempty"`
	Scope          Scope
	Files          []censusacquisition.SourceFile
	Discovery      censusacquisition.Discovery
	Sources        []RetainedSource
	Observations   []referenceObservation
	Execution      recordedExecution
	Inputs         referenceInputs
	Failure        string
}

func retainedIdentity(raw []byte) sourceobject.Identity {
	return sourceobject.Identity{Digest: digest(raw), ByteLength: uint64(len(raw))}
}

func retainedValid(id sourceobject.Identity) bool {
	if len(id.Digest) != 71 || !strings.HasPrefix(id.Digest, "sha256:") {
		return false
	}
	raw, err := hex.DecodeString(id.Digest[7:])
	return err == nil && id.Digest == "sha256:"+hex.EncodeToString(raw)
}

func decodeReference(raw []byte, out any) error {
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing reference evidence")
	}
	return nil
}

func inputValue[T any](raw []byte) (*T, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var v T
	if err := decodeReference(raw, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func sourceDescriptor(s Source) RetainedSource {
	return RetainedSource{Kind: s.Kind, Path: s.Path, URI: s.URI, LanguageID: s.LanguageID, Object: retainedIdentity(s.Content)}
}

func executionFieldsOf(e acquisition.MixedExecutionResult) recordedExecution {
	return recordedExecution{executionFields(e), recordedGraph{graphFields(e.Graph), e.Graph.Seeds, e.Graph.Tool, e.Graph.Slice}}
}

func executionFrom(s recordedExecution) acquisition.MixedExecutionResult {
	e := acquisition.MixedExecutionResult(s.executionFields)
	e.Graph = graph.Result(s.Graph.graphFields)
	e.Graph.Seeds = s.Graph.Seeds
	e.Graph.Tool = s.Graph.Tool
	e.Graph.Slice = s.Graph.Slice
	return e
}

// RetainRecord imports already validated in-memory evidence. No old envelope,
// encoded-source recipe, original-record identity, or reconstruction budget exists.
func RetainRecord(r Record) (RetainedRecord, []sourceobject.Object, error) {
	var out RetainedRecord
	if err := r.Validate(); err != nil {
		return out, nil, err
	}
	e, err := r.evidence()
	if err != nil {
		return out, nil, err
	}
	out = RetainedRecord{Version: RetainedRecordVersion, Sources: []RetainedSource{}, Observations: []RetainedObservation{}}
	if r.Version == 2 {
		out.Version = ResultSourceRetainedVersion
	}
	objects := []sourceobject.Object{}
	seen := map[sourceobject.Identity]bool{}
	put := func(raw []byte) sourceobject.Identity {
		id := retainedIdentity(raw)
		if !seen[id] {
			seen[id] = true
			objects = append(objects, sourceobject.Object{Identity: id, Bytes: bytes.Clone(raw)})
		}
		return id
	}
	byURI := map[string]RetainedSource{}
	for _, s := range r.Sources {
		ref := sourceDescriptor(s)
		put(s.Content)
		out.Sources = append(out.Sources, ref)
		byURI[s.URI] = ref
	}
	state := referenceState{BindingVersion: e.BindingVersion, Scope: r.Scope, Files: r.Files, Discovery: r.Discovery, Sources: out.Sources, Failure: r.Failure}
	state.Inputs.Scope, err = inputValue[Scope](r.Inputs.Scope)
	if err != nil {
		return out, nil, err
	}
	state.Inputs.Files, err = inputValue[[]censusacquisition.SourceFile](r.Inputs.Files)
	if err != nil {
		return out, nil, err
	}
	state.Inputs.Request, err = inputValue[acquisition.Request](r.Inputs.Request)
	if err != nil {
		return out, nil, err
	}
	for _, o := range r.Observations {
		ref := RetainedObservation{ID: o.ID, Params: put(o.Params)}
		meta := referenceObservation{ReturnedSources: o.ReturnedSources, ID: o.ID, Phase: o.Phase, Method: o.Method, Digest: o.Digest, Error: o.Error, ErrorCode: o.ErrorCode, ContextStop: o.ContextStop}
		if o.Method == "source/prepareDocument" && o.Error == "" {
			var s Source
			if err = json.Unmarshal(o.Result, &s); err != nil {
				return out, nil, err
			}
			supplied := sourceDescriptor(s)
			if supplied != byURI[s.URI] {
				return out, nil, errors.New("native supply identity")
			}
			ref.Supply = &supplied
			meta.Digest = "" // no claim to retain adapter-generated Source JSON bytes
		} else {
			id := put(o.Result)
			ref.Result = &id
		}
		out.Observations = append(out.Observations, ref)
		state.Observations = append(state.Observations, meta)
	}
	// Scheduler source identity is now a native source-reference observation.
	// This only replaces the adapter's local Source JSON, not opaque protocol data.
	normalize := func(s *acquisition.Supply) error {
		if s == nil {
			return nil
		}
		var original Source
		if json.Unmarshal(s.Observation, &original) != nil {
			return errors.New("native source receipt")
		}
		ref, ok := byURI[original.URI]
		if !ok || sourceDescriptor(original) != ref || s.URI != ref.URI || s.LanguageID != ref.LanguageID {
			return errors.New("native source receipt binding")
		}
		s.Observation, _ = json.Marshal(ref)
		return nil
	}
	for i := range e.Execution.Supplies {
		if err = normalize(&e.Execution.Supplies[i]); err != nil {
			return out, nil, err
		}
	}
	for i := range e.Execution.Operations {
		event := &e.Execution.Operations[i]
		if err = normalize(event.Scheduled.Source); err != nil {
			return out, nil, err
		}
		// The original Record was validated above. The native representation binds
		// these fields through ExecutionID to exact observation objects instead.
		if event.Result.Binding.ExecutionID != "" {
			event.Scheduled.Params = nil
		}
		event.Result.Value = acquisition.OperationValue{}
	}
	state.Execution = executionFieldsOf(e.Execution)
	raw, err := json.Marshal(state)
	if err != nil {
		return out, nil, err
	}
	out.State = put(raw)
	if err = AdmitRetainedRecord(out); err != nil {
		return out, nil, err
	}
	return out, objects, nil
}

// AdmitRetainedRecord is shape/binding admission only. No Gets or replay claim.
func AdmitRetainedRecord(r RetainedRecord) error {
	if (r.Version != RetainedRecordVersion && r.Version != ResultSourceRetainedVersion) || !retainedValid(r.State) {
		return errors.New("native reference version/state")
	}
	sources := map[string]RetainedSource{}
	for _, s := range r.Sources {
		if s.URI == "" || !retainedValid(s.Object) || sources[s.URI].URI != "" || s.Kind != "" && (r.Version != ResultSourceRetainedVersion || s.Kind != returnedSourceKind) {
			return errors.New("native source binding")
		}
		sources[s.URI] = s
	}
	seen := map[string]bool{}
	for _, o := range r.Observations {
		if o.ID == "" || seen[o.ID] || !retainedValid(o.Params) || (o.Result == nil) == (o.Supply == nil) {
			return errors.New("native observation reference")
		}
		seen[o.ID] = true
		if o.Result != nil && !retainedValid(*o.Result) {
			return errors.New("native result identity")
		}
		if o.Supply != nil && *o.Supply != sources[o.Supply.URI] {
			return errors.New("native supply reference")
		}
	}
	return nil
}

// GlobalReferenceObjects explicitly names the global evidence needed by current
// discovery ordering, target-denominator and scheduler replay. Source content
// is NOT a global dependency. Identical object bytes may have multiple roles.
func GlobalReferenceObjects(r RetainedRecord) ([]sourceobject.Identity, error) {
	if err := AdmitRetainedRecord(r); err != nil {
		return nil, err
	}
	out := []sourceobject.Identity{}
	seen := map[sourceobject.Identity]bool{}
	add := func(id sourceobject.Identity) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	add(r.State)
	for _, o := range r.Observations {
		add(o.Params)
		if o.Result != nil {
			add(*o.Result)
		}
	}
	return out, nil
}

func readReferenceObject(lookup RetainedLookup, id sourceobject.Identity) ([]byte, error) {
	if lookup == nil {
		return nil, errors.New("reference lookup required")
	}
	obj, err := lookup.Get(id)
	if err != nil {
		return nil, err
	}
	if obj.Identity != id || uint64(len(obj.Bytes)) != id.ByteLength || digest(obj.Bytes) != id.Digest {
		return nil, &sourceobject.Error{Code: sourceobject.CodeCorrupt}
	}
	return obj.Bytes, nil
}

type referencedSources map[string]RetainedSource

func (r referencedSources) source(s Source) error {
	ref, ok := r[s.URI]
	if !ok || ref.Kind != s.Kind || ref.Path != s.Path || ref.LanguageID != s.LanguageID || ref.Object.Digest != s.Digest || s.Content != nil {
		return errors.New("reference source identity")
	}
	return nil
}

func (r referencedSources) supply(o Observation, _ map[string]Source) (acquisition.OperationValue, error) {
	var ref RetainedSource
	if decodeReference(o.Result, &ref) != nil || r[ref.URI] != ref {
		return acquisition.OperationValue{}, errors.New("reference supply mismatch")
	}
	var address struct {
		URI string `json:"uri"`
	}
	if json.Unmarshal(o.Params, &address) != nil || address.URI != ref.URI {
		return acquisition.OperationValue{}, errors.New("reference supply request mismatch")
	}
	return acquisition.OperationValue{Supply: &acquisition.Supply{URI: ref.URI, LanguageID: ref.LanguageID, Observation: o.Result}}, nil
}

// ReferenceEvidence exists only after fresh semantic validation in this call.
// It contains no source content and is not deserializable validation authority.
type ReferenceEvidence struct {
	e       Evidence
	sources []RetainedSource
	refs    RetainedRecord
}

func (r *ReferenceEvidence) Scope() Scope { return r.e.Scope }

func (r *ReferenceEvidence) Discovery() censusacquisition.Discovery { return r.e.Discovery }

func (r *ReferenceEvidence) Sources() []RetainedSource {
	return append([]RetainedSource(nil), r.sources...)
}

func (r *ReferenceEvidence) Failure() string { return r.e.Failure }

func (r *ReferenceEvidence) Projection() acquisition.MixedExecutionResult { return r.e.Execution }

// ValidateRetained validates global semantic correspondence, NOT source bytes.
// Exact protocol tokens are object-verified; the shared validators rederive
// discovery and scheduler results. Partial acquisitions remain locally checked
// partial observations and cannot authorize assignments.
func ValidateRetained(p RetainedRecord, lookup RetainedLookup) (*ReferenceEvidence, error) {
	if err := AdmitRetainedRecord(p); err != nil {
		return nil, err
	}
	cache := map[sourceobject.Identity][]byte{}
	get := func(id sourceobject.Identity) ([]byte, error) {
		if raw, ok := cache[id]; ok {
			return raw, nil
		}
		raw, err := readReferenceObject(lookup, id)
		if err == nil {
			cache[id] = raw
		}
		return raw, err
	}
	raw, err := get(p.State)
	if err != nil {
		return nil, err
	}
	var state referenceState
	if err = decodeReference(raw, &state); err != nil {
		return nil, err
	}
	if !equalJSON(state.Sources, p.Sources) || len(state.Observations) != len(p.Observations) {
		return nil, errors.New("native metadata bindings")
	}
	if p.Version == ResultSourceRetainedVersion && state.BindingVersion != ResultSourceVersion || p.Version == RetainedRecordVersion && state.BindingVersion != "" {
		return nil, errors.New("retained result-source version")
	}
	e := Evidence{BindingVersion: state.BindingVersion, Scope: state.Scope, Files: state.Files, Discovery: state.Discovery, Failure: state.Failure, Execution: executionFrom(state.Execution)}
	sourceCheck := referencedSources{}
	for _, s := range p.Sources {
		sourceCheck[s.URI] = s
		e.Sources = append(e.Sources, Source{Kind: s.Kind, Path: s.Path, URI: s.URI, LanguageID: s.LanguageID, Digest: s.Object.Digest})
	}
	byID := map[string]Observation{}
	for i, ref := range p.Observations {
		meta := state.Observations[i]
		if meta.ID != ref.ID {
			return nil, errors.New("native observation order")
		}
		params, err := get(ref.Params)
		if err != nil {
			return nil, err
		}
		o := Observation{ReturnedSources: meta.ReturnedSources, ID: meta.ID, Phase: meta.Phase, Method: meta.Method, Params: params, Digest: meta.Digest, Error: meta.Error, ErrorCode: meta.ErrorCode, ContextStop: meta.ContextStop}
		if ref.Supply != nil {
			if o.Method != "source/prepareDocument" || o.Error != "" || meta.Digest != "" {
				return nil, errors.New("native supply kind")
			}
			o.Result, _ = json.Marshal(ref.Supply)
			o.Digest = digest(o.Result)
		} else {
			if o.Method == "source/prepareDocument" && o.Error == "" {
				return nil, errors.New("embedded supply result forbidden")
			}
			o.Result, err = get(*ref.Result)
			if err != nil {
				return nil, err
			}
			if o.Digest != ref.Result.Digest {
				return nil, errors.New("native observation digest")
			}
		}
		if !json.Valid(o.Params) {
			return nil, errors.New("native observation params")
		}
		e.Observations = append(e.Observations, o)
		byID[o.ID] = o
	}
	for i := range e.Execution.Operations {
		event := &e.Execution.Operations[i]
		if !equalJSON(event.Result.Value, acquisition.OperationValue{}) {
			return nil, errors.New("embedded operation value forbidden")
		}
		if event.Result.Binding.ExecutionID == "" {
			continue
		} // partial locally refused boundary
		o, ok := byID[event.Result.Binding.ExecutionID]
		if !ok || (len(event.Scheduled.Params) != 0 && !bytes.Equal(event.Scheduled.Params, []byte("null"))) {
			return nil, errors.New("native event observation binding")
		}
		event.Scheduled.Params = o.Params
		if event.Result.Outcome == "SUCCESS" {
			if o.Method == "source/prepareDocument" {
				event.Result.Value, err = sourceCheck.supply(o, nil)
			} else {
				event.Result.Value, err = acquisition.DecodeOperationPayload(o.Method, o.Result)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	if e.Failure != "" {
		if err := validatePartialLifecycle(e, state.Inputs); err != nil {
			return nil, err
		}
	}
	if e.Failure == "" && (state.Inputs.Scope == nil || state.Inputs.Files == nil || state.Inputs.Request == nil) {
		return nil, errors.New("native invocation inputs missing")
	}
	if state.Inputs.Scope != nil && !equalJSON(*state.Inputs.Scope, e.Scope) || state.Inputs.Files != nil && !equalJSON(*state.Inputs.Files, e.Files) || e.Failure == "" && state.Inputs.Request != nil && !equalJSON(*state.Inputs.Request, e.Execution.Request) {
		return nil, errors.New("native invocation correspondence")
	}
	if e.Failure != "" {
		err = e.validatePartialContents(sourceCheck)
	} else {
		if e.Discovery.Workspace != e.Scope.Workspace || e.Execution.Request.Context != e.Scope.Context {
			return nil, errors.New("native scope mismatch")
		}
		err = e.validateContentsWith(sourceCheck)
	}
	if err != nil {
		return nil, fmt.Errorf("native semantic correspondence: %w", err)
	}
	return &ReferenceEvidence{e: e, sources: p.Sources, refs: p}, nil
}

func (r *ReferenceEvidence) GroupingInput(ctx context.Context) (sg.MixedGroupingInput, error) {
	if r.e.Failure != "" {
		return sg.MixedGroupingInput{}, errors.New("partial source record has no grouping admission")
	}
	facts, err := groupingFacts(r.e.Scope, r.e.Observations, r.e.Execution, func(o Observation) (Source, error) {
		var ref RetainedSource
		if err := decodeReference(o.Result, &ref); err != nil {
			return Source{}, err
		}
		return Source{Path: ref.Path, URI: ref.URI, LanguageID: ref.LanguageID, Digest: ref.Object.Digest}, nil
	})
	if err != nil {
		return sg.MixedGroupingInput{}, err
	}
	return sg.ProjectGroupingFactsV2(ctx, facts)
}

// ReferenceView is explicit evidence delivery, not a byte-identical legacy Record.
// Local supplies are native bindings; other result and parameter bytes are exact.
type ReferenceView struct {
	Scope        Scope
	Files        []censusacquisition.SourceFile
	Discovery    censusacquisition.Discovery
	Sources      []RetainedSource
	Observations []ReferenceObservationView
	Execution    json.RawMessage
	Failure      string
}

type ReferenceObservationView struct {
	ReturnedSources                  []ResultSourceReceipt `json:",omitempty"`
	ID, Phase, Method, Digest, Error string
	Params, Result                   []byte
	Supply                           *RetainedSource `json:",omitempty"`
	ErrorCode                        *int
	ContextStop                      acquisition.ContextStopCause
}

func (r *ReferenceEvidence) View() (ReferenceView, error) {
	execution, err := marshalExecution(r.e.Execution)
	observations := make([]ReferenceObservationView, 0, len(r.e.Observations))
	for i, o := range r.e.Observations {
		v := ReferenceObservationView{ReturnedSources: o.ReturnedSources, ID: o.ID, Phase: o.Phase, Method: o.Method, Digest: o.Digest, Error: o.Error, Params: o.Params, Result: o.Result, ErrorCode: o.ErrorCode, ContextStop: o.ContextStop, Supply: r.refs.Observations[i].Supply}
		if v.Supply != nil {
			v.Result = nil
			v.Digest = ""
		}
		observations = append(observations, v)
	}
	return ReferenceView{r.e.Scope, r.e.Files, r.e.Discovery, r.sources, observations, execution, r.e.Failure}, err
}
