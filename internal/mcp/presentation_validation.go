package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	ac "lsp-trace/internal/acquisition"
	"reflect"
	"slices"

	am "lsp-trace/internal/acquisitionmanifest"
	gp "lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	pp "lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/publication"
)

// bindGroupedSession freezes host-resolved identity before producer effects.
// The same returned bytes govern execution and final delivery correspondence.
func (s *Server) bindGroupedSession(raw []byte) ([]byte, *operation.HostSession, *operation.Failure) {
	if s.AcquisitionSessionResolver == nil {
		return bytes.Clone(raw), nil, nil
	}
	var in groupedPresentationInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, nil, &operation.Failure{Code: operation.FailureInvalidInput, Err: err}
	}
	binding, failure := operation.ResolveHostSession(s.AcquisitionSessionResolver, in.SessionID, in.Generation)
	if failure != nil {
		return nil, nil, failure
	}
	id, generation := binding.Selector()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, nil, &operation.Failure{Code: operation.FailureInvalidInput, Err: err}
	}
	fields["session_id"], _ = json.Marshal(id)
	fields["generation"], _ = json.Marshal(generation)
	bound, err := json.Marshal(fields)
	if err != nil {
		return nil, nil, &operation.Failure{Code: operation.FailureInternal, Err: err}
	}
	return bound, binding, nil
}

type presentationOptions struct {
	Seed         uint64 `json:"seed"`
	PageRankTopK int    `json:"pagerank_top_k"`
	HubTopK      int    `json:"hub_top_k"`
}
type standalonePresentationInput struct {
	Input string `json:"input"`
	presentationOptions
}
type groupedPresentationInput struct {
	SessionID    string               `json:"session_id"`
	Generation   uint64               `json:"generation"`
	SeedManifest am.Manifest          `json:"seed_manifest"`
	GroupBy      string               `json:"group_by"`
	GroupOptions *presentationOptions `json:"group_options"`
}

// Close native numeric types before invoking an executor. Schema validation
// still owns closed members and required fields; this gate prevents overflow
// from reaching an executor even when a schema declares an unbounded integer.
func validatePresentationArguments(tool string, args map[string]any) error {
	grouped := tool == "lsp_trace_v3_slice" && args["group_by"] == "leiden"
	if tool != mcpcontract.ProgramCLeidenTool && !grouped {
		return nil
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	if grouped {
		var in groupedPresentationInput
		return json.Unmarshal(raw, &in)
	}
	var in standalonePresentationInput
	return json.Unmarshal(raw, &in)
}
func presentationRequest(input []byte, p presentationOptions, roots ...*publication.Root) pp.Request {
	var root *publication.Root
	if len(roots) == 1 {
		root = roots[0]
	}
	return pp.Request{Input: input, Seed: p.Seed, PageRankTopK: p.PageRankTopK, HubTopK: p.HubTopK, ArtifactStore: root}
}

func validatePresentationDelivery(ctx context.Context, tool string, request []byte, result operation.Result, roots ...*publication.Root) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if tool == mcpcontract.ProgramCLeidenTool {
		var in standalonePresentationInput
		if err := json.Unmarshal(request, &in); err != nil {
			return err
		}
		return pp.ValidateForRequest(ctx, result.Artifact, presentationRequest([]byte(in.Input), in.presentationOptions, roots...))
	}
	if tool != "lsp_trace_v3_slice" {
		return fmt.Errorf("presentation not requested")
	}
	var in groupedPresentationInput
	if err := json.Unmarshal(request, &in); err != nil {
		return err
	}
	if in.GroupBy != "leiden" || in.GroupOptions == nil {
		return fmt.Errorf("grouped presentation not requested")
	}
	var header struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(result.Artifact, &header); err != nil {
		return err
	}
	source := result.PresentationInput
	if header.SchemaVersion == pp.MixedVersion {
		var a pp.MixedArtifact
		if err := json.Unmarshal(result.Artifact, &a); err != nil {
			return err
		}
		if len(source) > 0 && !bytes.Equal(source, a.Result.Evidence) {
			return fmt.Errorf("producer and embedded evidence differ")
		}
		source = a.Result.Evidence
	}
	// Presentation v1 has no embedded V5. Only the exact producer-retained input
	// can supply it; never synthesize evidence from the request manifest or view.
	if len(source) == 0 {
		return fmt.Errorf("grouped presentation replay input unavailable")
	}
	if err := pp.ValidateForRequest(ctx, result.Artifact, presentationRequest(source, *in.GroupOptions, roots...)); err != nil {
		return err
	}
	var identity struct {
		Format string `json:"format"`
	}
	if err := json.Unmarshal(source, &identity); err != nil {
		return err
	}
	if identity.Format == gp.NativeRecordFormat {
		if len(roots) != 1 {
			return fmt.Errorf("native grouping delivery requires host root")
		}
		opened, err := gp.OpenNativeRecordBytes(ctx, roots[0], source, gp.NativeRetentionLimits{}, nil)
		if err != nil {
			return err
		}
		actual := opened.Record.Intent.Request
		if actual.Context.SessionID != in.SessionID || actual.Context.Generation != in.Generation {
			return fmt.Errorf("grouped native presentation session mismatch")
		}
		expected, err := in.SeedManifest.Request(am.SliceV3)
		if err != nil {
			return err
		}
		if actual.Mode != expected.Mode || !reflect.DeepEqual(actual.Root, expected.Root) || !slices.EqualFunc(actual.RequiredTargets, expected.RequiredTargets, func(a, b ac.Target) bool { return reflect.DeepEqual(a, b) }) || actual.TopmostSiblings != in.SeedManifest.Expansion.TopmostSiblings || !reflect.DeepEqual(actual.Limits, expected.Limits) {
			return fmt.Errorf("grouped native presentation manifest mismatch")
		}
		return ctx.Err()
	}
	return fmt.Errorf("grouped native delivery requires native acquisition evidence")
}
