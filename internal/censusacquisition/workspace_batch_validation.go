package censusacquisition

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisitionmanifest"
	"lsp-trace/internal/graphprovenance"
)

// ValidateWorkspaceBatchArtifact is a pure public V3/V2 admission check, not
// publication authority. It preserves the entire raw carrier and makes no claim
// of traversal completeness: accounted partial/unavailable targets (including
// zero reached nodes) are valid when the public semantic validators admit them.
// V3 has no SeedSpec or transport RequestID. Canonical seeds are reconciled to
// BatchRequest here; transport RequestID is bound by the producer's authority.
func ValidateWorkspaceBatchArtifact(raw []byte, request BatchRequest, workspace string) error {
	if err := request.Session.Validate(); err != nil {
		return err
	}
	if len(request.Targets) == 0 || workspace == "" || !filepath.IsAbs(workspace) || filepath.Clean(workspace) != workspace {
		return fmt.Errorf("nonempty batch and canonical workspace required")
	}
	if err := ValidateBatchSeeds(request, workspace); err != nil {
		return err
	}
	if version, err := graphprovenance.ValidateFor(raw, graphprovenance.Family, "v3"); err != nil || version != graphprovenance.VersionV3 {
		return fmt.Errorf("invalid public V3 batch: %w", err)
	}
	var outer graphprovenance.EvidenceV3
	if err := json.Unmarshal(raw, &outer); err != nil {
		return err
	}
	if outer.SessionID != request.Session.SessionID || outer.Generation != request.Session.Generation {
		return fmt.Errorf("workspace batch outer identity mismatch")
	}
	embedded, err := base64.StdEncoding.DecodeString(outer.GraphProvenanceV2)
	if err != nil {
		return err
	}
	if version, err := graphprovenance.ValidateFor(embedded, graphprovenance.Family, "v2"); err != nil || version != graphprovenance.VersionV2 {
		return fmt.Errorf("invalid public V2 batch: %w", err)
	}
	var inner graphprovenance.EvidenceV2
	if err := json.Unmarshal(embedded, &inner); err != nil {
		return err
	}
	if inner.WorkspaceURI != (&url.URL{Scheme: "file", Path: workspace}).String() {
		return fmt.Errorf("workspace batch workspace mismatch")
	}
	a := inner.Acquisition
	if a.Policy != acquisition.MixedRelationPolicy || a.Request.Mode != acquisition.Slice {
		return fmt.Errorf("workspace batch requires public mixed SLICE evidence")
	}
	if err := acquisition.ValidateResult(a); err != nil {
		return err
	}
	if a.Request.Context.SessionID != request.Session.SessionID || a.Request.Context.Generation != request.Session.Generation {
		return fmt.Errorf("workspace batch acquisition identity mismatch")
	}
	manifest := request.AcquisitionManifest(acquisitionmanifest.Limits{})
	expected := append([]acquisitionmanifest.Target{manifest.Root}, manifest.RequiredTargets...)
	retained := append([]acquisition.Target{a.Request.Root}, a.Request.RequiredTargets...)
	if len(retained) != len(expected) || len(a.Targets) != len(expected) {
		return fmt.Errorf("workspace batch target accounting mismatch")
	}
	for i, want := range expected {
		matches := func(got acquisition.Target) bool {
			return got.ID == want.ID && reflect.DeepEqual(got.Locator, want.Locator) && got.DownDepth == request.DownDepth && got.UpDepth == request.UpDepth
		}
		if !matches(retained[i]) || !matches(a.Targets[i].Requested) {
			return fmt.Errorf("workspace batch target %d identity/order/locator/depth mismatch", i)
		}
	}
	return nil
}
