package inventory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	census "lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	"lsp-trace/internal/publication"
	rc "lsp-trace/internal/retainedcontext"
)

// Controlled native-format inputs, emitted through the original request producer.
// This does not assert captured-source provenance or semantic acceptance.
func retainedSample(t *testing.T, version string) (Batch, []byte, []byte) {
	t.Helper()
	b := sample(t)
	e := &b.Evidence[0]
	u := e.Unit
	u.InputID = "root"
	ref := publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: 1}
	m := rc.RetainedWorkspaceRootManifestV3{Version: rc.RetainedWorkspaceManifestVersionV3, SourceVersion: rc.RetainedWorkspaceStageVersionV3, RunID: strings.Repeat("b", 64), LeadID: "retained-root-000000", Root: census.MixedGroupingRoot{NodeID: "root"}, RootUnit: u, Seal: ref, GlobalPartition: ref, SealDigest: "sha256:" + ref.ID, GroupingDigest: "sha256:" + ref.ID, PolicyStatus: "CANDIDATE_UNQUALIFIED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Completeness: "UNKNOWN", Absence: "PROHIBITED"}
	helper := u
	helper.InputID = "helper"
	helper.Body = "func helper() {}"
	empty := u
	empty.InputID = "empty"
	empty.Body = ""
	missing := empty
	missing.InputID = "missing"
	shared := rc.RetainedWorkspaceSharedContextV3{Version: rc.RetainedWorkspaceSharedVersionV3, SourceVersion: m.SourceVersion, SealDigest: m.SealDigest, GroupingDigest: m.GroupingDigest, GlobalPartition: ref, PolicyStatus: m.PolicyStatus, SourceCeiling: m.SourceCeiling, Completeness: m.Completeness, Absence: m.Absence, Members: []rc.RetainedWorkspaceMemberContext{{NodeID: "root", Status: "RETAINED", Unit: u}, {NodeID: "helper", Status: "RETAINED", Unit: helper}, {NodeID: "missing", Status: "SOURCE_CONTEXT_UNAVAILABLE", Unit: missing}, {NodeID: "empty", Status: "RETAINED", Unit: empty}}, Relations: []census.MixedGroupingDisposition{{Kind: "CALLS", From: "root", To: "helper"}}}
	raw, _ := json.Marshal(shared)
	object := func(b []byte) publication.StoredObject {
		return publication.StoredObject{ID: strings.TrimPrefix(digest(b), "sha256:"), Bytes: len(b)}
	}
	m.SharedContext = object(raw)
	index := rc.RetainedWorkspaceSharedIndexV3{Version: rc.RetainedWorkspaceIndexVersionV3, SourceVersion: m.SourceVersion, SealDigest: m.SealDigest, GroupingDigest: m.GroupingDigest, GlobalPartition: ref, Original: m.SharedContext, ChunkBytes: rc.RetainedWorkspaceChunkBytesV3}
	for at := 0; at < len(raw); at += index.ChunkBytes {
		index.Chunks = append(index.Chunks, object(raw[at:min(at+index.ChunkBytes, len(raw))]))
	}
	ir, _ := json.Marshal(index)
	m.SharedIndex = object(ir)
	e.Trace, _ = json.Marshal(m)
	u.ID = digest(e.Trace)
	e.Unit = u
	e.Ref = EvidenceRef(u.ID)
	format := dr.FormatRetainedWorkspaceReferenceRequest
	if version == dr.RetainedDescribeContractV4 {
		format = dr.FormatRetainedWorkspaceReferenceRequestV4
	}
	var err error
	e.Request, err = format(u, e.Trace, 1000, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	e.Retained = &RetainedInput{Manifest: e.Trace, SharedContext: raw, SharedIndex: ir}
	return b, raw, ir
}

func TestRetainedPacketAdapter(t *testing.T) {
	for _, version := range []string{"RETAINED_WORKSPACE_REFERENCE_V3", dr.RetainedDescribeContractV4} {
		t.Run(version, func(t *testing.T) {
			b, raw, ir := retainedSample(t, version)
			b.Evidence[0].Retained = &RetainedInput{Manifest: b.Evidence[0].Trace, SharedContext: raw, SharedIndex: ir}
			o, err := New(filepath.Join(t.TempDir(), "run.json"), func(context.Context, Scope) (Batch, error) { return b, nil })
			if err != nil {
				t.Fatal(err)
			}
			run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
			if err != nil {
				t.Fatal(err)
			}
			ready(t, o, run)
			v, _ := firstItemRead(o, run)
			p := readPacket(t, o, run, v.Items[0].Task)
			if p.Root != "root" {
				t.Fatal("retained root missing")
			}
			retainedJourney(t, o, run, version, b.Evidence[0])
		})
	}
}
