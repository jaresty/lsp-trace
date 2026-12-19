package acquisition

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"lsp-trace/internal/lsp"
)

func TestCloneNativeSelectionMetadataPrivatePreservesValues(t *testing.T) {
	for _, definition := range []bool{false, true} {
		original := Target{ID: "synthetic-native-metadata", definitionLocation: definition,
			referenceSelection: &lsp.Range{Start: lsp.Position{Line: 2, Character: 3}, End: lsp.Position{Line: 5, Character: 7}},
			Locator:            Locator{URI: "file:///synthetic.go"}, DownDepth: 1, UpDepth: 2}
		cloned := original.CloneNativeSelectionMetadataPrivate()
		if !reflect.DeepEqual(cloned, original) {
			t.Fatal("native target values changed")
		}
	}
}

func TestCloneNativeSelectionMetadataPrivateDetachesRange(t *testing.T) {
	original := Target{definitionLocation: true,
		referenceSelection: &lsp.Range{Start: lsp.Position{Line: 2, Character: 3}, End: lsp.Position{Line: 5, Character: 7}}}
	cloned := original.CloneNativeSelectionMetadataPrivate()
	if cloned.referenceSelection == original.referenceSelection {
		t.Fatal("private reference selection aliases original")
	}
	cloned.referenceSelection.Start.Line = 20
	cloned.referenceSelection.End.Character = 70
	if original.referenceSelection.Start.Line != 2 || original.referenceSelection.End.Character != 7 {
		t.Fatal("clone mutation changed original private range")
	}
	original.referenceSelection.Start.Character = 30
	if cloned.referenceSelection.Start.Character != 3 {
		t.Fatal("original mutation changed cloned private range")
	}
}

func TestCloneNativeSelectionMetadataPrivateNilAndWire(t *testing.T) {
	for _, definition := range []bool{false, true} {
		cloned := (Target{definitionLocation: definition}).CloneNativeSelectionMetadataPrivate()
		if cloned.definitionLocation != definition || cloned.referenceSelection != nil {
			t.Fatal("clone changed flag or manufactured nil selection metadata")
		}
	}
	original := Target{ID: "synthetic", definitionLocation: true,
		referenceSelection: &lsp.Range{Start: lsp.Position{Line: 2}, End: lsp.Position{Line: 4}}}
	cloned := original.CloneNativeSelectionMetadataPrivate()
	before, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(cloned)
	if err != nil || !bytes.Equal(raw, before) {
		t.Fatal("native clone changed caller-visible wire bytes", err)
	}
	for _, key := range []string{"definitionLocation", "referenceSelection", "definition_location", "reference_selection"} {
		if bytes.Contains(raw, []byte(key)) {
			t.Fatalf("private wire key exposed: %s", key)
		}
	}
	var decoded Target
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.definitionLocation || decoded.referenceSelection != nil {
		t.Fatal("wire round-trip manufactured native selection metadata")
	}
}
