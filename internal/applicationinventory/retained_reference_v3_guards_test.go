//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

func TestRetainedReferenceV3PageArithmetic(t *testing.T) {
	total := int(^uint(0) >> 1)
	quote, count, err := chunkPageQuote(total, 1024, total-1, 32768)
	expected := uint64(8*1024 + 6*32767 + 2 + 16384)
	if err != nil || count != 1 || quote != expected {
		t.Fatalf("checked final partial chunk quote: got %d/%d/%v want %d/1/nil", quote, count, err, expected)
	}
}

func TestRetainedReferenceV3ReadGuards(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := context.Background()
	work, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	binding := work.Records[0].Binding
	packet, err := s.RecordPacket(ctx, binding)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := sc.ParseRetainedWorkspaceReferenceEvidenceV3(packet.Evidence, binding.RunID, binding.LeadID)
	if err != nil {
		t.Fatal(err)
	}
	indexRaw, err := publication.ReadObject(s.Root, sc.RetainedWorkspaceIndexPrefixV3, manifest.SharedIndex)
	if err != nil {
		t.Fatal(err)
	}
	index, err := sc.ValidateRetainedWorkspaceIndexV3(indexRaw, manifest)
	if err != nil {
		t.Fatal(err)
	}
	// A page uses the immutable chunk index, not a hidden full-object read.
	sharedPath := filepath.Join(s.Directory, sc.RetainedWorkspaceSharedPrefixV3+manifest.SharedContext.ID+".json")
	if err = os.Rename(sharedPath, sharedPath+".held"); err != nil {
		t.Fatal(err)
	}
	_, pageErr := s.RecordRead(ctx, task.TaskID, binding, "shared-context", 0, 32768)
	if err = os.Rename(sharedPath+".held", sharedPath); err != nil {
		t.Fatal(err)
	}
	if pageErr != nil {
		t.Fatal("page reopened full shared object", pageErr)
	}
	initial, _, err := s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*RecordBinding)
	}{
		{"version", func(b *RecordBinding) { b.Version = "wrong" }},
		{"run", func(b *RecordBinding) { b.RunID = strings.Repeat("f", 64) }},
		{"index", func(b *RecordBinding) { b.Index = 1 }},
		{"lead", func(b *RecordBinding) { b.LeadID = work.Records[1].LeadID }},
		{"digest", func(b *RecordBinding) { b.SHA256 = "sha256:" + strings.Repeat("e", 64) }},
		{"bytes", func(b *RecordBinding) { b.Bytes++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := binding
			tc.mutate(&b)
			if _, e := s.RecordRead(ctx, task.TaskID, b, "shared-context", 0, 32768); e == nil {
				t.Fatal("wrong binding accepted")
			}
		})
	}
	for _, tc := range []struct {
		name, artifact string
		offset, limit  int
	}{
		{"path", "../shared-context", 0, 32768}, {"digest-selector", manifest.SharedContext.ID, 0, 32768},
		{"negative", "shared-context", -1, 1}, {"EOF", "shared-context", manifest.SharedContext.Bytes, 1},
		{"overflow", "shared-context", int(^uint(0) >> 1), 32768}, {"zero", "shared-context", 0, 0}, {"oversize", "shared-context", 0, 32769},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, e := s.RecordRead(ctx, task.TaskID, binding, tc.artifact, tc.offset, tc.limit); e == nil {
				t.Fatal("invalid selector/page accepted")
			}
		})
	}
	if _, e := s.RecordRead(ctx, strings.Repeat("f", 64), binding, "shared-context", 0, 32768); e == nil {
		t.Fatal("stale task accepted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := s.RecordRead(cancelled, task.TaskID, binding, "shared-context", 0, 32768); !errors.Is(e, context.Canceled) {
		t.Fatalf("cancel identity: %v", e)
	}
	for _, tc := range []struct {
		name, prefix string
		ref          publication.StoredObject
	}{
		{"index", sc.RetainedWorkspaceIndexPrefixV3, manifest.SharedIndex},
		{"chunk", sc.RetainedWorkspaceChunkPrefixV3, index.Chunks[0]},
	} {
		t.Run(tc.name+"-missing-spent", func(t *testing.T) {
			path := filepath.Join(s.Directory, tc.prefix+tc.ref.ID+".json")
			if e := os.Rename(path, path+".held"); e != nil {
				t.Fatal(e)
			}
			before, _, e := s.head(task.RunID)
			if e != nil {
				t.Fatal(e)
			}
			_, readErr := s.RecordRead(ctx, task.TaskID, binding, "shared-context", 0, 32768)
			if e = os.Rename(path+".held", path); e != nil {
				t.Fatal(e)
			}
			if readErr == nil {
				t.Fatal("missing reference accepted")
			}
			after, _, e := s.head(task.RunID)
			if e != nil || after.Used <= before.Used {
				t.Fatal("failed fetch not spent", e)
			}
		})
		t.Run(tc.name+"-tamper", func(t *testing.T) {
			path := filepath.Join(s.Directory, tc.prefix+tc.ref.ID+".json")
			raw, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			changed := append([]byte(nil), raw...)
			changed[len(changed)/2] ^= 1
			if e = os.WriteFile(path, changed, 0600); e != nil {
				t.Fatal(e)
			}
			_, readErr := s.RecordRead(ctx, task.TaskID, binding, "shared-context", 0, 32768)
			if e = os.WriteFile(path, raw, 0600); e != nil {
				t.Fatal(e)
			}
			if readErr == nil {
				t.Fatal("tampered reference accepted")
			}
		})
	}
	// Force a real competing reservation between the outer read's exact head
	// snapshot and page CAS; no retry or automatic rebase is permitted.
	_, err = s.recordReadReference(ctx, task.TaskID, binding, "shared-context", 0, 32768, func(string) {
		done := make(chan error, 1)
		go func() { _, e := s.RecordRead(ctx, task.TaskID, binding, "shared-context", 0, 32768); done <- e }()
		if e := <-done; e != nil {
			t.Fatal("competing read", e)
		}
	})
	if err == nil {
		t.Fatal("CAS conflict silently rebased")
	}
	cancelDuring, stop := context.WithCancel(ctx)
	_, err = s.recordReadReference(cancelDuring, task.TaskID, binding, "shared-context", 0, 32768, func(string) { stop() })
	if !errors.Is(err, context.Canceled) {
		t.Fatal("in-flight cancellation", err)
	}
	final, _, err := s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if final.TaskID != initial.TaskID || final.Deadline != initial.Deadline || final.RunDeadline != initial.RunDeadline || final.SemanticNS != initial.SemanticNS {
		t.Fatal("fetch renewed semantic lease")
	}
	page, err := s.RecordRead(ctx, task.TaskID, binding, "shared-context", 0, 32768)
	if err != nil || len(page.Data) == 0 {
		t.Fatal("valid read after failures", err)
	}
	// Root, seal, source-version and index mutations are rejected by the strict
	// local representation parser rather than a schema allowlist.
	for _, field := range []string{"root", "seal", "index", "version"} {
		var evidence map[string]json.RawMessage
		if json.Unmarshal(packet.Evidence, &evidence) != nil {
			t.Fatal("evidence")
		}
		var m sc.RetainedWorkspaceRootManifestV3
		if json.Unmarshal(evidence["Trace"], &m) != nil {
			t.Fatal("trace")
		}
		switch field {
		case "root":
			m.LeadID = work.Records[1].LeadID
		case "seal":
			m.SealDigest = "sha256:" + strings.Repeat("f", 64)
		case "index":
			m.SharedIndex.ID = strings.Repeat("f", 64)
		case "version":
			m.SourceVersion = sc.RetainedWorkspaceStageVersionV2
		}
		evidence["Trace"], _ = json.Marshal(m)
		raw, _ := json.Marshal(evidence)
		if _, e := sc.ParseRetainedWorkspaceReferenceEvidenceV3(raw, binding.RunID, binding.LeadID); e == nil {
			t.Fatalf("%s mutation accepted", field)
		}
	}
}

func TestRetainedReferenceV3CompletionUnavailable(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := context.Background()
	work, e := s.Work(ctx, task.RunID)
	if e != nil {
		t.Fatal(e)
	}
	binding := work.Records[0].Binding
	packet, e := s.RecordPacket(ctx, binding)
	if e != nil {
		t.Fatal(e)
	}
	m, e := sc.ParseRetainedWorkspaceReferenceEvidenceV3(packet.Evidence, binding.RunID, binding.LeadID)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := publication.ReadObject(s.Root, sc.RetainedWorkspaceIndexPrefixV3, m.SharedIndex)
	if e != nil {
		t.Fatal(e)
	}
	index, e := sc.ValidateRetainedWorkspaceIndexV3(raw, m)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(filepath.Join(s.Directory, sc.RetainedWorkspaceChunkPrefixV3+index.Chunks[0].ID+".json")); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SubmitRecord(ctx, task.TaskID, binding, recordAnswer()); e == nil {
		t.Fatal("completion accepted missing referenced chunk")
	}
	work, e = s.Work(ctx, task.RunID)
	if e != nil {
		t.Fatal(e)
	}
	if work.Records[0].Description != nil {
		t.Fatal("failed verification published a description")
	}
}
