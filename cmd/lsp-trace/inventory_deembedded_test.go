package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

func TestInventoryReferenceSelectedDoesNotReadUnrelatedSource(t *testing.T) {
	f := newReferenceFixture(t)
	meta := f.read(t, inv.Selection{})
	if meta.Next == nil {
		t.Fatal("no task")
	}
	var root inv.ReferenceMember
	for _, task := range f.batch.Reference.Tasks {
		if task.Ref == meta.Next.Evidence {
			for _, m := range f.batch.Reference.Members {
				if m.ID == task.Root {
					root = m
				}
			}
		}
	}
	if root.Source == nil {
		t.Fatal("root source absent")
	}
	var unrelated sourceobject.Identity
	for _, s := range f.batch.Reference.Sources {
		if s.Object != *root.Source && s.Object.ByteLength > 0 {
			unrelated = s.Object
			break
		}
	}
	if unrelated.Digest == "" {
		t.Fatal("fixture lacks unrelated source")
	}
	if err := os.Remove(f.root + "/" + strings.TrimPrefix(unrelated.Digest, "sha256:")); err != nil {
		t.Fatal(err)
	}
	f.store.reset()
	if _, err := f.owner.Read(f.run, inv.Selection{Packet: &inv.PacketRequest{Task: *meta.Next}}); err != nil {
		t.Fatal("selected packet required unrelated source", err)
	}
	if f.store.gets[unrelated] != 0 {
		t.Fatal("unrelated source fetched")
	}
}

func TestInventoryAcquisitionDeembedded(t *testing.T) {
	f := newReferenceFixture(t)
	raw, err := publication.ReadObject(f.deps.Artifacts, "inventory-provider-", f.batch.Reference.Acquisition)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(raw, f.raw) {
		t.Fatal("full original provider record still persisted")
	}
	state, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	native, err := f.store.Get(f.retained.State)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"acquisition metadata": raw, "inventory state": state, "native state": native.Bytes} {
		for _, s := range f.record.Sources {
			text, _ := json.Marshal(string(s.Content))
			if len(s.Content) > 0 && (bytes.Contains(data, s.Content) || bytes.Contains(data, []byte(base64.StdEncoding.EncodeToString(s.Content)))) || len(s.Content) > 0 && bytes.Contains(data, text) {
				t.Fatal(name + " contains complete source copy")
			}
		}
		if bytes.Contains(data, []byte(`"Prompt":`)) || bytes.Contains(data, []byte(`"Body":`)) {
			t.Fatal(name + " contains task body/prompt")
		}
	}
	// This controlled-fixture audit does not prohibit snippets inside exact
	// evidence tokens. Such tokens are separate objects, not source recipes.
}

// Deliberately stronger than a changed state checksum: replace the immutable
// artifact with a different valid JSON object and rebind every state identity.
// Metadata remains explicitly unverified; content/export must perform replay.
func TestInventoryDeembeddedForgedAcquisition(t *testing.T) {
	f := newReferenceFixture(t)
	original, err := publication.ReadObject(f.deps.Artifacts, "inventory-provider-", f.batch.Reference.Acquisition)
	if err != nil {
		t.Fatal(err)
	}
	type artifact struct {
		Version    string
		Scope      inv.Scope
		Provider   provider.RetainedRecord
		Projection inv.Batch
	}
	stateRaw, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"range", "source-selector", "state-identity", "observation-identity", "encoding", "namespace", "custody"} {
		t.Run(name, func(t *testing.T) {
			var a artifact
			_ = json.Unmarshal(original, &a)
			switch name {
			case "range":
				a.Projection.Reference.Members[0].Range.End.Character++
			case "source-selector":
				a.Provider.Sources[0].Object = a.Provider.Sources[2].Object
				a.Projection.Reference.Sources[0].Object = a.Provider.Sources[0].Object
				for i := range a.Provider.Observations {
					if s := a.Provider.Observations[i].Supply; s != nil && s.URI == a.Provider.Sources[0].URI {
						s.Object = a.Provider.Sources[0].Object
					}
				}
				for i := range a.Projection.Reference.Members {
					m := &a.Projection.Reference.Members[i]
					if m.URI == a.Provider.Sources[0].URI {
						id := a.Provider.Sources[0].Object
						m.Source = &id
					}
				}
			case "state-identity":
				a.Provider.State.Digest = "sha256:" + strings.Repeat("0", 64)
			case "observation-identity":
				a.Provider.Observations[0].ID = "other-observation"
			case "encoding":
				a.Projection.Reference.Context.PositionEncoding = "utf-32"
			case "namespace":
				a.Projection.Reference.Context.SessionID = "forged-session"
			case "custody":
				a.Projection.Reference.DocumentVersion = "1"
			}
			raw, _ := json.Marshal(a)
			parent, err := publication.StoreObject(f.deps.Artifacts, "inventory-provider-", raw)
			if err != nil {
				t.Fatal(err)
			}
			var state referenceTestEnvelope
			_ = json.Unmarshal(stateRaw, &state)
			state.State.Batch = a.Projection
			ref := state.State.Batch.Reference
			ref.Acquisition = parent
			state.State.Batch.Coverage.Run = "sha256:" + parent.ID
			state.State.Batch.Coverage.Plan = state.State.Batch.Coverage.Run
			for i := range ref.Tasks {
				selector := &ref.Tasks[i]
				preimage, _ := json.Marshal(struct {
					Acquisition  publication.StoredObject
					Format       string
					Target, Root string
				}{parent, ref.Format, selector.Target, selector.Root})
				selector.Ref = inv.EvidenceRef(inventoryDigest(preimage))
			}
			body, _ := json.Marshal(state.State)
			state.Digest = inventoryDigest(body)
			changed, _ := json.Marshal(state)
			path := f.path + ".artifact-" + name
			if err = os.WriteFile(path, changed, 0600); err != nil {
				t.Fatal(err)
			}
			f.store.reset()
			owner, err := inv.ReopenReference(path, f.deps)
			if name == "custody" {
				if err == nil || len(f.store.gets) != 0 {
					t.Fatal("invented managed-version custody admitted", err)
				}
				return
			}
			if err != nil {
				t.Fatal("pure reference metadata admission unexpectedly asserted full replay", err)
			}
			meta, err := owner.Read(f.run, inv.Selection{})
			if err != nil || len(f.store.gets) != 0 || meta.ReferenceValidation != "REFERENCE_METADATA_BOUND; SEMANTIC_AND_CONTENT_VALIDATION_DEFERRED" {
				t.Fatal("metadata verification boundary hidden", err)
			}
			if _, err = owner.Read(f.run, inv.Selection{Export: &inv.ReferenceExportRequest{}}); err == nil {
				t.Fatal("forged acquisition exported as validated")
			}
			if meta.Next == nil {
				t.Fatal("no metadata selector")
			}
			if _, err = owner.Read(f.run, inv.Selection{Packet: &inv.PacketRequest{Task: *meta.Next}}); err == nil {
				t.Fatal("forged acquisition delivered")
			}
			answer := inv.Answer{Actor: "author", Description: []byte(`{"verdict":"COMPLETE","target_role":"fixture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"fixture","consumer_relative":false},"boundary_contribution":"fixture","limitations":["no semantic acceptance"]}`)}
			if _, err = owner.Submit(context.Background(), f.run, meta.Next.ID, meta.Next.Revision, answer); err == nil {
				t.Fatal("forged acquisition submitted")
			}
		})
	}
	// Opaque token dependencies are integrity dependencies, not workspace fallbacks.
	ids, err := provider.GlobalReferenceObjects(f.retained)
	if err != nil {
		t.Fatal(err)
	}
	sourceIDs := map[sourceobject.Identity]bool{}
	for _, s := range f.retained.Sources {
		sourceIDs[s.Object] = true
	}
	var token sourceobject.Identity
	for _, id := range ids {
		if !sourceIDs[id] {
			token = id
			break
		}
	}
	if token.Digest == "" {
		t.Fatal("fixture lacks opaque token")
	}
	if err = os.Remove(f.root + "/" + strings.TrimPrefix(token.Digest, "sha256:")); err != nil {
		t.Fatal(err)
	}
	owner, err := inv.ReopenReference(f.path, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = owner.Read(f.run, inv.Selection{Export: &inv.ReferenceExportRequest{}}); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
		t.Fatal("missing opaque token not reported", err)
	}
}
