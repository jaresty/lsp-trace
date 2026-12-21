package censusacquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourcepolicy"
	"lsp-trace/internal/strictjson"
	wa "lsp-trace/internal/workspaceacquisition"
)

const MixedCollectionVersion = "lsp-trace.workspace-mixed-collection.v1"
const MixedCollectionVersionV2 = "lsp-trace.workspace-mixed-collection.v2"
const MixedCollectionVersionV3 = "lsp-trace.workspace-mixed-collection.v3"
const MixedCollectionVersionV4 = "lsp-trace.workspace-mixed-collection.v4"
const MixedCollectionSchemaV4SHA256 = "sha256:6c09d2052d4998e7322935ec7ffd952ec62247b4ca9628b3b26f3c0118c2100c"
const MixedCollectionSchemaV3SHA256 = "sha256:1ed49799dce74f06e43c282327401b0c94f0bd79bc95d1b1cf35f7e0b71ed5f7"
const MixedCollectionSchemaV2SHA256 = "sha256:7bfdd0a0a405e368c28a8a5371154e274b0741535e17f5c279a100760b09b35e"
const MixedCollectionSchemaSHA256 = "sha256:008140ff8834c41e53f2ab07ae42608299d0a7fc0089c641611f762a495d96d2"
const MixedCollectionCeiling = "OFFLINE_CONSISTENCY_ONLY;SUPPLIED_BYTES_NOT_ANALYZED_REVISION;NO_PROVIDER_AUTHENTICATION;NO_EXECUTION_RESUME;NOT_ACCEPTED_FEATURES"

// All lexical evidence is []byte (base64 JSON), never json.RawMessage. These
// DTOs contain no runtime object, acquisition.OperationValue or live capability.
type MixedSupply struct {
	URI         string `json:"uri"`
	LanguageID  string `json:"language_id"`
	Observation []byte `json:"observation"`
}
type MixedScheduled struct {
	Context      ac.AcquisitionContext    `json:"context"`
	Sequence     int                      `json:"sequence"`
	TargetID     string                   `json:"target_id"`
	NodeID       string                   `json:"node_id"`
	Method       string                   `json:"method"`
	Direction    ac.Direction             `json:"direction"`
	Depth        int                      `json:"depth"`
	Params       []byte                   `json:"params"`
	Source       *MixedSupply             `json:"source"`
	Dependencies []ac.OperationDependency `json:"dependencies"`
	Limits       ac.Limits                `json:"limits"`
	Before       ac.Usage                 `json:"before"`
}
type MixedResultMeta struct {
	Outcome          string `json:"outcome"`
	Reason           string `json:"reason"`
	CaptureComplete  bool   `json:"capture_complete"`
	EvidenceBytes    int    `json:"evidence_bytes"`
	ResponseBytes    int    `json:"response_bytes"`
	TransportBytes   int64  `json:"transport_bytes"`
	ResponseMessages int    `json:"response_messages"`
	// This describes the execution, NOT a write caused by a reused use.
	NativeAttempt string `json:"native_attempt"` // WRITTEN | NO_WRITE | UNKNOWN
}
type MixedUse struct {
	Scheduled MixedScheduled      `json:"scheduled"`
	Binding   ac.OperationBinding `json:"binding"`
	Result    MixedResultMeta     `json:"result"`
}
type MixedNativeUse struct {
	Scheduled MixedScheduled      `json:"scheduled"`
	Binding   ac.OperationBinding `json:"binding"`
}
type MixedExecution struct {
	ID                 string               `json:"id"`
	QueryKey           string               `json:"query_key"`
	Query              wa.QueryIdentity     `json:"query"`
	SourceDependencies []wa.SourceIdentity  `json:"source_dependencies"`
	Kind               string               `json:"kind"` // SOURCE_OBSERVATION | NATIVE_EXCHANGE
	Result             MixedResultMeta      `json:"result"`
	Pair               *WorkspaceNativePair `json:"pair"`
	Proof              []byte               `json:"proof"`
}
type MixedBatch struct {
	Request ac.Request `json:"request"`
	// Canonical normalized scheduling projection, not lexical native evidence.
	// It includes graph/targets/omissions/gaps and is compared byte-for-byte with
	// the existing coordinator's replay. No operations/capabilities are embedded.
	Projection       []byte                `json:"projection"`
	Operations       []MixedUse            `json:"operations"`
	LocalUses        []ac.LocalUseEvent    `json:"local_uses"`
	SourceBoundaries []MixedSourceBoundary `json:"source_boundaries,omitempty"`
}
type MixedAttempts struct {
	KnownWrites  uint64 `json:"known_writes"`
	KnownNoWrite uint64 `json:"known_no_write"`
	Unknown      uint64 `json:"unknown"`
	OwnerCharged uint64 `json:"owner_charged"`
}
type MixedCollection struct {
	Version             string                        `json:"version"`
	SchemaSHA256        string                        `json:"schema_sha256"`
	ClaimCeiling        string                        `json:"claim_ceiling"`
	Namespace           wa.Namespace                  `json:"namespace"`
	ExchangeLimits      wa.Limits                     `json:"exchange_limits"`
	Discovery           WorkspaceDiscoveryObservation `json:"discovery"`
	ReachedSources      []WorkspaceSourceObservation  `json:"reached_sources,omitempty"`
	DiscoveryOperations []MixedUse                    `json:"discovery_operations"`
	Planning            PlanningConfig                `json:"planning"`
	Batches             []BatchRequest                `json:"batches"`
	Results             []MixedBatch                  `json:"results"`
	Executions          []MixedExecution              `json:"executions"`
	NativeUses          []MixedNativeUse              `json:"native_uses"`
	LocalUses           []ac.LocalUseEvent            `json:"local_uses"`
	Attempts            MixedAttempts                 `json:"attempts"`
	ScopePolicy         *sourcepolicy.Policy          `json:"scope_policy,omitempty"`
	SourceBoundaries    []MixedSourceBoundary         `json:"source_boundaries,omitempty"`
}

// AllSources combines retained source context without changing discovery or roots.
func (c MixedCollection) AllSources() []WorkspaceSourceObservation {
	if len(c.ReachedSources) == 0 {
		return c.Discovery.Sources
	} // preserve historical nil/empty hashing
	out := append([]WorkspaceSourceObservation{}, c.Discovery.Sources...)
	return append(out, c.ReachedSources...)
}

// MixedSeal owns immutable canonical bytes. Bytes returns a copy. No decoder
// returns a live owner or accepts an offline evidence handle at the runtime.
type MixedSeal struct {
	raw    []byte
	digest string
}

func (s MixedSeal) Bytes() []byte  { return bytes.Clone(s.raw) }
func (s MixedSeal) Digest() string { return s.digest }
func (MixedSeal) MarshalJSON() ([]byte, error) {
	return nil, errors.New("use MixedSeal.Bytes for the strict canonical carrier")
}

func scheduledDTO(op ac.ScheduledOperation) MixedScheduled {
	d := MixedScheduled{Context: op.Context, Sequence: op.Sequence, TargetID: op.TargetID, NodeID: op.NodeID, Method: op.Method, Direction: op.Direction, Depth: op.Depth, Params: bytes.Clone(op.Params), Dependencies: append([]ac.OperationDependency(nil), op.Dependencies...), Limits: op.Limits, Before: op.Before}
	// Discovery records carry observation metadata, not coordinator attempt
	// budgets. Preserve the frozen integer-zero representation after the live
	// Limits field became optional; never normalize a traversal request.
	if strings.HasPrefix(op.Context.ID, "discovery:") && d.Limits.MaxRequests == nil {
		d.Limits.MaxRequests = new(int)
	}
	if op.Source != nil {
		d.Source = &MixedSupply{op.Source.URI, op.Source.LanguageID, bytes.Clone(op.Source.Observation)}
	}
	return d
}
func resultMeta(r ac.OperationResult) MixedResultMeta {
	attempt := "UNKNOWN"
	if r.Attempted != nil {
		attempt = "NO_WRITE"
		if *r.Attempted {
			attempt = "WRITTEN"
		}
	}
	return MixedResultMeta{r.Outcome, r.Reason, r.CaptureComplete, r.EvidenceBytes, r.ResponseBytes, r.TransportBytes, r.ResponseMessages, attempt}
}
func useDTO(e ac.OperationEvent) MixedUse {
	return MixedUse{scheduledDTO(e.Scheduled), e.Result.Binding, resultMeta(e.Result)}
}
func usesDTO(events []ac.OperationEvent) []MixedUse {
	out := make([]MixedUse, len(events))
	for i, e := range events {
		out[i] = useDTO(e)
	}
	return out
}

type mixedProjection struct {
	Request                ac.Request
	Policy, PathProjection string
	Targets                []ac.TargetResult
	Graph                  graph.Result
	References             []ac.ReferenceOccurrence
	Definitions            []graph.DefinitionOccurrence
	DefinitionGaps         []ac.DefinitionGap
	Supplies               []ac.Supply
	EdgeObservations       []ac.EdgeObservation
	Omissions              []ac.Omission
	Usage                  ac.Usage
	AcquisitionComplete    bool
}

func projectionBytes(r ac.MixedExecutionResult) ([]byte, error) {
	return json.Marshal(mixedProjection{r.Request, r.Policy, r.PathProjection, r.Targets, r.Graph, r.References, r.Definitions, r.DefinitionGaps, r.Supplies, r.EdgeObservations, r.Omissions, r.Usage, r.AcquisitionComplete})
}
func sourceID(s WorkspaceSourceObservation) wa.SourceIdentity {
	return wa.SourceIdentity{URI: s.Supply.URI, LanguageID: s.Language, Version: int64(s.Supply.DocumentVersion), ContentSHA256: rawDigest(s.Supply.Content)}
}
func mixedHash(domain string, v any) string {
	b, _ := json.Marshal(v)
	return rawDigest(append([]byte(domain+"\x00"), b...))
}
func queryKey(q wa.QueryIdentity, deps []wa.SourceIdentity) string {
	if q.Method == "source/prepareDocument" && q.Source.Version == 0 {
		return mixedHash("workspace-source-preparation-v1", q)
	}
	if q.Method == "callHierarchy/incomingCalls" || q.Method == "callHierarchy/outgoingCalls" {
		return mixedHash("workspace-call-query-v1", struct {
			Query   wa.QueryIdentity
			Sources []wa.SourceIdentity
		}{q, deps})
	}
	return mixedHash("workspace-query-v1", q)
}
func queryURI(raw []byte) (string, error) {
	var p struct {
		URI          string `json:"uri"`
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Item *struct {
			URI string `json:"uri"`
		} `json:"item"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", err
	}
	if p.Item != nil {
		return p.Item.URI, nil
	}
	if p.TextDocument.URI != "" {
		return p.TextDocument.URI, nil
	}
	return p.URI, nil
}

// OpenMixedSeal checks closed schema, exact canonical bytes/digest, and all
// consistency/replay joins. Self-consistent caller bytes are not authentication.
func OpenMixedSeal(ctx context.Context, raw []byte, digest string) (MixedSeal, error) {
	if ctx == nil {
		return MixedSeal{}, errors.New("context required")
	}
	if err := ctx.Err(); err != nil {
		return MixedSeal{}, err
	}
	raw = bytes.Clone(raw)
	if !observationDigest(digest) || rawDigest(raw) != digest {
		return MixedSeal{}, errors.New("mixed seal digest mismatch")
	}
	c, err := decodeMixed(raw)
	if err != nil {
		return MixedSeal{}, err
	}
	if err = validateMixedCollection(ctx, c); err != nil {
		return MixedSeal{}, err
	}
	return MixedSeal{raw, digest}, ctx.Err()
}
func decodeMixed(raw []byte) (MixedCollection, error) {
	var c MixedCollection
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return c, err
	}
	if err := validateMixedSchema(raw); err != nil {
		return c, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, err
	}
	if d.Decode(new(any)) != io.EOF {
		return c, errors.New("trailing mixed collection content")
	}
	canonical, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	canonical = append(canonical, '\n')
	if !bytes.Equal(canonical, raw) {
		return c, errors.New("noncanonical mixed collection")
	}
	_, schema, schemaErr := MixedCollectionSchemaForVersion(c.Version)
	if schemaErr != nil {
		return c, schemaErr
	}
	identityPolicy := false
	for _, b := range c.Results {
		if b.Request.SelfResolutionPolicy != "" {
			if b.Request.SelfResolutionPolicy != ac.IdentityOnlySelfResolutionV2 {
				return c, errors.New("unknown retained self-resolution policy")
			}
			identityPolicy = true
		}
	}
	if c.Version != MixedCollectionVersionV3 && c.Version != MixedCollectionVersionV4 && (c.Version == MixedCollectionVersionV2) != identityPolicy {
		return c, errors.New("mixed collection traversal policy/version mismatch")
	}
	if c.SchemaSHA256 != schema || c.ClaimCeiling != MixedCollectionCeiling {
		return c, fmt.Errorf("mixed collection version/schema/ceiling")
	}
	return c, nil
}
