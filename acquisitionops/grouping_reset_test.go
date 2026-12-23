package acquisitionops

import (
	"bytes"
	"encoding/json"
	pp "lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/publication"
	sg "lsp-trace/internal/structuralgrouping"
	"testing"
)

func assertSharedMixedGrouping(t *testing.T, raw, published []byte, topK int, roots ...*publication.Root) {
	t.Helper()
	if err := pp.ValidateJSONContext(t.Context(), raw, roots...); err != nil {
		t.Fatalf("ASSERT_MIXED_VIEW_REVALIDATION: %v", err)
	}
	var view pp.MixedArtifact
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	d := view.Result
	if view.SchemaVersion != pp.MixedVersion || d.Version != sg.ResultVersion || d.Input.Version != sg.InputVersion || d.Input.WeightPolicy != sg.MixedWeightPolicyV2 {
		t.Fatal("ASSERT_SINGLE_MIXED_POLICY_OWNER")
	}
	if d.Parameters.Seed != 19 || d.Math.Partition.Seed != 19 || d.Parameters.Resolution != 1 || d.Math.Partition.Resolution != 1 || d.Parameters.PageRankTopK != topK || d.Parameters.HubTopK != topK {
		t.Fatalf("ASSERT_PUBLIC_PARAMETERS_PRESERVED: %+v", d.Parameters)
	}
	if d.Status != "PROVISIONAL" || d.Authority != 0 || d.Accepted || d.Completeness != "UNKNOWN" || d.Absence != "PROHIBITED" || d.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" {
		t.Fatal("ASSERT_STRUCTURAL_NOT_SEMANTIC_ACCEPTANCE")
	}
	if d.EvidenceSHA256 != sg.Digest(d.Evidence) || published != nil && !bytes.Equal(d.Evidence, published) {
		t.Fatal("ASSERT_PRESENTATION_EXACT_PUBLISHED_V5")
	}
	if bytes.Contains(raw, []byte(`"cross_community_calls"`)) {
		t.Fatal("ASSERT_MIXED_VIEW_NOT_CALLS_RELABELED")
	}
}
