package retainedmanifest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/sourceobject"
	"os"
	"strings"
	"testing"
)

func mixedReferenceFixture(t *testing.T, notification bool) (*publication.Root, []byte, publication.StoredObject) {
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	parent, ref := fixture.MixedReferenceParent(t, notification, root)
	return root, parent, ref
}

func TestMixedV2Derivation(t *testing.T) {
	root, parent, ref := mixedReferenceFixture(t, true)
	raw, err := BuildNativeReference(t.Context(), root, ref, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := AdmitNativeReference(t.Context(), root, raw, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	objects := map[sourceobject.Identity]bool{}
	for _, o := range m.Observations {
		if o.Source != nil {
			objects[*o.Source] = true
		}
	}
	if len(objects) != 1 {
		t.Fatalf("distinct sources=%d", len(objects))
	}
	if len(m.Namespaces) != 1 || m.Namespaces[0].Name != NativeRecordNamespace {
		t.Fatal("native authority lost")
	}
	if bytes.Contains(parent, []byte("graph-provenance.v2")) {
		t.Fatal("embedded legacy carrier")
	}
	if bytes.Contains(raw, []byte(`"content"`)) || bytes.Contains(raw, []byte(`"params"`)) || bytes.Contains(raw, []byte(`"graph_v5"`)) {
		t.Fatal("embedded source or parent")
	}
	versions := map[int64]bool{}
	for _, o := range m.Observations {
		if o.DocumentVersion != nil {
			versions[*o.DocumentVersion] = true
		}
	}
	if len(versions) < 2 {
		t.Fatal("distinct supplied document versions lost")
	}
	counts := map[string]int{}
	siblings := map[string]int{}
	for _, b := range m.Bindings {
		counts[b.Kind]++
		if b.Kind == "SIBLING" {
			siblings[b.RelationID]++
		}
		if b.URI != "" && b.Availability != "AMBIGUOUS" {
			t.Fatalf("URI candidates selected or lost: %+v", b)
		}
		if b.Kind == "D" && (b.Role != "TARGET" || b.TargetNodeID == "" || b.RequestID == "" || b.Range == nil) {
			t.Fatal("D direction lost")
		}
		if b.Kind == "R" && (b.Role != "OCCURRENCE_SOURCE" || b.RequestID == "" || b.Range == nil) {
			t.Fatal("R occurrence lost")
		}
		if b.RangeRole == "CALL_SITE" && (b.SourceNodeID == "" || b.RequestID == "" || b.Role != "CALLER") {
			t.Fatal("call site ownership lost")
		}
	}
	for _, kind := range []string{"CALLS", "D", "R", "SIBLING"} {
		if counts[kind] == 0 {
			t.Fatalf("missing %s", kind)
		}
	}
	for id, count := range siblings {
		if count != 6 {
			t.Fatalf("sibling %s ranges=%d", id, count)
		}
	}
	if len(m.Outcomes) == 0 || len(m.Census) == 0 || m.AnalyzedVersion != graphprovenance.Unverified {
		t.Fatal("outcomes or ceilings lost")
	}
	again, err := BuildNativeReference(t.Context(), root, ref, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil || !bytes.Equal(raw, again) {
		t.Fatal("nondeterministic derivation", err)
	}
}

func TestMixedV2AdmissionTampering(t *testing.T) {
	root, _, ref := mixedReferenceFixture(t, true)
	raw, err := BuildNativeReference(t.Context(), root, ref, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*ManifestV2){
		"parent":    func(m *ManifestV2) { m.Parent.Object.ID = strings.Repeat("0", 64) },
		"receipt":   func(m *ManifestV2) { m.Observations[0].ReceiptID = "forged" },
		"request":   func(m *ManifestV2) { m.Observations[0].RequestID = "forged" },
		"version":   func(m *ManifestV2) { m.Observations[0].DocumentVersion = new(int64(8)) },
		"namespace": func(m *ManifestV2) { m.Bindings[0].Location.Namespace = "FORGED_GRAPH_AUTHORITY" },
		"role":      func(m *ManifestV2) { m.Bindings[0].Role = "CALLER" },
		"range":     func(m *ManifestV2) { m.Bindings[0].Range.End.Line++ },
		"digest":    func(m *ManifestV2) { m.Observations[0].Source.Digest = "sha256:" + strings.Repeat("0", 64) },
		"length":    func(m *ManifestV2) { m.Observations[0].Source.ByteLength++ },
		"missing":   func(m *ManifestV2) { m.Bindings = m.Bindings[1:] },
		"duplicate": func(m *ManifestV2) { m.Bindings = append(m.Bindings, m.Bindings[0]) },
		"outcome":   func(m *ManifestV2) { m.Outcomes[0].Status = "SUCCESS"; m.Outcomes[0].Reason = "forged" },
		"census":    func(m *ManifestV2) { m.Census = m.Census[1:] },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			var m ManifestV2
			_ = json.Unmarshal(raw, &m)
			mutate(&m)
			// Reseal authored rows: correspondence must not trust self-consistent IDs.
			rekey := map[string]string{}
			for i := range m.Observations {
				old := m.Observations[i].ID
				m.Observations[i].ID = observationIDV2(m.Observations[i])
				rekey[old] = m.Observations[i].ID
			}
			for i := range m.Bindings {
				for j, id := range m.Bindings[i].Candidates {
					m.Bindings[i].Candidates[j] = rekey[id]
				}
				m.Bindings[i].ID = bindingIDV2(m.Bindings[i])
			}
			bad, _ := json.Marshal(m)
			if _, _, err := AdmitNativeReference(t.Context(), root, bad, graphprovenance.NativeRetentionLimits{}, nil); err == nil {
				t.Fatal("accepted tampering", name)
			}
		})
	}
	for name, bad := range map[string][]byte{
		"duplicate-json":   bytes.Replace(raw, []byte(`"schema_version":`), []byte(`"schema_version":"duplicate","schema_version":`), 1),
		"trailing":         append(bytes.Clone(raw), []byte(`{}`)...),
		"missing-required": bytes.Replace(raw, []byte(`"authority":0,`), nil, 1),
		"unknown":          bytes.Replace(raw, []byte(`"schema_version":`), []byte(`"unknown":0,"schema_version":`), 1),
	} {
		t.Run(name, func(t *testing.T) {
			if bytes.Equal(raw, bad) {
				t.Fatal("mutation did not alter input")
			}
			if _, err := CheckMetadataV2(bad); err == nil {
				t.Fatal("accepted malformed metadata")
			}
		})
	}
	wrongLength := ref
	wrongLength.Bytes++
	if _, err := BuildNativeReference(t.Context(), root, wrongLength, graphprovenance.NativeRetentionLimits{}, nil); err == nil {
		t.Fatal("parent exact bytes not bound")
	}
}

func TestMixedV2MetadataDoesNotRequireParentOrSource(t *testing.T) {
	root, _, ref := mixedReferenceFixture(t, false)
	raw, err := BuildNativeReference(t.Context(), root, ref, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := CheckMetadataV2(raw)
	if err != nil {
		t.Fatal(err)
	}
	noNotification := false
	for _, o := range m.Observations {
		if o.ReceiptID == "" {
			noNotification = true
			if o.Source != nil || o.DocumentVersion != nil {
				t.Fatal("fabricated source or version")
			}
		}
	}
	if !noNotification {
		t.Fatal("no-notification observation disappeared")
	}
	if _, _, err := AdmitNativeReference(context.Background(), nil, raw, graphprovenance.NativeRetentionLimits{}, nil); err == nil {
		t.Fatal("semantic admission without parent")
	}
}

func TestMixedV2AvailabilityStates(t *testing.T) {
	empty := ObservationV2{ID: "empty", Source: &sourceobject.Identity{Digest: digest(nil), ByteLength: 0}}
	observations := map[string]ObservationV2{"empty": empty, "missing": {ID: "missing"}}
	for _, tc := range []struct {
		uri  string
		ids  []string
		want string
	}{
		{"", nil, "SOURCE_LESS"}, {"u", nil, "UNAVAILABLE"}, {"u", []string{"missing"}, "UNAVAILABLE"}, {"u", []string{"empty"}, "CONTENT_DEFERRED"}, {"u", []string{"empty", "missing"}, "AMBIGUOUS"},
	} {
		if got := bindingAvailabilityV2(tc.uri, tc.ids, observations); got != tc.want {
			t.Fatal(fmt.Sprintf("availability=%s want=%s", got, tc.want))
		}
	}
}
