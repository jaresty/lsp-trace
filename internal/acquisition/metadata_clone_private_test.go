package acquisition

import (
	"bytes"
	"encoding/json"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceobject"
	"reflect"
	"testing"
)

func TestSupplyMetadataClonePreservesSemantics(t *testing.T) {
	for _, version := range []*int64{nil, new(int64(0)), new(int64(7))} {
		for _, present := range []bool{false, true} {
			identity := sourceobject.Identity{}
			source := SourceObservation{URI: "file:///work/a.go", LanguageID: "go", SessionID: "session", Generation: 3, Version: version, ObservationPresent: present, Status: "READABLE", NotificationMethod: "textDocument/didOpen", Content: &identity}
			native := SupplyMetadata{OperationID: "s1", URI: source.URI, LanguageID: source.LanguageID, SessionID: source.SessionID, Generation: 3, VersionKnown: version != nil, ObservationPresent: present, Status: source.Status, NotificationMethod: source.NotificationMethod, Content: &identity}
			if version != nil {
				native.Version = *version
			}
			for _, supply := range []Supply{
				{URI: source.URI, LanguageID: "go", semanticSource: &source},
				{URI: source.URI, LanguageID: "go", metadata: &native},
				{URI: source.URI, Observation: json.RawMessage(` {"legacy":true} `)},
				{URI: source.URI, Observation: json.RawMessage{}},
			} {
				clone := supply.CloneMetadataPrivate()
				if !reflect.DeepEqual(supply, clone) || supply.observationPresent() != clone.observationPresent() {
					t.Fatal("clone changed semantic observation")
				}
				before, err := json.Marshal(supply)
				if err != nil {
					t.Fatal(err)
				}
				after, err := json.Marshal(clone)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("clone changed wire format", err)
				}
				var decoded Supply
				if err := json.Unmarshal(after, &decoded); err != nil {
					t.Fatal(err)
				}
				if decoded.semanticSource != nil || decoded.metadata != nil {
					t.Fatal("wire acquired native metadata")
				}
				if clone.semanticSource != nil {
					if clone.semanticSource == supply.semanticSource || clone.semanticSource.Content == supply.semanticSource.Content {
						t.Fatal("semantic metadata aliased")
					}
					if version != nil {
						if clone.semanticSource.Version == version {
							t.Fatal("nullable version aliased")
						}
						*clone.semanticSource.Version = 99
						if *version == 99 {
							t.Fatal("version mutation escaped")
						}
					}
					clone.semanticSource.ObservationPresent = !present
					if supply.observationPresent() != present {
						t.Fatal("notification mutation escaped")
					}
				}
				if clone.metadata != nil {
					if clone.metadata == supply.metadata || clone.metadata.Content == supply.metadata.Content {
						t.Fatal("admitted metadata aliased")
					}
					clone.metadata.OperationID = "changed"
					if supply.metadata.OperationID != "s1" {
						t.Fatal("operation identity mutated")
					}
				}
				if len(clone.Observation) > 0 {
					clone.Observation[0] = '['
					if bytes.Equal(clone.Observation, supply.Observation) {
						t.Fatal("legacy observation aliased")
					}
				}
			}
		}
	}
}

func TestRequestMetadataClonePreservesPrivateSelection(t *testing.T) {
	original := Request{folderGroupWidth: 2, frozenFolderOwner: true, Root: Target{definitionLocation: true, referenceSelection: &lsp.Range{}, Locator: Locator{Line: new(uint32(0)), Character: new(uint32(1))}}, RequiredTargets: []Target{}, Limits: Limits{MaxRequests: new(int(0))}}
	clone := original.CloneMetadataPrivate()
	if !reflect.DeepEqual(original, clone) || clone.RequiredTargets == nil {
		t.Fatal("private scheduling or empty metadata changed")
	}
	if clone.Root.referenceSelection == original.Root.referenceSelection {
		t.Fatal("private range aliased")
	}
	*clone.Root.Locator.Character = 2
	*clone.Limits.MaxRequests = 3
	if *original.Root.Locator.Character != 1 || *original.Limits.MaxRequests != 0 {
		t.Fatal("mutable request aliases escaped")
	}
}
