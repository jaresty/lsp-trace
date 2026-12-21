package describerequest_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/describerequest"
	"lsp-trace/internal/describeworker"
)

// TestRetainedDescribeV4OfflineSpecimens is parse-only. The original specimens
// remain NON_SUBMITTABLE_UNDER_EXISTING_V3: parsing grants no transition authority,
// reading attestation, source authenticity, or accepted feature identity.
func TestRetainedDescribeV4OfflineSpecimens(t *testing.T) {
	dir := os.Getenv("RETAINED_DESCRIBE_V4_SPECIMENS")
	if dir == "" {
		t.Skip("set RETAINED_DESCRIBE_V4_SPECIMENS to the original offline checkpoint")
	}
	limits := describeworker.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}
	roots := []string{"runFilter", "projectSeedInspection", "projectAllSeedInspection", "validateAllSeedAccounting", "runInspect", "loadInspectArtifact", "loadInspectArtifactWithCustody", "runRender"}
	for _, root := range roots {
		t.Run(root, func(t *testing.T) {
			read := func(suffix string) []byte {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(dir, root+suffix))
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			semantic := read(".semantic.json")
			adapter := read(".adapter.json")
			t.Logf("original semantic_sha256=%x adapter_sha256=%x semantic_file_bytes=%d adapter_bytes=%d semantic_limit=2048 outer_limit=4096", sha256.Sum256(semantic), sha256.Sum256(adapter), len(semantic), len(adapter))
			candidate, err := describeworker.ParseSuppliedTerminalResponse(adapter, limits)
			if err != nil {
				t.Fatalf("canonical adapter rejected original specimen: %v", err)
			}
			var outer struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(adapter, &outer); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal([]byte(outer.Text), bytes.TrimSuffix(semantic, []byte("\n"))) {
				t.Fatal("adapter text differs from original semantic bytes")
			}
			_, canonical, err := describerequest.ParseSemanticResponseV2([]byte(outer.Text))
			if err != nil {
				t.Fatalf("canonical semantic parser rejected original: %v", err)
			}
			if !bytes.Equal(canonical, candidate.CanonicalSemantic()) {
				t.Fatal("canonical adapter/semantic mismatch")
			}
			s := candidate.Semantic()
			if s.Verdict != "COMPLETE" || s.ConsumerNeed.Status != describeworker.ConsumerUnresolvedV2 || s.ConsumerNeed.Value != "" || s.ProvidedBehavior.ConsumerRelative {
				t.Fatal("specimen completion/consumer qualification changed")
			}
			if !strings.Contains(outer.Text, "NON_SUBMITTABLE") {
				t.Fatal("specimen lost non-submittable limitation")
			}
			if !bytes.Equal(semantic, read(".semantic.json")) || !bytes.Equal(adapter, read(".adapter.json")) {
				t.Fatal("original specimen changed during validation")
			}
			t.Logf("PASS canonical semantic_bytes=%d error=<nil>", len(outer.Text))
			for name, input := range map[string][]byte{
				"malformed":      []byte("{\n"),
				"missing_lf":     bytes.TrimSuffix(adapter, []byte("\n")),
				"outer_oversize": append(bytes.Repeat([]byte(" "), 4096), '\n'),
			} {
				if _, err := describeworker.ParseSuppliedTerminalResponse(input, limits); err == nil {
					t.Errorf("%s unexpectedly accepted", name)
				} else {
					t.Logf("negative %s rejected: %v", name, err)
				}
			}
			short := limits
			short.MaxSemanticBytes = len(outer.Text) - 1
			if _, err := describeworker.ParseSuppliedTerminalResponse(adapter, short); err == nil {
				t.Fatal("semantic oversize unexpectedly accepted")
			} else {
				t.Logf("negative semantic_oversize rejected: %v", err)
			}
		})
	}
}
