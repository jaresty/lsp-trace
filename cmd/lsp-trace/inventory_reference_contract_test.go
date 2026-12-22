package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

func referenceTestLimit(n uint64) *uint64 { return &n }

type referenceCountingStore struct {
	store     *sourceobject.Store
	gets      map[sourceobject.Identity]int
	publishes map[sourceobject.Identity]int
	corrupt   bool
}

func (s *referenceCountingStore) Publish(b []byte) (sourceobject.Identity, error) {
	id, err := s.store.Publish(b)
	if err == nil {
		s.publishes[id]++
	}
	return id, err
}
func (s *referenceCountingStore) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	s.gets[id]++
	o, err := s.store.Get(id)
	if err == nil && s.corrupt {
		o.Bytes = append(o.Bytes, '!')
	}
	return o, err
}
func (s *referenceCountingStore) reset() { s.gets = map[sourceobject.Identity]int{} }

type referenceFixture struct {
	owner                 *inv.Owner
	run                   inv.RunID
	path, root, workspace string
	deps                  inv.ReferenceDependencies
	store                 *referenceCountingStore
	batch                 inv.Batch
	raw                   []byte
	record                provider.Record
	retained              provider.RetainedRecord
}

func newReferenceFixture(t *testing.T) *referenceFixture {
	t.Helper()
	dir := t.TempDir()
	f := &referenceFixture{path: filepath.Join(dir, "inventory.json"), root: filepath.Join(dir, "objects"), workspace: filepath.Join(dir, "workspace")}
	for _, p := range []string{f.root, f.workspace} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"a.go": "package p\n// λ fixture\nfunc A() { B() }\nfunc B() {}\n", "b.go": "package p\n// λ fixture\nfunc A() { B() }\nfunc B() {}\n", "c.go": "package p\nfunc C() { D() }\nfunc D() {}\n", "empty.go": ""} {
		if err := os.WriteFile(filepath.Join(f.workspace, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := inventorySourceConfig{Workspace: f.workspace, Roots: []string{"."}, DownDepth: 1, UpDepth: 1, Command: os.Args[0], Args: []string{"-test.run=^TestInventorySourcePeer$"}, Env: []string{"INVENTORY_SOURCE_PEER=1"}}
	embedded, err := inventorySourceAcquire(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	f.record = *embedded.Source
	f.raw, err = json.Marshal(f.record)
	if err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(f.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	f.store = &referenceCountingStore{store: objects, gets: map[sourceobject.Identity]int{}, publishes: map[sourceobject.Identity]int{}}
	f.deps = inv.ReferenceDependencies{Artifacts: root, Objects: f.store}
	f.batch, err = inv.ReferenceBatch(context.Background(), f.raw, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := publication.ReadObject(f.deps.Artifacts, "inventory-provider-", f.batch.Reference.Acquisition)
	if err != nil {
		t.Fatal(err)
	}
	var artifact struct{ Provider provider.RetainedRecord }
	if err := json.Unmarshal(metadata, &artifact); err != nil {
		t.Fatal(err)
	}
	f.retained = artifact.Provider
	f.owner, err = inv.NewReference(f.path, func(context.Context, inv.Scope) (inv.Batch, error) { return f.batch, nil }, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	f.run, err = f.owner.Start(context.Background(), inv.Scope{Roots: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		v, e := f.owner.Read(f.run, inv.Selection{})
		if e != nil {
			t.Fatal(e)
		}
		if v.Status != "acquiring" {
			if v.Status != "ready" {
				t.Fatalf("acquisition: %+v", v)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("reference acquisition timed out")
		}
		time.Sleep(time.Millisecond)
	}
	if err := os.RemoveAll(f.workspace); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(f.workspace); !os.IsNotExist(err) {
		t.Fatal("workspace remains available", err)
	}
	f.owner, err = inv.ReopenReference(f.path, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	f.store.reset()
	return f
}
func (f *referenceFixture) read(t *testing.T, s inv.Selection) inv.View {
	t.Helper()
	v, err := f.owner.Read(f.run, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func (f *referenceFixture) first(t *testing.T) inv.Task {
	t.Helper()
	v := f.read(t, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	if len(v.Index) != 6 {
		t.Fatalf("tasks=%d", len(v.Index))
	}
	return v.Index[0].Task
}
func (f *referenceFixture) packet(t *testing.T, task inv.Task, members []string) inv.View {
	t.Helper()
	return f.read(t, inv.Selection{Packet: &inv.PacketRequest{Task: task, Members: members, Page: inv.PageRequest{Size: 100}}})
}
func assertReferenceGetIdentities(t *testing.T, store *referenceCountingStore, global []sourceobject.Identity, selected ...sourceobject.Identity) {
	t.Helper()
	want := map[sourceobject.Identity]bool{}
	for _, id := range global {
		want[id] = true
	}
	for _, id := range selected {
		want[id] = true
	}
	for id, count := range store.gets {
		if !want[id] || count != 1 {
			t.Fatalf("unexpected/repeated Get identity %+v count=%d", id, count)
		}
	}
	for id := range want {
		if store.gets[id] != 1 {
			t.Fatalf("required Get identity absent %+v", id)
		}
	}
}
func TestInventoryReferenceStorageAndSelection(t *testing.T) {
	f := newReferenceFixture(t)
	uniqueSources := map[sourceobject.Identity]bool{}
	for _, s := range f.batch.Reference.Sources {
		uniqueSources[s.Object] = true
	}
	if len(f.batch.Reference.Sources) != 4 || len(uniqueSources) != 3 {
		t.Fatal("source identity dedup")
	}
	globalObjects, err := provider.GlobalReferenceObjects(f.retained)
	allObjects := map[sourceobject.Identity]bool{}
	for _, id := range globalObjects {
		allObjects[id] = true
	}
	for id := range uniqueSources {
		allObjects[id] = true
	}
	if err != nil || len(allObjects) != len(f.store.publishes) {
		t.Fatal("retained object inventory", err)
	}
	for _, n := range f.store.publishes {
		if n != 1 {
			t.Fatal("published a distinct object more than once")
		}
	}
	before, err := os.ReadDir(f.root)
	if err != nil {
		t.Fatal(err)
	}
	again, err := inv.ReferenceBatch(context.Background(), f.raw, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadDir(f.root)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, f.batch) || len(before) != len(after) || len(after) != len(allObjects)+1 {
		t.Fatalf("non-idempotent publication: %d/%d", len(before), len(after))
	}
	carrier, err := publication.ReadObject(f.deps.Artifacts, "inventory-provider-", f.batch.Reference.Acquisition)
	if err != nil || bytes.Equal(carrier, f.raw) {
		t.Fatal("full original carrier still persisted", err)
	}
	validated, err := provider.ValidateRetained(f.retained, f.store)
	if err != nil || validated.Scope().Context != f.record.Scope.Context {
		t.Fatal("native correspondence", err)
	}
	f.store.reset()
	task := f.first(t)
	for _, s := range []inv.Selection{{}, {Grouping: true}, {Coverage: &inv.PageRequest{Size: 100}}} {
		v := f.read(t, s)
		if v.ReferenceValidation != "REFERENCE_METADATA_BOUND; SEMANTIC_AND_CONTENT_VALIDATION_DEFERRED" {
			t.Fatal("metadata overclaimed replay")
		}
	}
	if len(f.store.gets) != 0 {
		t.Fatal("metadata read fetched source objects")
	}
	exportView := f.read(t, inv.Selection{Export: &inv.ReferenceExportRequest{}})
	exported := exportView.References
	assertReferenceGetIdentities(t, f.store, globalObjects)
	if !reflect.DeepEqual(exportView.ReferenceGlobalDependencies, globalObjects) || len(f.store.gets) != len(globalObjects) || len(exportView.ReferenceContentVerified) != 0 || exported.ContentValidation != "DEFERRED_NOT_READ" || exported.Validation != "GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY" {
		t.Fatal("export dependency/content status incorrect")
	}
	for _, count := range f.store.gets {
		if count != 1 {
			t.Fatal("export repeated object Get")
		}
	}
	f.store.reset()
	if exported.Acquisition != f.batch.Reference.Acquisition || !reflect.DeepEqual(exported.Sources, f.batch.Reference.Sources) || exported.Context != f.record.Scope.Context || exported.DocumentVersion != "NOT_REPORTED" || exported.RevisionKind != "CONTENT_SHA256" {
		t.Fatal("export lost exact source/acquisition/version binding")
	}
	empty := false
	for _, s := range exported.Sources {
		if s.Object.ByteLength == 0 {
			empty = true
		}
	}
	if !empty {
		t.Fatal("empty source was discarded")
	}
	root := ""
	for _, s := range f.batch.Reference.Tasks {
		if s.Ref == task.Evidence {
			root = s.Root
		}
	}
	var selected []string
	var rootObject sourceobject.Identity
	for _, m := range exported.Members {
		if m.ID == root {
			rootObject = *m.Source
		}
	}
	for _, m := range exported.Members {
		if m.Source != nil && *m.Source == rootObject {
			selected = append(selected, m.ID)
		}
	}
	packet := f.packet(t, task, selected)
	assertReferenceGetIdentities(t, f.store, globalObjects, rootObject)
	if len(f.store.gets) != len(globalObjects)+1 || f.store.gets[rootObject] != 1 {
		t.Fatal("integrity/selected object dedup")
	}
	for _, count := range f.store.gets {
		if count != 1 {
			t.Fatal("replay and selected display repeated Get")
		}
	}
	if !reflect.DeepEqual(packet.ReferenceGlobalDependencies, globalObjects) || len(packet.ReferenceContentVerified) == 0 {
		t.Fatal("semantic/content distinction hidden")
	}
	rootBody := false
	for _, p := range packet.Packet.Parts {
		if p.Section == "root" && strings.HasPrefix(string(p.Content), "func ") {
			rootBody = true
		}
	}
	if !rootBody {
		t.Fatal("range projected wrong source")
	}
	same := f.packet(t, task, selected)
	if same.Packet.RequestID != packet.Packet.RequestID || same.Packet.InputSHA256 != packet.Packet.InputSHA256 || f.store.gets[rootObject] != 2 {
		t.Fatal("request nondeterminism or cross-read cache")
	}
	subset := f.read(t, inv.Selection{Export: &inv.ReferenceExportRequest{Members: []string{root}}}).References
	if len(subset.Members) != 1 || len(subset.Sources) != 1 || subset.Sources[0].Object != rootObject {
		t.Fatal("selected export changed object identity")
	}
	stored, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"Body":`, `"Prompt":`, `"Observations":`, `"Content":`, `"Request":`} {
		if bytes.Contains(stored, []byte(key)) {
			t.Fatalf("persisted duplication %s", key)
		}
	}
	if _, err = inv.Reopen(f.path); !errors.Is(err, inv.ErrReferenceDependency) {
		t.Fatal("missing dependency accepted", err)
	}
	// Full evidence selection still works, but is explicitly body-bearing delivery.
	f.store.reset()
	all := f.read(t, inv.Selection{Evidence: []inv.EvidenceRef{task.Evidence}})
	if len(all.Items) != 1 || all.Items[0].Evidence.Request.RecordID == "" || all.Items[0].Evidence.Unit.DocumentVersion != "NOT_REPORTED" {
		t.Fatal("explicit evidence not materialized")
	}
	for _, n := range f.store.gets {
		if n != 1 {
			t.Fatal("full evidence repeated source get")
		}
	}
}

// Exact field order matches the ordinary snapshot so mutations reach semantic
// admission after a freshly computed outer checksum, rather than failing syntax.
type referenceTestState struct {
	Version         int
	Origin          string `json:",omitempty"`
	Run             inv.RunID
	Scope           inv.Scope
	Status, Failure string
	Batch           inv.Batch
	Submissions     []json.RawMessage
}
type referenceTestEnvelope struct {
	Digest string
	State  referenceTestState
}

func TestInventoryReferenceAdmissionTampering(t *testing.T) {
	f := newReferenceFixture(t)
	raw, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	var original referenceTestEnvelope
	if err = json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	roundtrip, _ := json.Marshal(original)
	if !bytes.Equal(raw, roundtrip) {
		t.Fatal("mutation harness is not canonical")
	}
	other, err := publication.StoreObject(f.deps.Artifacts, "inventory-provider-", append(append([]byte(nil), f.raw...), '\n'))
	if err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(*referenceTestState){
		"parent":        func(s *referenceTestState) { s.Batch.Reference.Acquisition = other },
		"length":        func(s *referenceTestState) { s.Batch.Reference.Acquisition.Bytes++ },
		"source":        func(s *referenceTestState) { s.Batch.Reference.Sources[0].Object.ByteLength++ },
		"member-object": func(s *referenceTestState) { s.Batch.Reference.Members[0].Source.ByteLength++ },
		"selector":      func(s *referenceTestState) { s.Batch.Reference.Tasks[0].Root = "forged" },
		"range":         func(s *referenceTestState) { s.Batch.Reference.Members[0].Range.End.Character++ },
		"encoding":      func(s *referenceTestState) { s.Batch.Reference.Context.PositionEncoding = "utf-8" },
		"namespace":     func(s *referenceTestState) { s.Batch.Reference.Context.SessionID = "other" },
		"version":       func(s *referenceTestState) { s.Batch.Reference.DocumentVersion = "1" },
		"format":        func(s *referenceTestState) { s.Batch.Reference.Format = "other" },
		"coverage":      func(s *referenceTestState) { s.Batch.Coverage.EligibleSources++ },
		"origin":        func(s *referenceTestState) { s.Origin = "" },
		"embedded":      func(s *referenceTestState) { s.Batch.Source = &f.record },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			var e referenceTestEnvelope
			_ = json.Unmarshal(raw, &e)
			mutate(&e.State)
			body, _ := json.Marshal(e.State)
			e.Digest = inventoryDigest(body)
			changed, _ := json.Marshal(e)
			path := f.path + "." + name
			if err := os.WriteFile(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
			f.store.reset()
			if _, err := inv.ReopenReference(path, f.deps); err == nil {
				t.Fatal("forged reference admitted")
			}
			if len(f.store.gets) != 0 {
				t.Fatal("admission fetched source objects")
			}
		})
	}
	// Forged result/input correspondence is rejected before any publication.
	bad := f.record
	bad.Inputs.Request = []byte(`{}`)
	badRaw, _ := json.Marshal(bad)
	before, _ := os.ReadDir(f.root)
	if _, err := inv.ReferenceBatch(context.Background(), badRaw, f.deps); err == nil {
		t.Fatal("provider replay bypassed")
	}
	after, _ := os.ReadDir(f.root)
	if len(before) != len(after) {
		t.Fatal("invalid carrier published")
	}
	task := f.first(t)
	f.store.reset()
	if _, err := f.owner.Read(f.run, inv.Selection{Packet: &inv.PacketRequest{Task: task, Members: []string{"forged"}}}); err == nil {
		t.Fatal("forged read selector accepted")
	}
	if _, err := f.owner.Read(f.run, inv.Selection{Export: &inv.ReferenceExportRequest{Members: []string{"forged"}}}); err == nil {
		t.Fatal("forged export selector accepted")
	}
	if len(f.store.gets) != 0 {
		t.Fatal("invalid selection performed source reads")
	}
}

func TestInventoryReferenceMissingCorruptAndLimits(t *testing.T) {
	f := newReferenceFixture(t)
	task := f.first(t)
	var id sourceobject.Identity
	for _, s := range f.batch.Reference.Tasks {
		if s.Ref == task.Evidence {
			for _, m := range f.batch.Reference.Members {
				if m.ID == s.Root {
					id = *m.Source
				}
			}
		}
	}
	path := filepath.Join(f.root, strings.TrimPrefix(id.Digest, "sha256:"))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f.owner, err = inv.ReopenReference(f.path, f.deps)
	if err != nil {
		t.Fatal("metadata cannot reopen with missing source", err)
	}
	f.read(t, inv.Selection{}) // metadata and structural export do not require source bodies.
	exported := f.read(t, inv.Selection{Export: &inv.ReferenceExportRequest{}})
	if exported.References.ContentValidation != "DEFERRED_NOT_READ" {
		t.Fatal("export overclaimed missing source verification")
	}
	selection := inv.Selection{Packet: &inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: 100}}}
	if _, err = f.owner.Read(f.run, selection); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
		t.Fatal("missing source did not fail explicitly", err)
	}
	if err = os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.owner.Read(f.run, selection); !sourceobject.IsCode(err, sourceobject.CodeCorrupt) {
		t.Fatal("corrupt source did not fail explicitly", err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	f.store.corrupt = true
	if _, err = f.owner.Read(f.run, selection); !sourceobject.IsCode(err, sourceobject.CodeCorrupt) {
		t.Fatal("lookup identity not independently checked", err)
	}
	f.store.corrupt = false
	limited := f.deps
	limited.MaxReadBytes = referenceTestLimit(1)
	owner, err := inv.ReopenReference(f.path, limited)
	if err != nil {
		t.Fatal(err)
	}
	f.store.reset()
	if _, err = owner.Read(f.run, selection); !errors.Is(err, inv.ErrReferenceLimit) {
		t.Fatal("read policy not enforced", err)
	}
	if len(f.store.gets) != 0 {
		t.Fatal("over-limit source read")
	}
	limited = f.deps
	limited.MaxObjectBytes = referenceTestLimit(1)
	if _, err = inv.ReferenceBatch(context.Background(), f.raw, limited); !errors.Is(err, inv.ErrReferenceLimit) {
		t.Fatal("publication policy not enforced", err)
	}
	parent := filepath.Join(f.root, "inventory-provider-"+f.batch.Reference.Acquisition.ID+".json")
	if err = os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	if _, err = inv.ReopenReference(f.path, f.deps); !errors.Is(err, inv.ErrAcquisitionUnavailable) {
		t.Fatal("missing parent did not fail", err)
	}
	if _, err = f.owner.Read(f.run, inv.Selection{Export: &inv.ReferenceExportRequest{}}); !errors.Is(err, inv.ErrAcquisitionUnavailable) {
		t.Fatal("export skipped parent admission", err)
	}
}

func TestInventoryReferenceReviewRevision(t *testing.T) {
	f := newReferenceFixture(t)
	task := f.first(t)
	selection := inv.Selection{Packet: &inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: 1}}}
	page := f.read(t, selection)
	if page.Page.Next == "" {
		t.Fatal("no continuation")
	}
	same, err := inv.ReopenReference(f.path, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	f.owner = same
	selection.Packet.Page.After = page.Page.Next
	f.read(t, selection)
	answer := inv.Answer{Actor: "author", Description: []byte(" {\"verdict\":\"COMPLETE\",\"target_role\":\"controlled function\",\"consumer_need\":{\"status\":\"UNRESOLVED\",\"value\":\"\"},\"provided_behavior\":{\"value\":\"declares a function\",\"consumer_relative\":false},\"boundary_contribution\":\"fixture\",\"limitations\":[\"not semantic acceptance\"]} \n")}
	if _, err = f.owner.Submit(context.Background(), f.run, task.ID, task.Revision, answer); err != nil {
		t.Fatal(err)
	}
	retry, err := f.owner.Submit(context.Background(), f.run, task.ID, task.Revision, answer)
	if err != nil || !retry.Duplicate {
		t.Fatal("exact retry failed", err)
	}
	conflict := answer
	conflict.Actor = "other"
	if _, err = f.owner.Submit(context.Background(), f.run, task.ID, task.Revision, conflict); !errors.Is(err, inv.ErrStale) {
		t.Fatal("conflicting retry accepted", err)
	}
	if _, err = f.owner.Read(f.run, selection); !errors.Is(err, inv.ErrStale) {
		t.Fatal("stale author page accepted", err)
	}
	index := f.read(t, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	var reviewTask inv.Task
	for _, i := range index.Index {
		if i.Evidence == task.Evidence {
			reviewTask = i.Task
		}
	}
	review := f.packet(t, reviewTask, nil)
	var candidate []byte
	for _, p := range review.Packet.Parts {
		if p.Section == "candidate" {
			candidate = append(candidate, p.Content...)
		}
	}
	if !bytes.Equal(candidate, answer.Description) {
		t.Fatal("review candidate bytes changed")
	}
	decision := inv.Answer{Actor: "author", Review: &inv.Decision{Candidate: review.Packet.Candidate.ID, Approve: false, Reason: "counterexample needed"}}
	if _, err = f.owner.Submit(context.Background(), f.run, reviewTask.ID, reviewTask.Revision, decision); !errors.Is(err, inv.ErrInvalid) {
		t.Fatal("self review accepted", err)
	}
	decision.Actor = "reviewer"
	if _, err = f.owner.Submit(context.Background(), f.run, reviewTask.ID, reviewTask.Revision, decision); err != nil {
		t.Fatal(err)
	}
	f.owner, err = inv.ReopenReference(f.path, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	rejection := f.read(t, inv.Selection{Rejection: &task.Evidence})
	if rejection.Rejection == nil || !bytes.Equal(rejection.Rejection.Candidate.Description, answer.Description) {
		t.Fatal("rejection history lost")
	}
	index = f.read(t, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	var corrected inv.Task
	for _, i := range index.Index {
		if i.Evidence == task.Evidence {
			corrected = i.Task
		}
	}
	if corrected.Revision != task.Revision+1 {
		t.Fatal("correction revision")
	}
	correctedPacket := f.packet(t, corrected, nil)
	if correctedPacket.Packet.RequestID == page.Packet.RequestID || correctedPacket.Packet.RejectionReading == nil {
		t.Fatal("revision not bound to request")
	}
	if _, err = f.owner.Submit(context.Background(), f.run, corrected.ID, corrected.Revision, answer); err != nil {
		t.Fatal(err)
	}
	index = f.read(t, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	for _, i := range index.Index {
		if i.Evidence == task.Evidence {
			reviewTask = i.Task
		}
	}
	review = f.packet(t, reviewTask, nil)
	decision.Review = &inv.Decision{Candidate: review.Packet.Candidate.ID, Approve: true, Reason: "controlled protocol only"}
	if _, err = f.owner.Submit(context.Background(), f.run, reviewTask.ID, reviewTask.Revision, decision); err != nil {
		t.Fatal(err)
	}
	f.owner, err = inv.ReopenReference(f.path, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	f.store.reset()
	index = f.read(t, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	found := false
	for _, i := range index.Index {
		if i.Evidence == task.Evidence && i.ReviewedRevision == corrected.Revision {
			found = true
		}
	}
	if !found || len(f.store.gets) != 0 {
		t.Fatal("approved revision not preserved in metadata")
	}
}
