package presentation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

const NativeInspectionFormat = "lsp-trace.native-inspection.v1"

// NativeTraceView is constructed only through exact persisted-parent admission.
// It owns no store capability and grants no source-body authority.
type NativeTraceView struct {
	opened      graphprovenance.NativeOpened
	parent      publication.StoredObject
	exactDigest string
}

func OpenTraceNative(ctx context.Context, root *publication.Root, raw []byte, observe func(graphprovenance.NativeObjectRole, sourceobject.Identity)) (*NativeTraceView, error) {
	opened, err := graphprovenance.OpenNativeRecordBytes(ctx, root, raw, graphprovenance.NativeRetentionLimits{}, observe)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return &NativeTraceView{opened: opened, parent: publication.StoredObject{ID: fmt.Sprintf("%x", sum), Bytes: len(raw)}, exactDigest: graph.ExactBytesDigest(raw)}, nil
}

func (v *NativeTraceView) check(ctx context.Context) error {
	if ctx == nil || v == nil || !v.parent.Valid() {
		return errors.New("native presentation requires admitted saved evidence")
	}
	return ctx.Err()
}

func (v *NativeTraceView) Tree(ctx context.Context, opts TraceV5Options) (string, error) {
	if err := v.check(ctx); err != nil {
		return "", err
	}
	return renderOpenedTraceNative(ctx, v.opened, opts)
}

type NativeEvidenceCoordinate struct {
	RequestID       string                           `json:"request_id"`
	TargetID        string                           `json:"target_id"`
	NodeID          string                           `json:"node_id"`
	Method          string                           `json:"method"`
	Outcome         string                           `json:"outcome"`
	CaptureComplete bool                             `json:"capture_complete"`
	Protocol        *graphprovenance.NativeObjectRef `json:"protocol"`
}

type NativeParentIdentity struct {
	Format     string `json:"format"`
	ID         string `json:"id"`
	ByteLength int    `json:"byte_length"`
}

// NativeReference is a derived occurrence projection. Free-form binding causes
// stay in original observations; binding request IDs address their evidence.
type NativeReference struct {
	RequestID         string                       `json:"request_id"`
	Ordinal           int                          `json:"ordinal"`
	SourceURI         string                       `json:"source_uri"`
	SourceRange       graph.Range                  `json:"source_range"`
	TargetNodeID      string                       `json:"target_node_id"`
	BoundSourceNodeID string                       `json:"bound_source_node_id"`
	BindingRequests   []string                     `json:"binding_requests"`
	BindingResolution acquisition.ResolutionStatus `json:"binding_resolution,omitempty"`
	GapClass          string                       `json:"gap_class,omitempty"`
}

// NativeInspection is explicitly derived, not a replacement native carrier.
// Completion is the owner's replay result, never calculated from graph counts.
type NativeInspection struct {
	Format                        string                         `json:"format"`
	Authority                     string                         `json:"authority"`
	Qualification                 string                         `json:"qualification"`
	Parent                        NativeParentIdentity           `json:"native_parent"`
	ExactBytesDigest              string                         `json:"exact_serialized_bytes_digest"`
	RequestedScope                acquisition.Request            `json:"requested_scope"`
	CompletionSemantics           string                         `json:"completion_semantics"`
	Completion                    *acquisition.RequestCompletion `json:"request_completion"`
	HistoricalAcquisitionComplete *bool                          `json:"historical_acquisition_complete,omitempty"`
	AnalyzedVersion               string                         `json:"analyzed_version"`
	Nodes                         []graph.Node                   `json:"nodes"`
	Calls                         []graph.Edge                   `json:"calls"`
	Definitions                   []graph.DefinitionOccurrence   `json:"definitions"`
	References                    []NativeReference              `json:"references"`
	Siblings                      []graph.SiblingCandidate       `json:"sibling_candidates"`
	MethodEvidence                map[string]map[string]string   `json:"method_evidence"`
	Evidence                      []NativeEvidenceCoordinate     `json:"evidence"`
}

// JSON returns caller-owned derived bytes, not mutable aliases into admission.
func (v *NativeTraceView) JSON(ctx context.Context) ([]byte, error) {
	report, err := v.report(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return raw, nil
}

func (v *NativeTraceView) report(ctx context.Context) (NativeInspection, error) {
	if err := v.check(ctx); err != nil {
		return NativeInspection{}, err
	}
	opened := v.opened
	g := nativeTraceGraph(opened)
	report := NativeInspection{
		Format: NativeInspectionFormat, Authority: "NON_AUTHORITATIVE_DERIVED_VIEW", Qualification: graphprovenance.NativeRecordQualification,
		Parent: NativeParentIdentity{Format: graphprovenance.NativeRecordFormat, ID: v.parent.ID, ByteLength: v.parent.Bytes}, ExactBytesDigest: v.exactDigest, RequestedScope: opened.Record.Intent.Request,
		CompletionSemantics: string(opened.Record.Intent.Request.CompletionPolicy), Completion: opened.Views.RequestCompletion,
		AnalyzedVersion: nativeAnalyzedVersion(opened), Nodes: g.Nodes, Calls: g.Edges, Definitions: opened.Views.Definitions,
		References: nativeReferences(opened.Views.References), Siblings: g.SiblingCandidates, MethodEvidence: nativeTraceFacets(opened), Evidence: []NativeEvidenceCoordinate{},
	}
	if report.Completion == nil {
		report.CompletionSemantics = "HISTORICAL_ACQUISITION_V1"
		complete := opened.Views.AcquisitionComplete
		report.HistoricalAcquisitionComplete = &complete
	}
	for _, row := range opened.Record.Operations {
		o := row.Observation
		report.Evidence = append(report.Evidence, NativeEvidenceCoordinate{RequestID: o.ID, TargetID: o.TargetID, NodeID: o.NodeID, Method: o.Method, Outcome: o.Outcome, CaptureComplete: o.CaptureComplete, Protocol: row.Protocol})
	}
	if err := ctx.Err(); err != nil {
		return NativeInspection{}, err
	}
	return report, nil
}

// Shared presentation projection for tree and JSON; completion stays owner-derived.
func nativeReferences(refs []acquisition.ReferenceOccurrence) []NativeReference {
	rows := []NativeReference{}
	for _, ref := range refs {
		row := NativeReference{RequestID: ref.RequestID, Ordinal: ref.Ordinal, SourceURI: ref.SourceURI, SourceRange: ref.SourceRange, TargetNodeID: ref.TargetNodeID, BoundSourceNodeID: ref.BoundSourceNodeID, BindingRequests: ref.BindingRequests, BindingResolution: ref.BindingResolution}
		if ref.Gap != "" {
			row.GapClass = "REFERENCES_UNAVAILABLE"
		}
		rows = append(rows, row)
	}
	return rows
}

func nativeAnalyzedVersion(opened graphprovenance.NativeOpened) string {
	if len(opened.Record.PostTraversal) == 0 {
		return graph.Unknown
	}
	analyzed := opened.Record.PostTraversal[0].AnalyzedVersion
	for _, post := range opened.Record.PostTraversal {
		if post.AnalyzedVersion != analyzed {
			return graph.Unknown
		}
	}
	return analyzed
}
