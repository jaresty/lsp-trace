package inventory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	dr "lsp-trace/internal/describerequest"
	"lsp-trace/internal/publication"
	rc "lsp-trace/internal/retainedcontext"
)

func TestRetainedOrderedChunks(t *testing.T) {
	b, _, _ := retainedSample(t, dr.RetainedDescribeContractV4)
	e := &b.Evidence[0]
	var m rc.RetainedWorkspaceRootManifestV3
	var shared rc.RetainedWorkspaceSharedContextV3
	_ = json.Unmarshal(e.Trace, &m)
	_ = json.Unmarshal(e.Retained.SharedContext, &shared)
	shared.Members[1].Unit.Body = strings.Repeat("claim-critical retained source α\n", 4000)
	raw, _ := json.Marshal(shared)
	object := func(b []byte) publication.StoredObject {
		return publication.StoredObject{ID: strings.TrimPrefix(digest(b), "sha256:"), Bytes: len(b)}
	}
	m.SharedContext = object(raw)
	var index rc.RetainedWorkspaceSharedIndexV3
	_ = json.Unmarshal(e.Retained.SharedIndex, &index)
	index.Original = m.SharedContext
	index.Chunks = nil
	for at := 0; at < len(raw); at += index.ChunkBytes {
		index.Chunks = append(index.Chunks, object(raw[at:min(at+index.ChunkBytes, len(raw))]))
	}
	ir, _ := json.Marshal(index)
	m.SharedIndex = object(ir)
	e.Retained.SharedContext = raw
	rebindRetained(t, e, m, ir, dr.RetainedDescribeContractV4)
	if err := validateBatch(b); err != nil {
		t.Fatal(err)
	}
	o, err := New(filepath.Join(t.TempDir(), "run.json"), func(context.Context, Scope) (Batch, error) { return b, nil })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if err != nil {
		t.Fatal(err)
	}
	ready(t, o, run)
	task := retainedTask(t, o, run)
	p := retainedRead(t, o, run, PacketRequest{Task: task, Members: []string{"helper"}})
	sections := packetSections(p)
	if string(sections["member:helper"]) != shared.Members[1].Unit.Body {
		t.Fatal("multichunk member source changed")
	}
	if len(sections["shared-context:root"]) != 0 {
		t.Fatal("selective V4 response loaded complete shared context")
	}
	// Rebind both manifest and request to the altered index: the supplied backing
	// must still match every chunk in order, not just the overall context digest.
	index.Chunks[0], index.Chunks[1] = index.Chunks[1], index.Chunks[0]
	ir, _ = json.Marshal(index)
	m.SharedIndex = object(ir)
	rebindRetained(t, e, m, ir, dr.RetainedDescribeContractV4)
	if err := validateBatch(b); err == nil {
		t.Fatal("reordered original chunk correspondence accepted")
	}
}
