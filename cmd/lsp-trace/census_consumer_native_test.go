//go:build darwin || linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
	census "lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

// In-memory native-shaped transport: no retained store, providers or acquisition.
// Every evidence fixture must independently pass the real native parser.
type consumerNativeFixture struct {
	work        ai.WorkManifest
	current     ai.DurableTask
	packet      ai.RecordEvidencePacket
	manifest    sc.RetainedWorkspaceRootManifestV3
	backing     []byte
	sharedIndex []byte
	reads       int
	corruptPage bool
}

func (f *consumerNativeFixture) Work(context.Context, string) (ai.WorkManifest, error) {
	return f.work, nil
}
func (f *consumerNativeFixture) Task(context.Context, string, string) (ai.DurableTask, error) {
	return f.current, nil
}
func (f *consumerNativeFixture) RecordPacket(context.Context, ai.RecordBinding) (ai.RecordEvidencePacket, error) {
	return f.packet, nil
}
func (f *consumerNativeFixture) RecordRead(_ context.Context, task string, b ai.RecordBinding, artifact string, offset, limit int) (ai.RecordReferencePage, error) {
	f.reads++
	end := min(offset+limit, len(f.backing))
	p := ai.RecordReferencePage{Binding: b, TaskID: task, Artifact: artifact, Offset: offset, Next: end, Total: len(f.backing), Index: f.manifest.SharedIndex, Original: f.manifest.SharedContext, Data: f.backing[offset:end]}
	if f.corruptPage {
		p.TaskID = "cross-task"
	}
	return p, nil
}
func consumerNative(t *testing.T, schema string, source ...string) *consumerNativeFixture {
	t.Helper()
	body := "func root() {}"
	root := "root"
	if len(source) > 1 {
		root = source[1]
	}
	if len(source) > 0 {
		body = source[0]
	}
	digest := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	ref := publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: 1}
	run := strings.Repeat("b", 64)
	lead := "retained-root-000000"
	unit := tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, ID: "sha256:" + strings.Repeat("c", 64), InputID: "root", URI: "file:///synthetic.go", Body: body, SourceDigest: "sha256:" + digest([]byte(body)), ClaimCeiling: tp.PrivateSourceCeiling, SessionID: "synthetic", Workspace: "file:///synthetic", SymbolID: "root", PositionEncoding: "utf-16"}
	if root != "root" {
		unit.InputID, unit.SymbolID, unit.URI = root, root, "file:///"+root+".go"
	}
	m := sc.RetainedWorkspaceRootManifestV3{Version: sc.RetainedWorkspaceManifestVersionV3, SourceVersion: sc.RetainedWorkspaceStageVersionV3, RunID: run, LeadID: lead, Root: census.MixedGroupingRoot{NodeID: root}, RootUnit: unit, Seal: ref, GlobalPartition: ref, SharedIndex: ref, SealDigest: "sha256:" + ref.ID, GroupingDigest: "sha256:" + ref.ID, PolicyStatus: "CANDIDATE_UNQUALIFIED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Completeness: "UNKNOWN", Absence: "PROHIBITED"}
	s := sc.RetainedWorkspaceSharedContextV3{Version: sc.RetainedWorkspaceSharedVersionV3, SourceVersion: m.SourceVersion, SealDigest: m.SealDigest, GroupingDigest: m.GroupingDigest, GlobalPartition: m.GlobalPartition, PolicyStatus: m.PolicyStatus, SourceCeiling: m.SourceCeiling, Completeness: m.Completeness, Absence: m.Absence, Members: []sc.RetainedWorkspaceMemberContext{{NodeID: root, Status: "RETAINED", Unit: unit}}}
	backing, _ := json.Marshal(s)
	m.SharedContext = publication.StoredObject{ID: digest(backing), Bytes: len(backing)}
	index := sc.RetainedWorkspaceSharedIndexV3{Version: sc.RetainedWorkspaceIndexVersionV3, SourceVersion: m.SourceVersion, SealDigest: m.SealDigest, GroupingDigest: m.GroupingDigest, GlobalPartition: m.GlobalPartition, Original: m.SharedContext, ChunkBytes: sc.RetainedWorkspaceChunkBytesV3}
	for at := 0; at < len(backing); at += index.ChunkBytes {
		chunk := backing[at:min(at+index.ChunkBytes, len(backing))]
		index.Chunks = append(index.Chunks, publication.StoredObject{ID: digest(chunk), Bytes: len(chunk)})
	}
	sharedIndex, _ := json.Marshal(index)
	m.SharedIndex = publication.StoredObject{ID: digest(sharedIndex), Bytes: len(sharedIndex)}
	manifest, _ := json.Marshal(m)
	unit.ID = "sha256:" + digest(manifest)
	format := dr.FormatRetainedWorkspaceReferenceRequestV4
	if schema == sc.RetainedWorkspaceEvidenceVersionV3 {
		format = dr.FormatRetainedWorkspaceReferenceRequest
	}
	q, e := format(unit, manifest, 1000, 1<<20)
	if e != nil {
		t.Fatal("native request fixture", e)
	}
	host := dw.ResponseHostV2{RequestRecordID: q.RecordID, MessageID: q.Envelope.MessageID, AttemptID: lead, Consumer: dw.ConsumerIdentityV2{Resolution: dw.ConsumerUnresolvedV2, AlternativeID: "OUTWARD_CONSUMER_UNRESOLVED"}, Pins: dw.HostPinsV2{PromptSHA256: "sha256:" + q.Envelope.InputSHA256}, Provenance: dw.HostProvenanceV2{PacketID: unit.ID, RequestLineageIdentity: q.Lineage.LineageIdentity}, Custody: dw.HostCustodyV2{GraphDigest: unit.ID, CaptureID: unit.SessionID}}
	evidence := struct {
		Schema, RunID, LeadID, Interpreter string
		Unit                               tp.PrivateSourceUnit
		Request                            dr.Record
		Host                               dw.ResponseHostV2
		Limits                             dw.SuppliedResponseLimits
		Trace                              json.RawMessage
	}{schema, run, lead, "synthetic", unit, q, host, dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}, manifest}
	raw, _ := json.Marshal(evidence)
	if _, e = sc.ParseRetainedWorkspaceReferenceEvidence(raw, run, lead); e != nil {
		t.Fatal("fixture must remain natively valid", schema, e)
	}
	b := ai.RecordBinding{Version: ai.RecordsVersionV1, RunID: run, LeadID: lead, SHA256: "sha256:" + digest(raw), Bytes: len(raw)}
	task := ai.DurableTask{RunID: run, TaskID: "task", Phase: "Published", Status: "PUBLISHED"}
	return &consumerNativeFixture{work: ai.WorkManifest{Task: task, Records: []ai.RecordWork{{Index: 0, LeadID: lead, Binding: b}}}, current: task, packet: ai.RecordEvidencePacket{Binding: b, Evidence: raw}, manifest: m, backing: backing, sharedIndex: sharedIndex}
}
func TestConsumerNativeChain(t *testing.T) {
	for _, tc := range []string{"v4", "v3", "unpublished", "wrong-binding", "packet-binding", "cross-page", "corrupt-backing", "changed-task", "changed-status", "changed-run"} {
		t.Run(tc, func(t *testing.T) {
			schema := sc.RetainedWorkspaceEvidenceVersionV4
			if tc == "v3" {
				schema = sc.RetainedWorkspaceEvidenceVersionV3
			}
			f := consumerNative(t, schema)
			b := f.packet.Binding
			switch tc {
			case "unpublished":
				f.work.Task.Phase = "Describe"
				f.current = f.work.Task
			case "wrong-binding":
				b.SHA256 = "wrong"
			case "packet-binding":
				f.packet.Binding.SHA256 = "wrong"
			case "cross-page":
				f.corruptPage = true
			case "corrupt-backing":
				f.backing[0] = '['
			case "changed-task":
				f.current.TaskID = "other"
			case "changed-status":
				f.current.Status = "PENDING"
			case "changed-run":
				f.current.RunID = "other"
			}
			d, e := censusReadViewProfile(context.Background(), f, "/synthetic", f.work.Task.TaskID, b, "root", "-", "json", true)
			if tc == "v4" {
				if e != nil || d.Content != "func root() {}" || d.Page.BackingReadCalls != f.reads || f.reads < 1 || d.Page.BackingDecodedBytes != len(f.backing) {
					t.Fatal("P3 positive native chain", e)
				}
				return
			}
			if e == nil || d.Content != "" {
				t.Fatal("P2/P3 native chain refusal", tc)
			}
			if tc == "v3" || tc == "unpublished" || tc == "wrong-binding" || tc == "packet-binding" {
				if f.reads != 0 {
					t.Fatal("P2 ineligible backing read", tc)
				}
			}
		})
	}
	t.Log("P2/P3 native-valid V3 refused before backing; V4 accounted chain, cross-bindings, integrity and final task checked")
}
