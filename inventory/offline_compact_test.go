package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/readablejson"
)

// TestOfflineBlockedCommunity is an optional read-only byte qualification, not
// legacy admission/migration, acquisition, semantic reading, or run activation.
// It uses the unchanged groupContext selection and binds the result to both the
// saved native manifest and native dependency section length+digest.
func TestOfflineBlockedCommunity(t *testing.T) {
	base := os.Getenv("LSP_TRACE_OFFLINE_CAPTURE")
	if base == "" {
		t.Skip("optional frozen capture not supplied")
	}
	base, err := filepath.Abs(base)
	if err != nil {
		t.Fatal(err)
	}
	out := os.Getenv("LSP_TRACE_OFFLINE_OUTPUT")
	if out != "" {
		out, err = filepath.Abs(out)
		if err != nil {
			t.Fatal(err)
		}
		relative, err := filepath.Rel(base, out)
		if err != nil || relative == "." || !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			t.Fatal("output must be outside frozen capture")
		}
	}
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	originalSnapshot := read("inventory/inventory.json")
	var envelope struct {
		Digest string
		State  json.RawMessage
	}
	if json.Unmarshal(originalSnapshot, &envelope) != nil || digest(envelope.State) != envelope.Digest {
		t.Fatal("frozen snapshot byte binding")
	}
	var state snapshot
	if json.Unmarshal(envelope.State, &state) != nil || state.Version != 3 || state.Run != "db0fb5ed8708f7dc0865a20bb35c50df" || state.Partition == nil {
		t.Fatal("wrong frozen input")
	}
	manifestRaw := read("semantic/first-author/manifest.bin")
	if digest(manifestRaw) != "sha256:c70e2a1c67e60d1bafc4ff8683ba5645358642d251f63eab27d59691872377f6" {
		t.Fatal("native manifest byte binding")
	}
	var manifest struct {
		Partition string
		Selector  ReferenceTask
	}
	if json.Unmarshal(manifestRaw, &manifest) != nil || manifest.Partition != digest(state.Partition.Structure) || manifest.Selector.Ref != "sha256:06ac70d7fecdab8de8f59e6245541253270804be4430b3970c91429192eaa7e7" {
		t.Fatal("native selector/partition binding")
	}
	matched := false
	for _, selector := range state.Partition.Tasks {
		if reflect.DeepEqual(selector, manifest.Selector) {
			matched = true
		}
	}
	if !matched {
		t.Fatal("saved selector differs from actual partition task")
	}
	reader := &referenceReader{ctx: context.Background(), partition: state.Partition}
	selected, err := reader.groupContext(manifest.Selector)
	if err != nil {
		t.Fatal(err)
	}
	original, err := json.Marshal(selected)
	if err != nil {
		t.Fatal(err)
	}
	if len(original) != 7192154 || digest(original) != "sha256:790a37f0453841a55dc51fab4e150b67198caeebc82ebeea48d20c8f7e0a94e1" {
		t.Fatalf("counterpart mismatch: bytes=%d digest=%s", len(original), digest(original))
	}
	if out != "" {
		if err = os.MkdirAll(out, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, section := range []struct {
		name string
		raw  []byte
	}{{"dependencies", original}, {"manifest", manifestRaw}, {"root", read("semantic/first-author/root.bin")}} {
		encoded, err := readablejson.Build(context.Background(), section.raw)
		if err != nil {
			t.Fatal(err)
		}
		encoded, records, err := readablejson.Reading(context.Background(), encoded)
		if err != nil {
			t.Fatal(err)
		}
		restored, err := readablejson.Restore(context.Background(), encoded)
		if err != nil || !bytes.Equal(restored, section.raw) {
			t.Fatal("selected native byte reconstruction", section.name, err)
		}
		var doc readablejson.Document
		if json.Unmarshal(encoded, &doc) != nil {
			t.Fatal("encoded document")
		}
		occurrences := 0
		for _, shared := range doc.Shared {
			occurrences += shared.Occurrences
		}
		oldParts, err := inventoryreading.Split(section.raw, 16384, 1000)
		if err != nil {
			t.Fatal(err)
		}
		newParts, err := inventoryreading.SplitRecords(encoded, records, 16384, 1000)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("section=%s original=%d compact=%d oldParts=%d compactParts=%d shared=%d sharedOccurrences=%d dictionary=%d schemas=%d originalSHA256=%s compactSHA256=%s exact=true", section.name, len(section.raw), len(encoded), len(oldParts), len(newParts), len(doc.Shared), occurrences, len(doc.Dictionary), len(doc.Schemas), digest(section.raw), digest(encoded))
		if out != "" {
			for _, file := range []struct {
				name string
				raw  []byte
			}{{section.name + ".original.json", section.raw}, {section.name + ".readable.json", encoded}} {
				if err = os.WriteFile(filepath.Join(out, file.name), file.raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	qualifyCompleteOfflineReading(t, base, out, state, manifestRaw, original, read)
	after := read("inventory/inventory.json")
	if !bytes.Equal(originalSnapshot, after) {
		t.Fatal("frozen snapshot changed")
	}
}
