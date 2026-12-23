package graphprovenance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/seedbinding"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/sessionruntime"
)

const NativeRecordFormat = "lsp-trace.native-acquisition-record.v1"
const NativeRecordSchemaID = "https://jaresty.github.io/lsp-trace/schemas/" + NativeRecordFormat + ".schema.json"
const NativeRecordPolicy = "ORDERED_SEMANTIC_OBSERVATIONS_V1"
const NativeRecordQualification = "SEMANTIC_REPLAY_SOURCE_CONTENT_DEFERRED_NO_PRODUCER_AUTHENTICATION"
const NativeRecordPrefix = "native-acquisition-v1-"
const nativeRecordPrefix = NativeRecordPrefix

type NativeObjectRole string

const (
	NativeSourceBody NativeObjectRole = "SOURCE_BODY"
	NativeProtocol   NativeObjectRole = "PROTOCOL_EVIDENCE"
	NativeSeed       NativeObjectRole = "SEED_SPEC"
)

type NativeObjectRef struct {
	Role     NativeObjectRole      `json:"role"`
	Identity sourceobject.Identity `json:"identity"`
}
type NativeOperationRecord struct {
	Observation acquisition.SemanticObservation `json:"observation"`
	Protocol    *NativeObjectRef                `json:"protocol"`
}
type NativePostObservation struct {
	URI             string           `json:"uri"`
	Path            string           `json:"path"`
	Classification  string           `json:"classification"`
	AnalyzedVersion string           `json:"analyzed_version"`
	Status          string           `json:"status"`
	Content         *NativeObjectRef `json:"content"`
}

// NativeRecord is the only persisted authority in this internal format. Graphs,
// bindings, grouping and indexes are derived; no sealed in-memory bit is encoded.
type NativeRecord struct {
	Format        string                        `json:"format"`
	Policy        string                        `json:"policy"`
	Qualification string                        `json:"qualification"`
	Intent        acquisition.SemanticIntent    `json:"intent"`
	Operations    []NativeOperationRecord       `json:"operations"`
	CacheStops    []acquisition.CacheQueryStop  `json:"cache_stops"`
	PathStop      *acquisition.PathInterruption `json:"path_stop"`
	WorkspaceURI  string                        `json:"workspace_uri"`
	Enrichment    V5Enrichment                  `json:"enrichment"`
	Seed          *NativeObjectRef              `json:"seed"`
	Diagnostics   DiagnosticsV3                 `json:"diagnostics"`
	PostTraversal []NativePostObservation       `json:"post_traversal"`
}

// Nil retention limits elect no application ceiling. These limits do not change
// historical/live acquisition policies and are never read from the artifact.
type NativeRetentionLimits struct{ MaxParentBytes, MaxProtocolBytes, MaxSourceBytes *uint64 }

func (l NativeRetentionLimits) validate() error {
	for _, v := range []*uint64{l.MaxParentBytes, l.MaxProtocolBytes, l.MaxSourceBytes} {
		if v != nil && *v == 0 {
			return errors.New("native retention limits must be positive")
		}
	}
	return nil
}
func nativeSize(n uint64, limit *uint64) error {
	if n > uint64(math.MaxInt) {
		return errors.New("native object length not representable")
	}
	if limit != nil && n > *limit {
		return errors.New("native explicit retention limit")
	}
	return nil
}
func nativeIdentity(raw []byte) sourceobject.Identity {
	s := sha256.Sum256(raw)
	return sourceobject.Identity{Digest: fmt.Sprintf("sha256:%x", s), ByteLength: uint64(len(raw))}
}
func validNativeIdentity(id sourceobject.Identity) bool {
	if !strings.HasPrefix(id.Digest, "sha256:") || len(id.Digest) != 71 {
		return false
	}
	b, e := hex.DecodeString(id.Digest[7:])
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == id.Digest[7:] && id.ByteLength <= uint64(math.MaxInt)
}
func nativeRef(raw []byte, role NativeObjectRole) *NativeObjectRef {
	return &NativeObjectRef{Role: role, Identity: nativeIdentity(raw)}
}

// NativeCaptureInput grants temporary read ownership of original observations.
// PostTraversal contains already admitted old observations, not permission to
// read a workspace. The legacy bridge ends at capture; reopen never uses it.
type NativeCaptureInput struct {
	Replay        acquisition.ReplayInput
	SymbolOwner   acquisition.SymbolOriginal
	WorkspaceURI  string
	Enrichment    V5Enrichment
	SeedSpec      []byte
	Diagnostics   manageddiagnostic.QueryResult
	PostTraversal []Receipt
}

// NativeOpened carries a process-local admitted selection capability. Exported
// fields are caller-owned presentation snapshots, not selection authority.
// Copying this value preserves the capability; rebuilding it from exported
// fields or JSON does not. No producer-authentication claim follows from it.
type NativeOpened struct {
	Record     NativeRecord
	Views      acquisition.SemanticViews
	SeedSpec   []byte
	membership *nativeSourceMembership
}

// Constructed only after complete native admission. Identity keys are value
// copies; no exported pointer, slice, view or accessor aliases this set.
// It remains immutable after construction and is never serialized.
type nativeSourceMembership struct {
	identities map[sourceobject.Identity]struct{}
}

func CaptureNativeRecord(ctx context.Context, root *publication.Root, input NativeCaptureInput, limits NativeRetentionLimits) (publication.StoredObject, error) {
	return captureNativeRecord(ctx, root, input, limits, nil)
}
func captureNativeRecord(ctx context.Context, root *publication.Root, input NativeCaptureInput, limits NativeRetentionLimits, afterWrite func(NativeObjectRole)) (out publication.StoredObject, err error) {
	if ctx == nil || root == nil {
		return out, errors.New("native capture requires host context/root")
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			out = publication.StoredObject{}
			err = errors.Join(err, e)
		}
	}()
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if err = limits.validate(); err != nil {
		return out, err
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return out, err
	}
	workspace, err := mixedWorkspaceV5(input.WorkspaceURI)
	if err != nil {
		return out, err
	}
	sources := map[sourceobject.Identity][]byte{}
	admit := func(rec acquisition.RequestRecord, s acquisition.Supply) (acquisition.SupplyMetadata, error) {
		m, e := AdmitManagedReplaySupply(rec, s)
		if e != nil {
			return m, e
		}
		if m.Content != nil {
			var original sessionruntime.DocumentSupply
			if e = json.Unmarshal(s.Observation, &original); e != nil {
				return m, e
			}
			if nativeIdentity(original.Content) != *m.Content {
				return m, errors.New("source identity mismatch")
			}
			sources[*m.Content] = bytes.Clone(original.Content)
		}
		return m, nil
	}
	ledger, err := acquisition.CaptureSemanticLedger(input.Replay, admit, input.SymbolOwner)
	if err != nil {
		return out, err
	}
	if err = validateNativeProtocols(ledger); err != nil {
		return out, err
	}
	diagnostics, err := projectDiagnostics(input.Diagnostics, ledger.Intent.Request.Context.SessionID, ledger.Intent.Request.Context.Generation)
	if err != nil {
		return out, err
	}
	record := NativeRecord{Format: NativeRecordFormat, Policy: NativeRecordPolicy, Qualification: NativeRecordQualification, Intent: ledger.Intent, Operations: []NativeOperationRecord{}, CacheStops: ledger.CacheStops, PathStop: ledger.PathStop, WorkspaceURI: input.WorkspaceURI, Enrichment: input.Enrichment, Diagnostics: diagnostics, PostTraversal: []NativePostObservation{}}
	protocols := map[sourceobject.Identity][]byte{}
	for _, o := range ledger.Observations {
		row := NativeOperationRecord{Observation: o}
		if len(o.Protocol) > 0 {
			row.Protocol = nativeRef(o.Protocol, NativeProtocol)
			protocols[row.Protocol.Identity] = bytes.Clone(o.Protocol)
		}
		row.Observation.Protocol = nil
		record.Operations = append(record.Operations, row)
	}
	if input.SeedSpec != nil {
		if err = validateSeedSpecBytes(input.SeedSpec); err != nil {
			return out, err
		}
		record.Seed = nativeRef(input.SeedSpec, NativeSeed)
		protocols[record.Seed.Identity] = bytes.Clone(input.SeedSpec)
	}
	for _, receipt := range input.PostTraversal {
		if receipt.Classification != PostTraversal || receipt.Supply != nil {
			return out, errors.New("post-traversal observation is not a supply")
		}
		if err = validateReceiptV2(input.WorkspaceURI, receipt); err != nil {
			return out, err
		}
		p := NativePostObservation{URI: receipt.URI, Path: receipt.Path, Classification: receipt.Classification, AnalyzedVersion: receipt.AnalyzedVersion, Status: receipt.Status}
		if receipt.Status == "READABLE" {
			p.Content = nativeRef(receipt.Content, NativeSourceBody)
			sources[p.Content.Identity] = bytes.Clone(receipt.Content)
		}
		record.PostTraversal = append(record.PostTraversal, p)
	}
	if err = validateNativeMetadata(record, limits); err != nil {
		return out, err
	}
	views, err := acquisition.ReplaySemanticLedger(ledger)
	if err != nil {
		return out, err
	}
	if _, err = ProjectGraphV5(acquisition.Result{Request: ledger.Intent.Request, Graph: views.Graph}, workspace, input.Enrichment); err != nil {
		return out, err
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return out, err
	}
	raw = append(raw, '\n')
	if err = nativeSize(uint64(len(raw)), limits.MaxParentBytes); err != nil {
		return out, err
	}
	// All deterministic metadata, semantic, option and size checks precede effects.
	publish := func(id sourceobject.Identity, body []byte, role NativeObjectRole) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		got, e := store.Publish(body)
		if e != nil {
			return e
		}
		if got != id {
			return errors.New("native object publication identity mismatch")
		}
		if afterWrite != nil {
			afterWrite(role)
		}
		return ctx.Err()
	}
	// Preserve ledger order for effects; identities deduplicate physical objects.
	done := map[sourceobject.Identity]bool{}
	for _, o := range record.Operations {
		if o.Observation.Source != nil && o.Observation.Source.Content != nil {
			id := *o.Observation.Source.Content
			if !done[id] {
				if err = publish(id, sources[id], NativeSourceBody); err != nil {
					return out, err
				}
				done[id] = true
			}
		}
	}
	for _, p := range record.PostTraversal {
		if p.Content != nil {
			id := p.Content.Identity
			if !done[id] {
				if err = publish(id, sources[id], NativeSourceBody); err != nil {
					return out, err
				}
				done[id] = true
			}
		}
	}
	done = map[sourceobject.Identity]bool{}
	for _, o := range record.Operations {
		if o.Protocol != nil {
			id := o.Protocol.Identity
			if !done[id] {
				if err = publish(id, protocols[id], NativeProtocol); err != nil {
					return out, err
				}
				done[id] = true
			}
		}
	}
	if record.Seed != nil {
		if err = publish(record.Seed.Identity, protocols[record.Seed.Identity], NativeSeed); err != nil {
			return out, err
		}
	}
	out, err = publication.StoreObjectContext(ctx, root, nativeRecordPrefix, raw)
	if err == nil && afterWrite != nil {
		afterWrite("NATIVE_PARENT")
	}
	return out, err
}

func validateNativeMetadata(r NativeRecord, limits NativeRetentionLimits) error {
	if r.Format != NativeRecordFormat || r.Policy != NativeRecordPolicy || r.Qualification != NativeRecordQualification || r.Operations == nil || r.CacheStops == nil || r.PostTraversal == nil {
		return errors.New("invalid native format/policy/required arrays")
	}
	if err := acquisition.ValidateSemanticIntent(r.Intent); err != nil {
		return err
	}
	if strings.TrimSpace(r.Enrichment.ServerCommand) == "" {
		return errors.New("native server invocation assertion required")
	}
	if c := r.Enrichment.Custody; c != nil && c.Provenance != seedbinding.VerifiedHost && c.Provenance != seedbinding.CallerAssertedLocal {
		return errors.New("unknown native custody assertion")
	}
	_, err := mixedWorkspaceV5(r.WorkspaceURI)
	if err != nil {
		return err
	}
	if err = validateDiagnosticsV3(r.Diagnostics); err != nil {
		return err
	}
	check := func(ref *NativeObjectRef, role NativeObjectRole, limit *uint64) error {
		if ref == nil || ref.Role != role || !validNativeIdentity(ref.Identity) {
			return errors.New("native object role/identity mismatch")
		}
		return nativeSize(ref.Identity.ByteLength, limit)
	}
	for i, row := range r.Operations {
		o := row.Observation
		switch o.Method {
		case "source/prepareDocument", "textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls", "textDocument/definition", "textDocument/references":
		default:
			return errors.New("unknown native operation method")
		}
		switch o.ProtocolKind {
		case "", "NORMALIZED_OPERATION_RESULT", "LSP_DOCUMENT_SYMBOL_RESULT", "LSP_LOCATION_PAIR":
		default:
			return errors.New("unknown native protocol kind")
		}
		if o.ID != fmt.Sprintf("request-%06d", i+1) || len(o.Protocol) != 0 {
			return errors.New("native operation ordering or inline protocol")
		}
		if row.Protocol != nil {
			if err = check(row.Protocol, NativeProtocol, limits.MaxProtocolBytes); err != nil {
				return err
			}
			if o.ProtocolKind == "" {
				return errors.New("protocol reference without kind")
			}
		} else if o.ProtocolKind != "" || o.ProtocolSourceID != "" {
			return errors.New("missing protocol reference")
		}
		if o.Source != nil {
			if o.Method != "source/prepareDocument" || o.Outcome != "SUCCESS" || row.Protocol != nil {
				return errors.New("source/protocol namespace conflict")
			}
			if err = acquisition.ValidateSourceObservation(*o.Source, r.Intent.Request.Context); err != nil {
				return err
			}
			if o.Source.Content != nil {
				if !validNativeIdentity(*o.Source.Content) {
					return errors.New("invalid source identity")
				}
				if err = nativeSize(o.Source.Content.ByteLength, limits.MaxSourceBytes); err != nil {
					return err
				}
			}
		}
	}
	if r.Seed != nil {
		if err = check(r.Seed, NativeSeed, limits.MaxProtocolBytes); err != nil {
			return err
		}
	}
	for _, p := range r.PostTraversal {
		name, status := RelativeURI(r.WorkspaceURI, p.URI)
		if p.Classification != PostTraversal || p.AnalyzedVersion != Unverified || p.Path != name {
			return errors.New("invalid post-traversal classification/scope")
		}
		if status != "" {
			if status != p.Status {
				return errors.New("post-traversal URI status mismatch")
			}
		} else {
			switch p.Status {
			case "READABLE", "UNREADABLE", "MISSING", "NONREGULAR", "CANCELLED", "BUDGET_EXCEEDED", "BYTE_LIMIT_EXCEEDED":
			default:
				return errors.New("invalid post-traversal status")
			}
		}
		if p.Status == "READABLE" {
			if err = check(p.Content, NativeSourceBody, limits.MaxSourceBytes); err != nil {
				return err
			}
		} else if p.Content != nil {
			return errors.New("unavailable post-traversal source has content")
		}
	}
	return nil
}

// OpenNativeRecordBytes binds supplied bytes to the exact persisted native parent.
// The host supplies the root; bytes never select an alternate store or path.
func OpenNativeRecordBytes(ctx context.Context, root *publication.Root, raw []byte, limits NativeRetentionLimits, observe func(NativeObjectRole, sourceobject.Identity)) (NativeOpened, error) {
	sum := sha256.Sum256(raw)
	return OpenNativeRecord(ctx, root, publication.StoredObject{ID: fmt.Sprintf("%x", sum), Bytes: len(raw)}, limits, observe)
}

// NativeParentError distinguishes parent integrity/availability from referenced
// protocol failures without interpreting provider-authored error strings.
type NativeParentError struct{ Err error }

func (e *NativeParentError) Error() string { return "native parent: " + e.Err.Error() }
func (e *NativeParentError) Unwrap() error { return e.Err }

// OpenNativeRecord opens a fresh wire value, not an in-memory admission seal.
// observe reports the role actually requested before each distinct object Get;
// it is host supplied and cannot be authored by the artifact.
func OpenNativeRecord(ctx context.Context, root *publication.Root, parent publication.StoredObject, limits NativeRetentionLimits, observe func(NativeObjectRole, sourceobject.Identity)) (out NativeOpened, err error) {
	if ctx == nil || root == nil {
		return out, errors.New("native reopen requires host context/root")
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			out = NativeOpened{}
			err = errors.Join(err, e)
		}
	}()
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if err = limits.validate(); err != nil {
		return out, err
	}
	if !parent.Valid() {
		return out, errors.New("invalid native parent reference")
	}
	if err = nativeSize(uint64(parent.Bytes), limits.MaxParentBytes); err != nil {
		return out, err
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return out, err
	}
	raw, err := publication.ReadObjectExactContext(ctx, root, nativeRecordPrefix, parent)
	if err != nil {
		return out, &NativeParentError{Err: err}
	}
	var record NativeRecord
	if err = decodeNativeRecord(raw, &record); err != nil {
		return out, err
	}
	if err = validateNativeMetadata(record, limits); err != nil {
		return out, err
	}
	type key struct {
		role NativeObjectRole
		id   sourceobject.Identity
	}
	cache := map[key][]byte{}
	get := func(ref NativeObjectRef) ([]byte, error) {
		if ref.Role != NativeProtocol && ref.Role != NativeSeed {
			return nil, errors.New("semantic reopen cannot request source bodies")
		}
		k := key{ref.Role, ref.Identity}
		if b, ok := cache[k]; ok {
			return b, nil
		}
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if observe != nil {
			observe(ref.Role, ref.Identity)
		}
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		object, e := store.Get(ref.Identity)
		if e != nil {
			return nil, e
		}
		if object.Identity != ref.Identity || nativeIdentity(object.Bytes) != ref.Identity {
			return nil, errors.New("native protocol integrity mismatch")
		}
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		cache[k] = object.Bytes
		return object.Bytes, nil
	}
	ledger := acquisition.SemanticLedger{Intent: record.Intent, Observations: []acquisition.SemanticObservation{}, CacheStops: record.CacheStops, PathStop: record.PathStop}
	for _, row := range record.Operations {
		o := row.Observation
		if row.Protocol != nil {
			o.Protocol, err = get(*row.Protocol)
			if err != nil {
				return out, err
			}
		}
		ledger.Observations = append(ledger.Observations, o)
	}
	if record.Seed != nil {
		out.SeedSpec, err = get(*record.Seed)
		if err != nil {
			return NativeOpened{}, err
		}
		if err = validateSeedSpecBytes(out.SeedSpec); err != nil {
			return NativeOpened{}, err
		}
	}
	if err = validateNativeProtocols(ledger); err != nil {
		return NativeOpened{}, err
	}
	out.Views, err = acquisition.ReplaySemanticLedger(ledger)
	if err != nil {
		return NativeOpened{}, err
	}
	workspace, _ := mixedWorkspaceV5(record.WorkspaceURI)
	if _, err = ProjectGraphV5(acquisition.Result{Request: record.Intent.Request, Graph: out.Views.Graph}, workspace, record.Enrichment); err != nil {
		return NativeOpened{}, err
	}
	membership := &nativeSourceMembership{identities: make(map[sourceobject.Identity]struct{})}
	for _, row := range record.Operations {
		if s := row.Observation.Source; s != nil && s.Content != nil {
			membership.identities[*s.Content] = struct{}{}
		}
	}
	for _, observation := range record.PostTraversal {
		if observation.Content != nil {
			membership.identities[observation.Content.Identity] = struct{}{}
		}
	}
	// Protocol bytes are caller-owned, nonserialized projection inputs. They are
	// loaded above under protocol roles, never recovered from source bodies.
	for i := range record.Operations {
		record.Operations[i].Observation.Protocol = bytes.Clone(ledger.Observations[i].Protocol)
	}
	out.Record = record
	out.membership = membership
	return out, nil
}

// NativeSourceMember checks the immutable admitted identity set without a Get.
// It grants no root access and does not inspect mutable presentation snapshots.
func NativeSourceMember(opened NativeOpened, id sourceobject.Identity) bool {
	if opened.membership == nil {
		return false
	}
	_, ok := opened.membership.identities[id]
	return ok
}

// ResolveNativeSource checks selected content only against the private admitted
// membership, never the mutable exported snapshots. A zero/reconstructed value
// is not an admitted capability. The host still supplies the root; this is not
// producer authentication or a substitute for host-root authorization.
func ResolveNativeSource(ctx context.Context, root *publication.Root, opened NativeOpened, id sourceobject.Identity, limits NativeRetentionLimits) (sourceobject.Object, error) {
	if ctx == nil || root == nil {
		return sourceobject.Object{}, errors.New("source resolution requires host context/root")
	}
	if err := ctx.Err(); err != nil {
		return sourceobject.Object{}, err
	}
	if err := limits.validate(); err != nil {
		return sourceobject.Object{}, err
	}
	if err := nativeSize(id.ByteLength, limits.MaxSourceBytes); err != nil {
		return sourceobject.Object{}, err
	}
	if opened.membership == nil {
		return sourceobject.Object{}, errors.New("source selection requires an admitted native capability")
	}
	if _, found := opened.membership.identities[id]; !found {
		return sourceobject.Object{}, errors.New("source identity not selected from native record")
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return sourceobject.Object{}, err
	}
	object, err := store.Get(id)
	if ctx.Err() != nil {
		return sourceobject.Object{}, ctx.Err()
	}
	return object, err
}
