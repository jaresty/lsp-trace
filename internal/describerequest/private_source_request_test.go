package describerequest

import (
	"lsp-trace/internal/targetpacket"
	"strings"
	"testing"
)

func TestMixedPacketLimitRefusesRatherThanTruncates(t *testing.T) {
	u := targetpacket.PrivateSourceUnit{ID: "fixture", Version: targetpacket.PrivateSourceVersion, ClaimCeiling: targetpacket.PrivateSourceCeiling, Body: "root", SourceDigest: "sha256:fixture"}
	packet := []byte(`{"body":"` + strings.Repeat("x", 20000) + `"}`)
	r, e := FormatMixedFolderRequest(u, packet, 1000, 1<<20)
	if e != nil || !strings.HasSuffix(r.Envelope.Prompt, string(packet)) {
		t.Fatal("packet lost", e)
	}
	n := len(r.Envelope.Prompt)
	if _, e = FormatMixedFolderRequest(u, packet, 1000, n-1); e == nil {
		t.Fatal("oversize packet accepted")
	}
	if v, e := FormatMixedFolderRequest(u, packet, 1000, n); e != nil || v != r {
		t.Fatal("at-limit identity changed", e)
	}
	source, e := FormatPrivateSourceRequestCandidate(u, 1000, 1<<20)
	if e != nil || !strings.Contains(source.Envelope.Prompt, "SOURCE_ONLY:") || source.Lineage.ConsumerResolution != PrivateSourceOnly || source.RecordID == r.RecordID {
		t.Fatal("source-only route not distinct", e)
	}
}

// This package formats wire candidates, never producer admission.
func TestPrivateSourceRequestCandidateBounds(t *testing.T) {
	for _, v := range []struct{ deadline, bytes int }{{1000, 1 << 20}, {0, 1 << 20}, {1000, 0}, {1000, 8<<20 + 1}} {
		if _, e := FormatPrivateSourceRequestCandidate(targetpacket.PrivateSourceUnit{}, v.deadline, v.bytes); e == nil {
			t.Fatal("ASSERT_SOURCE_REQUEST_CANDIDATE_REQUIRES_UNIT")
		}
	}
	if _, e := CanonicalPrivateSourceRequests([]Record{{}}); e == nil {
		t.Fatal("ASSERT_SOURCE_REQUEST_INTRINSIC_VALIDATE_REQUIRED")
	}
	if r, e := CanonicalPrivateSourceRequests(nil); e != nil || len(r) != 0 {
		t.Fatal("ASSERT_SOURCE_REQUEST_EMPTY_NOT_ADMISSION")
	}
	if ValidateRecord(Record{}) == nil {
		t.Fatal("ASSERT_SOURCE_REQUEST_PUBLIC_VALIDATE_UNCHANGED")
	}
	t.Log("ASSERT_SOURCE_REQUEST_CANDIDATE_REQUIRES_UNIT: PASS; ASSERT_SOURCE_REQUEST_INTRINSIC_VALIDATE_REQUIRED: PASS")
}
