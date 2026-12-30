// Package inventoryconsumer collects explicit inventory pages for native
// correspondence consumers. It is not an Owner, admission cache or CLI command.
package inventoryconsumer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/strictjson"
	st "lsp-trace/structure"
	"reflect"
)

// RestoreDetail keeps nested numeric lexemes and Go escaping intact; foreign
// consumers must pass the exact typed bytes rather than reserialize its document.
func RestoreDetail(ctx context.Context, raw []byte) ([]byte, error) {
	var detail struct {
		Version   string
		Structure json.RawMessage
	}
	if strictjson.RejectDuplicates(raw) != nil || json.Unmarshal(raw, &detail) != nil || detail.Version != "lsp-trace.inventory-capture-detail.v1" {
		return nil, fmt.Errorf("consumer: invalid typed detail")
	}
	canonical, err := json.Marshal(detail)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("consumer: noncanonical typed detail")
	}
	return readablejson.Restore(ctx, detail.Structure)
}

type Read func(selection []byte) ([]byte, error)
type part struct {
	Section, MemberID, Status, SHA256 string
	Offset, Total                     int
	Content                           []byte
}
type page struct {
	Revision string
	Total    int
	Next     string
}
type structure struct {
	Partition, Kind           string
	Proposal                  json.RawMessage
	Communities, CaptureRoots []json.RawMessage
	Capture                   *census.Reference
	Detail                    *publication.StoredObject
	Parts                     []part
}
type view struct {
	Run, Status                                string
	Coverage                                   json.RawMessage
	Structure                                  *structure
	Page                                       *page
	ReferenceEvidence, CaptureEvidence, Source json.RawMessage
}

func digest(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }

// CollectStructure explicitly reads every community/root row and detail/evidence
// part. Its locally materialized result feeds existing exact native assertions;
// the public product response remains bounded and never implicitly expanded.
func CollectStructure(ctx context.Context, read Read) ([]byte, error) {
	if ctx == nil || read == nil {
		return nil, fmt.Errorf("consumer: missing context/reader")
	}
	var base map[string]json.RawMessage
	var baseStructure map[string]json.RawMessage
	var identity view
	streams := map[string][]byte{}
	for _, kind := range []string{"communities", "roots", "detail", "evidence"} {
		cursor, revision := "", ""
		total, count := -1, 0
		seen := map[string]bool{}
		rows := []json.RawMessage{}
		var content []byte
		wholeDigest := ""
		wholeBytes := -1
		for {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			selection, _ := json.Marshal(map[string]any{"StructureRead": map[string]any{"Kind": kind, "Page": map[string]any{"Size": 2, "After": cursor}}})
			raw, err := read(selection)
			if err != nil {
				return nil, err
			}
			var v view
			if json.Unmarshal(raw, &v) != nil || v.Structure == nil || v.Page == nil || v.Structure.Kind != kind || v.Structure.Capture == nil || !v.Structure.Capture.Valid() || v.Structure.Detail == nil || !v.Structure.Detail.Valid() || v.Page.Total < 0 || v.Page.Revision == "" {
				return nil, fmt.Errorf("consumer: invalid %s page", kind)
			}
			if len(v.Structure.Proposal) != 0 || len(v.ReferenceEvidence) != 0 || len(v.CaptureEvidence) != 0 || len(v.Source) != 0 {
				return nil, fmt.Errorf("consumer: implicit expanded evidence")
			}
			if base == nil {
				identity = v
				if err = json.Unmarshal(raw, &base); err != nil {
					return nil, err
				}
				if err = json.Unmarshal(base["Structure"], &baseStructure); err != nil {
					return nil, err
				}
			} else if v.Run != identity.Run || v.Status != identity.Status || v.Structure.Partition != identity.Structure.Partition || !reflect.DeepEqual(v.Structure.Capture, identity.Structure.Capture) || !reflect.DeepEqual(v.Structure.Detail, identity.Structure.Detail) || !bytes.Equal(v.Coverage, identity.Coverage) {
				return nil, fmt.Errorf("consumer: changed run/partition/coverage")
			}
			if total < 0 {
				total, revision = v.Page.Total, v.Page.Revision
			}
			if total != v.Page.Total || revision != v.Page.Revision {
				return nil, fmt.Errorf("consumer: changed %s page", kind)
			}
			switch kind {
			case "communities":
				rows = append(rows, v.Structure.Communities...)
				count += len(v.Structure.Communities)
			case "roots":
				rows = append(rows, v.Structure.CaptureRoots...)
				count += len(v.Structure.CaptureRoots)
			default:
				for _, p := range v.Structure.Parts {
					if p.Section != kind || p.MemberID != "" || p.Status != "COMPLETE" || p.Offset != len(content) {
						return nil, fmt.Errorf("consumer: wrong part/offset")
					}
					if wholeBytes < 0 {
						wholeBytes, wholeDigest = p.Total, p.SHA256
					}
					if p.Total != wholeBytes || p.SHA256 != wholeDigest {
						return nil, fmt.Errorf("consumer: changed part binding")
					}
					content = append(content, p.Content...)
					count++
				}
			}
			if count > total {
				return nil, fmt.Errorf("consumer: excess %s rows/parts", kind)
			}
			cursor = v.Page.Next
			if cursor == "" {
				break
			}
			if seen[cursor] {
				return nil, fmt.Errorf("consumer: repeated cursor")
			}
			seen[cursor] = true
		}
		if count != total {
			return nil, fmt.Errorf("consumer: incomplete %s", kind)
		}
		if kind == "communities" || kind == "roots" {
			streams[kind], _ = json.Marshal(rows)
		} else {
			if len(content) != wholeBytes || digest(content) != wholeDigest {
				return nil, fmt.Errorf("consumer: incomplete/corrupt %s bytes", kind)
			}
			streams[kind] = content
		}
	}
	proposal, err := RestoreDetail(ctx, streams["detail"])
	if err != nil {
		return nil, err
	}
	stored := identity.Structure.Detail
	if len(streams["detail"]) != stored.Bytes || digest(streams["detail"]) != "sha256:"+stored.ID {
		return nil, fmt.Errorf("consumer: detail object identity mismatch")
	}
	var result st.CaptureResult
	if err := json.Unmarshal(proposal, &result); err != nil || result.Version != st.CaptureVersion || result.Capture != *identity.Structure.Capture {
		return nil, fmt.Errorf("consumer: capture detail correspondence")
	}
	roots, _ := json.Marshal(result.Roots)
	var wantRoots, gotRoots []json.RawMessage
	if json.Unmarshal(roots, &wantRoots) != nil || json.Unmarshal(streams["roots"], &gotRoots) != nil || len(wantRoots) != len(gotRoots) {
		return nil, fmt.Errorf("consumer: root correspondence")
	}
	for i := range wantRoots {
		if !bytes.Equal(wantRoots[i], gotRoots[i]) {
			return nil, fmt.Errorf("consumer: root correspondence")
		}
	}
	if result.Request.Mode == st.CaptureSubjects {
		if identity.Structure.Partition != "" || result.Numerical != nil || len(result.Communities) != 0 {
			return nil, fmt.Errorf("consumer: fabricated subject partition")
		}
	} else if result.Request.Mode != st.CaptureCommunities || digest(proposal) != identity.Structure.Partition {
		return nil, fmt.Errorf("consumer: detail/partition mismatch")
	}
	evidence, err := readablejson.Restore(ctx, streams["evidence"])
	if err != nil {
		return nil, err
	}
	if err := validateCaptureEvidence(ctx, evidence, result); err != nil {
		return nil, err
	}
	var communities []struct {
		ID      string
		Members []string
	}
	if json.Unmarshal(streams["communities"], &communities) != nil || len(communities) != len(result.Communities) {
		return nil, fmt.Errorf("consumer: community correspondence")
	}
	for i, c := range communities {
		if c.ID != result.Communities[i].ID || !reflect.DeepEqual(c.Members, result.Communities[i].Members) {
			return nil, fmt.Errorf("consumer: membership mismatch")
		}
	}
	baseStructure["Communities"], baseStructure["CaptureRoots"], baseStructure["Proposal"] = streams["communities"], streams["roots"], proposal
	base["Structure"], err = json.Marshal(baseStructure)
	if err != nil {
		return nil, err
	}
	base["CaptureEvidence"] = evidence
	delete(base, "Page") // No single public cursor describes this explicit collection.
	return json.Marshal(base)
}

// validateCaptureEvidence does not infer authority from transport checksums or
// projection omissions. Capture v3 inspection includes every byte needed to
// reconstruct the existing canonical CaptureCarrier: the two typed bodies and
// their exact original protocol byte arrays. Match that carrier to the capture
// reference already bound by the independently named detail object. No store,
// Git, provider session or fallback resolver is available to this consumer.
func validateCaptureEvidence(ctx context.Context, raw []byte, result st.CaptureResult) error {
	invalid := func() error { return fmt.Errorf("consumer: incomplete or contradictory named capture evidence") }
	var inspected census.CaptureInspection
	if strictjson.RejectDuplicates(raw) != nil || json.Unmarshal(raw, &inspected) != nil || inspected.Invocation == nil || inspected.State == nil {
		return invalid()
	}
	canonical, err := json.Marshal(inspected)
	if err != nil || !bytes.Equal(raw, canonical) {
		return invalid()
	}
	m := inspected.Manifest
	if m.Evidence == nil || *m.Evidence != result.Capture || m.Version != census.CaptureVersion || m.Qualification != census.CaptureQualification || inspected.SourceVerification != "DEFERRED" || inspected.ConsumerReadiness != "NOT_EVALUATED / NOT_ADMITTED" {
		return invalid()
	}
	invRaw, err := json.Marshal(inspected.Invocation)
	if err != nil {
		return err
	}
	stateRaw, err := json.Marshal(inspected.State)
	if err != nil {
		return err
	}
	identity := func(b []byte) sourceobject.Identity {
		return sourceobject.Identity{Digest: digest(b), ByteLength: uint64(len(b))}
	}
	state := inspected.State
	initialization, err := json.Marshal(state.Initialization)
	if err != nil {
		return err
	}
	pair := func(id string, params, result []byte) census.CaptureProtocolReference {
		return census.CaptureProtocolReference{ID: id, Params: identity(params), Result: identity(result)}
	}
	originals := census.CaptureOriginals{Initialization: identity(initialization), Initialize: pair("initialize", state.Initialization.Params, state.Initialization.Result)}
	for _, a := range state.Attempts {
		originals.Observations = append(originals.Observations, pair(a.ID, a.Params, a.Result))
	}
	carrier := census.CaptureCarrier{Version: census.CaptureVersion, Status: m.Status, Failure: m.Failure, Invocation: identity(invRaw), State: identity(stateRaw), Originals: originals}
	carrierRaw, err := json.Marshal(carrier)
	if err != nil {
		return err
	}
	if len(carrierRaw) != result.Capture.Bytes || digest(carrierRaw) != "sha256:"+result.Capture.ID {
		return invalid()
	}
	// The existing replay codec is deterministic and source-content verification
	// remains deferred. Empty attempt lists are permitted when replay admits them.
	inv, replayed, err := provider.ReplayCapture(invRaw, stateRaw)
	if err != nil {
		return fmt.Errorf("consumer: capture replay: %w", err)
	}
	if result.CaptureStatus != m.Status || result.CaptureFailure != m.Failure || result.Phase != replayed.Phase || result.Refusal != inv.Refusal || result.Encoding != replayed.Encoding || result.EncodingBasis != replayed.EncodingBasis || result.ContextStop != replayed.ContextStop {
		return invalid()
	}
	for _, p := range [][2]any{
		{result.Scope, inv.Scope}, {result.Plan, inv.Plan}, {result.SelectedSources, inv.Sources},
		{result.Traversals, replayed.Traversals}, {result.Anchors, replayed.Anchors}, {result.SupportSources, replayed.SupportSources},
		{result.OpenErrors, replayed.OpenErrors}, {result.OpenAttempted, replayed.OpenAttempted},
		{result.ContextBoundary, replayed.ContextBoundary}, {result.FinalContextStops, replayed.FinalContextStops},
	} {
		if !reflect.DeepEqual(p[0], p[1]) {
			return invalid()
		}
	}
	return ctx.Err()
}
