// Package acquisitionengine owns the shared managed acquisition execution body.
// Authority is accepted only by the explicit internal entry point.
package acquisitionengine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sort"
	"sync/atomic"
	"time"

	"lsp-trace/incomingops"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/sessionclient"
	"lsp-trace/internal/acquisitionauthority"
	"lsp-trace/internal/acquisitionmanifest"
	"lsp-trace/internal/censuslineagepilot"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/retainedoperation"
	"lsp-trace/internal/seedbinding"
	"lsp-trace/internal/session"
	"lsp-trace/internal/strictjson"
	"lsp-trace/internal/v5sourcesnapshot"
	"lsp-trace/sessionruntime"
)

const (
	Slice           = acquisitionmanifest.Slice
	Incoming        = acquisitionmanifest.Incoming
	SliceV3         = acquisitionmanifest.SliceV3
	IncomingV3      = acquisitionmanifest.IncomingV3
	ManifestVersion = acquisitionmanifest.ManifestVersion
	MaxInputBytes   = acquisitionmanifest.MaxInputBytes
)

type Runtime interface {
	Metadata(string, uint64) (sessionruntime.SessionMetadata, session.Failure)
	RoundTrip(context.Context, sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult
	Records() []sessionruntime.Record
}
type Executor struct {
	definitionQualification bool
	runtime                 Runtime
	scopedManager           *sessionruntime.Manager
	scopedSelection         *censuslineagepilot.ScopedBatchSelectionPrivate
}

type CustodyReceipt struct {
	Provenance    seedbinding.CustodyMode `json:"provenance"`
	Authenticated bool                    `json:"authenticated"`
	HostReceiptID string                  `json:"host_receipt_id,omitempty"`
}

// BoundedTraversalStatus is an internal execution receipt. Complete means the
// requested bounded frontier was observed without failed requests or resource
// truncation; it does not claim source-graph or repository completeness.
type BoundedTraversalStatus struct {
	Complete bool
}

func NewExecutor(r Runtime) *Executor { return &Executor{runtime: r} }

// ExecuteDefinitionQualificationPrivate exercises the actual SliceV3 input, session and traversal,
// returning private observation bytes only (not a Graph Provenance or admission artifact).
func ExecuteDefinitionQualificationPrivate(ctx context.Context, runtime Runtime, op operation.Request) (operation.Result, *operation.Failure) {
	if op.Name != SliceV3 || op.ArtifactStore != nil || op.PublicationRoot != nil {
		return operation.Result{}, &operation.Failure{Code: operation.FailureInvalidInput, Err: fmt.Errorf("unpublished SliceV3 required")}
	}
	return (&Executor{runtime: runtime, definitionQualification: true}).Execute(ctx, op)
}

// ExecuteOrdinary cannot receive seed bytes or custody authority.
func ExecuteOrdinary(ctx context.Context, runtime Runtime, op operation.Request) (operation.Result, *operation.Failure) {
	return (&Executor{runtime: runtime}).execute(ctx, op, "", acquisitionauthority.SeedAuthority{}, nil, acquisitionauthority.Binding{})
}

// ExecuteAuthorized is reserved for internal trusted orchestration. The engine
// reconstructs all externally observable binding fields from the actual call.
func ExecuteAuthorized(ctx context.Context, runtime Runtime, op operation.Request, route string, seed acquisitionauthority.SeedAuthority, prepared *acquisitionauthority.PreparedSourceCapability, binding acquisitionauthority.Binding) (operation.Result, *operation.Failure) {
	return (&Executor{runtime: runtime}).execute(ctx, op, route, seed, prepared, binding)
}

// ExecuteScopedAuthorizedPrivate is concrete-only: it cannot select a caller
// client through Runtime assertions. Existing authority consumption stays shared.
func ExecuteScopedAuthorizedPrivate(ctx context.Context, manager *sessionruntime.Manager, op operation.Request, seed acquisitionauthority.SeedAuthority, binding acquisitionauthority.Binding, selection *censuslineagepilot.ScopedBatchSelectionPrivate) (operation.Result, *operation.Failure) {
	if manager == nil || selection == nil {
		return operation.Result{}, &operation.Failure{Code: operation.FailureInvalidInput, Err: fmt.Errorf("concrete scoped manager and selection required")}
	}
	return (&Executor{runtime: manager, scopedManager: manager, scopedSelection: selection}).execute(ctx, op, "private-census-batch", seed, nil, binding)
}

type Target = acquisitionmanifest.Target
type Limits = acquisitionmanifest.Limits
type Expansion = acquisitionmanifest.Expansion
type Manifest = acquisitionmanifest.Manifest
type GroupOptions struct {
	Seed         uint64 `json:"seed"`
	PageRankTopK int    `json:"pagerank_top_k"`
	HubTopK      int    `json:"hub_top_k"`
}

type Input struct {
	SessionID      string        `json:"session_id"`
	Generation     uint64        `json:"generation"`
	SeedManifest   Manifest      `json:"seed_manifest"`
	OutputVersion  string        `json:"output_version,omitempty"`
	ProductionV5   bool          `json:"production_v5,omitempty"`
	GroupBy        string        `json:"group_by,omitempty"`
	GroupOptions   *GroupOptions `json:"group_options,omitempty"`
	OutputSelector string        `json:"output_selector,omitempty"`
}

// DecodeManifest applies the same closed, bounded decoding used by MCP. It reads
// bytes only; the CLI owns file access and MCP never accepts a manifest filepath.
func DecodeManifest(raw []byte, mode operation.Name) (Manifest, error) {
	var m Manifest
	if err := decode(raw, &m); err != nil {
		return m, err
	}
	_, err := m.Request(mode)
	return m, err
}

// CanonicalInput closes raw JSON spelling before authority is minted. The same
// returned bytes must be passed to ExecuteAuthorized.
type ValidationDiagnostic struct {
	FailedField     string
	FailedInvariant string
	ExpectedCount   *int
	ObservedCount   *int
}

const (
	ValidationFieldInputIdentity = "input_identity"
	ValidationFieldSeedManifest  = "seed_manifest"
	ValidationFieldSeedLabel     = "seed_label"
	ValidationFieldSeedURI       = "seed_uri"
	ValidationFieldSeedPosition  = "seed_position"
	ValidationFieldOptions       = "options"
	ValidationFieldEnvelope      = "envelope"

	ValidationInvariantInputByteLimit      = "INPUT_BYTE_LIMIT"
	ValidationInvariantDuplicateJSONMember = "DUPLICATE_JSON_MEMBER"
	ValidationInvariantTopLevelObject      = "TOP_LEVEL_OBJECT_REQUIRED"
	ValidationInvariantTypedJSONDecode     = "TYPED_JSON_DECODE"
	ValidationInvariantTrailingContent     = "TRAILING_CONTENT_FORBIDDEN"
	ValidationInvariantNullMember          = "NULL_MEMBER_FORBIDDEN"
	ValidationInvariantEmptySelector       = "EMPTY_SELECTOR_FORBIDDEN"
	ValidationInvariantCanonicalEncode     = "CANONICAL_ENCODE"
)

type ValidationError struct {
	Diagnostic ValidationDiagnostic
	err        error
}

func (e *ValidationError) Error() string { return e.err.Error() }
func (e *ValidationError) Unwrap() error { return e.err }

func CanonicalInput(raw []byte) (Input, []byte, error) {
	var in Input
	if diagnostic, err := decodeCanonical(raw, &in); err != nil {
		return in, nil, &ValidationError{Diagnostic: diagnostic, err: err}
	}
	canonical, err := json.Marshal(in)
	if err != nil {
		return in, nil, &ValidationError{Diagnostic: ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: ValidationInvariantCanonicalEncode}, err: err}
	}
	return in, canonical, nil
}

func decodeCanonical(raw []byte, v any) (ValidationDiagnostic, error) {
	if len(raw) > MaxInputBytes {
		return ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: ValidationInvariantInputByteLimit}, fmt.Errorf("acquisition input exceeds %d bytes", MaxInputBytes)
	}
	scan := json.NewDecoder(bytes.NewReader(raw))
	var first json.RawMessage
	if err := scan.Decode(&first); err != nil {
		return ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: ValidationInvariantTypedJSONDecode}, err
	}
	if err := strictjson.RejectDuplicates(first); err != nil {
		return ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: ValidationInvariantDuplicateJSONMember}, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: ValidationInvariantTopLevelObject}, fmt.Errorf("object required")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		invariant := ValidationInvariantTypedJSONDecode
		// Retain the historical coarse record for unknown members.
		if hasUnknownInputMember(valueObject(raw)) {
			invariant = "canonical_input_decode"
		}
		return ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: invariant}, err
	}
	var trailing json.RawMessage
	if err := d.Decode(&trailing); err == nil {
		return ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: ValidationInvariantTrailingContent}, fmt.Errorf("one JSON object required")
	} else if err != io.EOF {
		return ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: ValidationInvariantTypedJSONDecode}, err
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return ValidationDiagnostic{FailedField: ValidationFieldEnvelope, FailedInvariant: ValidationInvariantTypedJSONDecode}, err
	}
	if field, empty := canonicalInvalidMember(value); empty {
		return ValidationDiagnostic{FailedField: field, FailedInvariant: ValidationInvariantEmptySelector}, fmt.Errorf("selector must not be empty when present")
	}
	if field, null := canonicalNullMember(value, ValidationFieldEnvelope); null {
		return ValidationDiagnostic{FailedField: field, FailedInvariant: ValidationInvariantNullMember}, fmt.Errorf("null acquisition member is not permitted")
	}
	return ValidationDiagnostic{}, nil
}

func valueObject(raw []byte) map[string]any {
	var value map[string]any
	_ = json.Unmarshal(raw, &value)
	return value
}

func hasUnknownInputMember(value map[string]any) bool {
	for key := range value {
		switch key {
		case "session_id", "generation", "seed_manifest", "output_version", "production_v5", "group_by", "group_options", "output_selector":
		default:
			return true
		}
	}
	return false
}

func canonicalField(key, parent string) string {
	switch key {
	case "session_id", "generation":
		return ValidationFieldInputIdentity
	case "symbol", "language_id":
		return ValidationFieldSeedLabel
	case "seed_manifest":
		return ValidationFieldSeedManifest
	case "label":
		return ValidationFieldSeedLabel
	case "uri":
		return ValidationFieldSeedURI
	case "position", "line", "character":
		return ValidationFieldSeedPosition
	case "group_options", "options", "seed", "pagerank_top_k", "hub_top_k":
		return ValidationFieldOptions
	default:
		return parent
	}
}

func canonicalInvalidMember(value any) (string, bool) {
	var walk func(any, string) (string, bool)
	walk = func(v any, field string) (string, bool) {
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for key := range x {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				child := x[key]
				f := canonicalField(key, field)
				if (key == "symbol" || key == "language_id") && child == "" {
					return f, true
				}
				if found, ok := walk(child, f); ok {
					return found, true
				}
			}
		case []any:
			for _, child := range x {
				if found, ok := walk(child, field); ok {
					return found, true
				}
			}
		}
		return "", false
	}
	return walk(value, ValidationFieldEnvelope)
}

func canonicalNullMember(value any, field string) (string, bool) {
	var walk func(any, string) (string, bool)
	walk = func(v any, current string) (string, bool) {
		if v == nil {
			return current, true
		}
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for key := range x {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if found, ok := walk(x[key], canonicalField(key, current)); ok {
					return found, true
				}
			}
		case []any:
			for _, child := range x {
				if found, ok := walk(child, current); ok {
					return found, true
				}
			}
		}
		return "", false
	}
	return walk(value, field)
}
func decode(raw []byte, v any) error {
	if len(raw) > MaxInputBytes {
		return fmt.Errorf("acquisition input exceeds %d bytes", MaxInputBytes)
	}
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{' {
		return fmt.Errorf("object required")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("one JSON object required")
	}
	// Null is not omission: rejecting it also preserves explicit coordinate and
	// count presence through pointer decoding.
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	var check func(any) error
	check = func(v any) error {
		switch x := v.(type) {
		case nil:
			return fmt.Errorf("null acquisition member is not permitted")
		case map[string]any:
			// Preserve present-versus-omitted selector semantics before typed
			// decoding can turn an empty string into an omitted selector.
			for _, key := range []string{"symbol", "language_id"} {
				if value, present := x[key]; present && value == "" {
					return fmt.Errorf("%s must not be empty when present", key)
				}
			}
			for _, v := range x {
				if err := check(v); err != nil {
					return err
				}
			}
		case []any:
			for _, v := range x {
				if err := check(v); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return check(value)
}
func (e *Executor) Execute(ctx context.Context, op operation.Request) (operation.Result, *operation.Failure) {
	return e.execute(ctx, op, "", acquisitionauthority.SeedAuthority{}, nil, acquisitionauthority.Binding{})
}

func (e *Executor) execute(ctx context.Context, op operation.Request, route string, seedAuthority acquisitionauthority.SeedAuthority, capability *acquisitionauthority.PreparedSourceCapability, authorityBinding acquisitionauthority.Binding) (operation.Result, *operation.Failure) {
	fail := func(code string, err error) (operation.Result, *operation.Failure) {
		return operation.Result{}, &operation.Failure{Code: code, Err: err}
	}
	if op.Name != Slice && op.Name != Incoming && op.Name != SliceV3 && op.Name != IncomingV3 {
		return fail(operation.FailureNotImplemented, operation.ErrNotImplemented)
	}
	var in Input
	if err := decode(op.Input, &in); err != nil {
		return fail(operation.FailureInvalidInput, err)
	}
	mixedPublic := e != nil && op.Name == SliceV3 && route != "private-census-batch" && e.scopedSelection == nil && !e.definitionQualification
	if mixedPublic {
		if in.OutputVersion == "" && !in.ProductionV5 {
			in.OutputVersion = graphprovenance.NativeRecordFormat
		}
		if in.ProductionV5 || (in.OutputVersion != graphprovenance.NativeRecordFormat && in.OutputVersion != retainedmanifest.VersionV2) {
			return fail("OUTPUT_VERSION_INCOMPATIBLE", fmt.Errorf("public mixed acquisition requires native-acquisition-record.v1 or native-retained-manifest.v1; embedded mixed output is retired"))
		}
		if op.ArtifactStore == nil {
			return fail("OUTPUT_VERSION_INCOMPATIBLE", fmt.Errorf("public native acquisition requires host artifact store before acquisition"))
		}
		if err := op.ArtifactStore.ValidateObjectStore(); err != nil {
			return fail(operation.FailureInvalidInput, err)
		}
	}
	grouped := in.GroupBy != "" && in.GroupBy != "none"
	if in.GroupBy != "" && in.GroupBy != "none" && in.GroupBy != "leiden" {
		return fail(operation.FailureInvalidInput, fmt.Errorf("unsupported group_by %q", in.GroupBy))
	}
	if grouped {
		if op.Name != SliceV3 || (!mixedPublic && !in.ProductionV5) || in.GroupOptions == nil || in.GroupOptions.PageRankTopK < 1 || in.GroupOptions.HubTopK < 1 || in.OutputSelector == "" || op.PublicationRoot == nil {
			return fail(operation.FailureInvalidInput, fmt.Errorf("group_by leiden requires slice_v3, production_v5, output_selector, and mandatory positive seed options pagerank_top_k and hub_top_k"))
		}
	} else if in.GroupOptions != nil || in.OutputSelector != "" {
		return fail(operation.FailureInvalidInput, fmt.Errorf("group_options and internal output_selector require group_by leiden"))
	}
	if in.ProductionV5 {
		if in.OutputVersion != "" && in.OutputVersion != graphprovenance.VersionV5 {
			return fail(operation.FailureInvalidInput, fmt.Errorf("production_v5 conflicts with output_version %q", in.OutputVersion))
		}
		in.OutputVersion = graphprovenance.VersionV5
	}
	wantsReference := in.OutputVersion == retainedmanifest.VersionV2
	if wantsReference {
		if op.Name != SliceV3 || grouped || e.scopedSelection != nil || e.definitionQualification || route == "private-census-batch" || op.ArtifactStore == nil {
			return fail("OUTPUT_VERSION_INCOMPATIBLE", fmt.Errorf("mixed reference output requires public SliceV3 and host artifact store without grouping"))
		}
		if err := op.ArtifactStore.ValidatePrivate(); err != nil {
			return fail(operation.FailureInvalidInput, err)
		}
	}
	wantsSnapshot := in.OutputVersion == v5sourcesnapshot.Version
	wantsV5 := in.OutputVersion == graphprovenance.VersionV5 || wantsSnapshot || wantsReference || mixedPublic
	wantsV4 := in.OutputVersion == graphprovenance.VersionV4
	wantsLegacy := in.OutputVersion == graphprovenance.VersionV2 || in.OutputVersion == graphprovenance.VersionV3
	if in.OutputVersion != "" && !wantsV5 && !wantsV4 && !wantsLegacy {
		return fail(operation.FailureInvalidInput, fmt.Errorf("unsupported output_version %q", in.OutputVersion))
	}
	if (wantsV5 || wantsV4) && op.Name != SliceV3 && op.Name != IncomingV3 {
		return fail(operation.FailureInvalidInput, fmt.Errorf("graph-provenance v5 requires current v3 route"))
	}
	if wantsLegacy && in.SeedManifest.Expansion.TopmostSiblings {
		return fail("OUTPUT_VERSION_INCOMPATIBLE", fmt.Errorf("output version %q cannot represent topmost-sibling acquisition omissions", in.OutputVersion))
	}
	if mixedPublic && wantsSnapshot {
		return fail("OUTPUT_VERSION_INCOMPATIBLE", fmt.Errorf("source snapshots have no qualified mixed-relation projection"))
	}
	req, err := in.SeedManifest.Request(op.Name)
	if err != nil {
		return fail(operation.FailureInvalidInput, err)
	}
	// Current native trace and slice share one versioned root policy. Set it
	// before context identity and acquisition; old retained intent is never rewritten.
	if mixedPublic {
		req.RootTraversalPolicy = acquisition.IndependentRootsV1
		req.CompletionPolicy = acquisition.RequestScopeV1
	}
	req.TopmostSiblings = in.SeedManifest.Expansion.TopmostSiblings
	if in.SessionID == "" || in.Generation == 0 {
		return fail(operation.FailureInvalidInput, fmt.Errorf("session_id and exact generation are required"))
	}
	if e == nil || e.runtime == nil {
		return fail(operation.FailureInternal, fmt.Errorf("managed runtime required"))
	}
	id, generation := in.SessionID, in.Generation
	var failure session.Failure
	if op.HostSession != nil {
		if !op.HostSession.Matches(id, generation) {
			return fail(operation.FailureInvalidInput, fmt.Errorf("host session binding mismatch"))
		}
	} else {
		id, generation, failure = incomingops.ResolveSession(e.runtime, id, generation)
		if failure != "" {
			return fail(string(failure), nil)
		}
		if id == "" || generation != in.Generation {
			return fail(operation.FailureInvalidInput, fmt.Errorf("host resolution must preserve exact generation"))
		}
	}
	metadata, failure := e.runtime.Metadata(id, generation)
	if failure != "" {
		return fail(string(failure), nil)
	}
	workspace := ""
	for _, record := range e.runtime.Records() {
		if record.SessionID == id && record.Generation == generation {
			if workspace != "" {
				return fail(operation.FailureInternal, fmt.Errorf("ambiguous host workspace"))
			}
			workspace = record.Profile.Workspace().String()
		}
	}
	if workspace == "" {
		return fail(operation.FailureInternal, fmt.Errorf("host workspace unavailable"))
	}
	if _, ok := e.runtime.(interface {
		PrepareDocument(context.Context, sessionruntime.DocumentRequest) sessionruntime.DocumentResult
	}); !ok {
		return fail(operation.FailureInternal, fmt.Errorf("managed document supply unavailable"))
	}
	req.Context = acquisition.AcquisitionContext{SessionID: id, Generation: generation, PositionEncoding: metadata.PositionEncoding}
	// Stable request/context identity, not authenticated acquisition-event identity.
	identity, _ := json.Marshal(req)
	req.Context.ID = fmt.Sprintf("public-acquisition-v2:%x", sha256.Sum256(identity))
	if err := acquisition.ValidateRequest(req); err != nil {
		return fail(operation.FailureInvalidInput, err)
	}
	if binding, ok := e.runtime.(interface {
		SeedBindingRequested(string, uint64) bool
		AdmitSeedBinding(context.Context, string, uint64, time.Time, int, int64) seedbinding.ValidationResult
	}); ok && e.scopedSelection == nil && binding.SeedBindingRequested(id, generation) {
		if req.Limits.MaxRequests != nil && *req.Limits.MaxRequests < 1 {
			return fail(string(session.ResourceExhausted), fmt.Errorf("semantic seed admission requires one shared acquisition request"))
		}
		deadline := time.Now().Add(req.Limits.RequestTimeout)
		admission := binding.AdmitSeedBinding(ctx, id, generation, deadline, req.Limits.MaxMessages, int64(req.Limits.MaxResponseBytes))
		if req.Limits.MaxRequests != nil {
			req.Limits.MaxRequests = new(*req.Limits.MaxRequests - 1)
		}
		switch admission.Status {
		case seedbinding.Match:
		case seedbinding.Mismatch:
			return fail(seedbinding.BindingMismatch, nil)
		case seedbinding.Unavailable:
			return fail(seedbinding.BindingUnavailable, nil)
		default:
			return fail("SEED_BINDING_INVALID", nil)
		}
	}
	var custodyReceipt *CustodyReceipt
	var explicitSeedSpec []byte
	if route != "" {
		actualBinding := authorityBinding
		actualBinding.Operation = op.Name
		actualBinding.Route = route
		actualBinding.RequestID = op.RequestID
		actualBinding.Workspace = workspace
		actualBinding.SessionID = id
		actualBinding.Generation = generation
		actualBinding.Input = bytes.Clone(op.Input)
		actualBinding.PublicationRoot = op.PublicationRoot
		actualBinding.ArtifactStore = op.ArtifactStore
		if e.scopedSelection == nil {
			grant, consumeErr := acquisitionauthority.ConsumeSeedAuthority(seedAuthority, actualBinding)
			if consumeErr != nil {
				return fail("OUTPUT_VALIDATION_FAILED", consumeErr)
			}
			custodyReceipt = &CustodyReceipt{Provenance: grant.Provenance, Authenticated: grant.Authenticated, HostReceiptID: grant.HostReceiptID}
			if grant.RetainSeedSpec {
				explicitSeedSpec = grant.SeedSpec
			}
		}
		authorityBinding = actualBinding
	}
	if wantsV5 && custodyReceipt == nil && e.scopedSelection == nil {
		return fail("OUTPUT_VALIDATION_FAILED", fmt.Errorf("graph-provenance v5 requires closed seed custody provenance"))
	}
	var result acquisition.Result
	var nativeReplay acquisition.NativeReplayInput
	var client acquisition.Client
	if e.scopedSelection == nil {
		client = sessionclient.New(e.runtime)
	}
	if e.scopedSelection != nil {
		if capability != nil || e.scopedManager == nil || route != "private-census-batch" || op.Name != SliceV3 || !wantsV5 || wantsSnapshot || grouped {
			return fail("OUTPUT_VALIDATION_FAILED", fmt.Errorf("incompatible scoped acquisition capabilities"))
		}
		var grant acquisitionauthority.SeedGrant
		result, grant, err = censuslineagepilot.AcquireScopedBatchPrivate(ctx, e.scopedManager, e.scopedSelection, seedAuthority, authorityBinding, req)
		if err != nil {
			return fail("OUTPUT_VALIDATION_FAILED", err)
		}
		custodyReceipt = &CustodyReceipt{Provenance: grant.Provenance, Authenticated: grant.Authenticated, HostReceiptID: grant.HostReceiptID}
		if grant.RetainSeedSpec {
			explicitSeedSpec = grant.SeedSpec
		}
	}
	if capability != nil {
		preparedValue, consumeErr := acquisitionauthority.ConsumePreparedSource(*capability, authorityBinding)
		if consumeErr != nil {
			return fail("OUTPUT_VALIDATION_FAILED", consumeErr)
		}
		prepared := &preparedValue
		supply := prepared.Supply
		if err := validatePreparedDocument(id, generation, req.Root.Locator, *prepared); err != nil {
			return fail("OUTPUT_VALIDATION_FAILED", err)
		}
		var observationSupplied atomic.Bool
		originalClient := client
		client = acquisition.WithDocumentSupply(client, func(ctx context.Context, ac acquisition.AcquisitionContext, locator acquisition.Locator) (acquisition.Supply, error) {
			if locator.URI != supply.URI && mixedPublic {
				if ac.SessionID != supply.SessionID || ac.Generation != supply.Generation {
					return acquisition.Supply{}, fmt.Errorf("prepared document request mismatch")
				}
				if supplier, ok := originalClient.(acquisition.DocumentSupplier); ok {
					return supplier.PrepareDocument(ctx, ac, locator)
				}
				return acquisition.Supply{}, fmt.Errorf("original document supplier unavailable")
			}
			if ac.SessionID != supply.SessionID || ac.Generation != supply.Generation || locator.URI != supply.URI ||
				(locator.LanguageID != "" && prepared.LanguageID != "" && locator.LanguageID != prepared.LanguageID) {
				return acquisition.Supply{}, fmt.Errorf("prepared document request mismatch")
			}
			var observation json.RawMessage
			if !observationSupplied.Swap(true) {
				var marshalErr error
				observation, marshalErr = json.Marshal(supply)
				if marshalErr != nil {
					return acquisition.Supply{}, marshalErr
				}
			}
			return acquisition.Supply{URI: prepared.URI, LanguageID: prepared.LanguageID, Observation: observation}, nil
		})
	}
	if e.definitionQualification {
		if wantsV5 || wantsV4 || grouped || capability != nil || e.scopedSelection != nil {
			return fail(operation.FailureInvalidInput, fmt.Errorf("incompatible definition qualification"))
		}
		result, err = acquisition.AcquireDefinitionProbePrivate(ctx, client, req, sessionclient.CanonicalDefinitionProbePrivate(e.runtime))
		if err != nil {
			return fail("OUTPUT_VALIDATION_FAILED", err)
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return fail("OUTPUT_VALIDATION_FAILED", err)
		}
		return operation.Result{Artifact: raw}, nil
	}
	if e.scopedSelection == nil {
		if mixedPublic {
			result, nativeReplay, err = acquisition.AcquireNativeReplay(ctx, client, req, sessionclient.CanonicalDefinitionProbePrivate(e.runtime), graphprovenance.AdmitManagedReplaySupply)
		} else {
			result, err = acquisition.Acquire(ctx, client, req)
		}
	}
	if err != nil {
		return fail("OUTPUT_VALIDATION_FAILED", err)
	}
	query := manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable, Records: []manageddiagnostic.Record{}}
	if diagnostics, ok := e.runtime.(interface {
		Diagnostics(string, uint64) manageddiagnostic.QueryResult
	}); ok {
		query = diagnostics.Diagnostics(id, generation)
	}
	if mixedPublic {
		post, err := graphprovenance.CaptureNativePostTraversal(ctx, result, workspace)
		if err != nil {
			return fail("OUTPUT_VALIDATION_FAILED", err)
		}
		stops, pathStop := nativeReplay.Interruptions()
		enrichment := graphprovenance.V5Enrichment{ServerCommand: metadata.ServerCommand}
		if custodyReceipt != nil {
			enrichment.Custody = &graphprovenance.V5CustodyAssertion{Provenance: custodyReceipt.Provenance, Authenticated: custodyReceipt.Authenticated, HostReceiptID: custodyReceipt.HostReceiptID}
		}
		ref, err := graphprovenance.CaptureNativeRecord(ctx, op.ArtifactStore, graphprovenance.NativeCaptureInput{Replay: acquisition.ReplayInput{Request: result.Request, Policy: result.Policy, Records: result.Requests, CacheStops: append([]acquisition.CacheQueryStop{}, stops...), PathStop: pathStop}, WorkspaceURI: (&url.URL{Scheme: "file", Path: workspace}).String(), Enrichment: enrichment, SeedSpec: explicitSeedSpec, Diagnostics: query, PostTraversal: post}, graphprovenance.NativeRetentionLimits{})
		if err != nil {
			return fail("OUTPUT_VALIDATION_FAILED", err)
		}
		if wantsReference {
			raw, err := retainedoperation.ExportNativeReference(ctx, op.ArtifactStore, ref, retainedoperation.MixedRetentionLimits{})
			if err != nil {
				return fail("OUTPUT_VALIDATION_FAILED", err)
			}
			return operation.Result{Artifact: raw, ArtifactSchemaID: retainedmanifest.SchemaIDV2, CustodyReceipt: custodyReceipt}, nil
		}
		raw, err := publication.ReadObjectExactContext(ctx, op.ArtifactStore, graphprovenance.NativeRecordPrefix, ref)
		if err != nil {
			return fail("OUTPUT_VALIDATION_FAILED", err)
		}
		if !grouped {
			return operation.Result{Artifact: raw, ArtifactSchemaID: graphprovenance.NativeRecordSchemaID, CustodyReceipt: custodyReceipt}, nil
		}
		presentation, err := programcpresentation.HandleContext(ctx, programcpresentation.Request{Input: raw, ArtifactStore: op.ArtifactStore, Seed: in.GroupOptions.Seed, PageRankTopK: in.GroupOptions.PageRankTopK, HubTopK: in.GroupOptions.HubTopK})
		if err != nil {
			return fail("GROUPING_COMPUTATION_FAILED", err)
		}
		published := publication.NewOperation(publication.NewPublisher(), publication.Request{Root: op.PublicationRoot, Selector: in.OutputSelector, Bytes: raw, ArtifactSchemaID: graphprovenance.NativeRecordSchemaID}).PublishContext(ctx)
		if published.Failure != nil {
			return fail("GRAPH_PUBLICATION_FAILED", published.Failure)
		}
		encoded, err := programcpresentation.JSON(presentation)
		if err != nil {
			return fail("PRESENTATION_PUBLICATION_FAILED", err)
		}
		if err = ctx.Err(); err != nil {
			return fail("CANCELLED", err)
		}
		return operation.Result{Artifact: encoded, PresentationInput: bytes.Clone(raw), LogicalDigest: presentation.PartitionSHA256, CustodyReceipt: custodyReceipt}, nil
	}
	var raw []byte
	if (len(result.Omissions) > 0 && !(wantsV5 && mixedPublic)) || wantsV4 {
		if wantsV5 || wantsLegacy {
			return fail("OUTPUT_VERSION_INCOMPATIBLE", fmt.Errorf("output version %q cannot represent acquisition omissions", in.OutputVersion))
		}
		raw, err = graphprovenance.CaptureV4(result, query)
	} else {
		carrierRaw, err := graphprovenance.CaptureV2(ctx, result, workspace)
		if err != nil {
			return fail("OUTPUT_VALIDATION_FAILED", err)
		}
		raw = carrierRaw
		if op.Name == SliceV3 || op.Name == IncomingV3 {
			if wantsV5 {
				enrichment := graphprovenance.V5Enrichment{ServerCommand: metadata.ServerCommand}
				if custodyReceipt != nil {
					enrichment.Custody = &graphprovenance.V5CustodyAssertion{Provenance: custodyReceipt.Provenance, Authenticated: custodyReceipt.Authenticated, HostReceiptID: custodyReceipt.HostReceiptID}
				}
				{
					native, marshalErr := graphprovenance.ProjectGraphV5(result, workspace, enrichment)
					if marshalErr != nil {
						return fail("OUTPUT_VALIDATION_FAILED", marshalErr)
					}
					var carrier graphprovenance.EvidenceV2
					if unmarshalErr := json.Unmarshal(carrierRaw, &carrier); unmarshalErr != nil {
						return fail("OUTPUT_VALIDATION_FAILED", unmarshalErr)
					}
					if len(explicitSeedSpec) > 0 {
						raw, err = graphprovenance.CaptureV5WithSeedSpec(native, id, generation, query, explicitSeedSpec, &carrier)
					} else {
						raw, err = graphprovenance.CaptureV5(native, id, generation, query, &carrier)
					}
				}
				if err == nil && wantsSnapshot {
					raw, err = v5sourcesnapshot.Build(raw, workspace, metadata.PositionEncoding)
				}
			} else {
				raw, err = graphprovenance.CaptureV3(raw, id, generation, query)
			}
			if err != nil {
				return fail("OUTPUT_VALIDATION_FAILED", err)
			}
		}
	}
	if err != nil {
		return fail("OUTPUT_VALIDATION_FAILED", err)
	}
	opResult := operation.Result{Artifact: raw}
	if route == "private-census-batch" {
		opResult.Value = BoundedTraversalStatus{Complete: boundedTraversalComplete(result)}
	}
	if custodyReceipt != nil {
		opResult.CustodyReceipt = custodyReceipt
	}
	if !grouped {
		return opResult, nil
	}
	if _, err := graphprovenance.ValidateFor(raw, graphprovenance.Family, "v5"); err != nil {
		return fail("GROUPING_VALIDATION_FAILED", err)
	}
	published := publication.NewOperation(publication.NewPublisher(), publication.Request{Root: op.PublicationRoot, Selector: in.OutputSelector, Bytes: raw, ArtifactSchemaID: mcpcontract.GraphProvenanceV5ArtifactID}).Publish()
	if published.Failure != nil {
		return fail("GRAPH_PUBLICATION_FAILED", published.Failure)
	}
	presentation, err := programcpresentation.HandleContext(ctx, programcpresentation.Request{Input: raw, Seed: in.GroupOptions.Seed, PageRankTopK: in.GroupOptions.PageRankTopK, HubTopK: in.GroupOptions.HubTopK})
	if err != nil {
		return fail("GROUPING_COMPUTATION_FAILED", err)
	}
	encoded, err := programcpresentation.JSON(presentation)
	if err != nil {
		return fail("PRESENTATION_PUBLICATION_FAILED", err)
	}
	return operation.Result{Artifact: encoded, PresentationInput: bytes.Clone(raw), LogicalDigest: presentation.PartitionSHA256, CustodyReceipt: custodyReceipt}, nil
}

// boundedTraversalComplete is historical private-census accounting only.
// Public native completion is derived by acquisition after connection accounting.
func boundedTraversalComplete(result acquisition.Result) bool {
	if result.Graph.Summary.Truncated {
		return false
	}
	allowed := func(status acquisition.ExpansionStatus) bool {
		return status == acquisition.SuccessEmpty || status == acquisition.SuccessNonempty || status == acquisition.Frontier || status == acquisition.ExpansionNotApplicable
	}
	for _, record := range result.Requests {
		if record.Outcome != "SUCCESS" {
			return false
		}
	}
	for _, target := range result.Targets {
		if target.Resolution.Status != acquisition.Resolved || target.Admission != acquisition.Admitted {
			return false
		}
		for _, direction := range []acquisition.DirectionResult{target.Outgoing, target.Incoming} {
			if !allowed(direction.Status) && (direction.Status != acquisition.Partial || len(direction.Expansions) == 0) {
				return false
			}
			for _, expansion := range direction.Expansions {
				if !allowed(expansion.Status) {
					return false
				}
			}
		}
	}
	return true
}

func validatePreparedDocument(sessionID string, generation uint64, locator acquisition.Locator, prepared sessionruntime.DocumentResult) error {
	if prepared.Supply == nil {
		return fmt.Errorf("prepared document supply unavailable")
	}
	supply := prepared.Supply
	if supply.SessionID != sessionID || supply.Generation != generation || supply.URI != prepared.URI || prepared.URI != locator.URI || supply.DocumentVersion != prepared.Version ||
		(prepared.LanguageID != "" && locator.LanguageID != "" && prepared.LanguageID != locator.LanguageID) {
		return fmt.Errorf("prepared document identity mismatch")
	}
	return nil
}

func cloneSiblingCandidatesForV5(source []graph.SiblingCandidate) ([]graph.SiblingCandidate, error) {
	raw, err := json.Marshal(source)
	if err != nil {
		return nil, fmt.Errorf("clone sibling candidates for v5: marshal: %w", err)
	}
	var cloned []graph.SiblingCandidate
	if err := json.Unmarshal(raw, &cloned); err != nil {
		return nil, fmt.Errorf("clone sibling candidates for v5: decode: %w", err)
	}
	return cloned, nil
}

func cloneGraphForV5(source graph.Result) (graph.Result, error) {
	raw, err := json.Marshal(source)
	if err != nil {
		return graph.Result{}, fmt.Errorf("clone graph for v5: marshal: %w", err)
	}
	cloned, err := graph.DecodeNativeV3(raw)
	if err != nil {
		return graph.Result{}, fmt.Errorf("clone graph for v5: decode: %w", err)
	}
	return cloned, nil
}
