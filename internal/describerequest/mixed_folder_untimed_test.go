package describerequest

import (
	"lsp-trace/internal/targetpacket"
	"testing"
)

func TestMixedFolderUntimedRecord(t *testing.T) {
	u := targetpacket.PrivateSourceUnit{ID: "fixture", Version: targetpacket.PrivateSourceVersion, ClaimCeiling: targetpacket.PrivateSourceCeiling, Body: "root", SourceDigest: "sha256:fixture"}
	packet := []byte(`{"body":"root"}`)
	r, err := FormatMixedFolderRequest(u, packet, 0, 1<<20)
	if err != nil || r.Envelope.DeadlineMS != 0 || ValidateRecord(r) != nil {
		t.Fatal("untimed record", err)
	}
	if _, err := FormatMixedFolderRequest(u, packet, -1, 1<<20); err == nil {
		t.Fatal("negative accepted")
	}
	if _, err := FormatPrivateSourceRequestCandidate(u, 0, 1<<20); err == nil {
		t.Fatal("unrelated source-only contract changed")
	}
	changed := r
	changed.Envelope.DeadlineMS = 1
	if ValidateRecord(changed) == nil {
		t.Fatal("identity-free deadline mutation accepted")
	}
	historical, err := FormatMixedFolderRequest(u, packet, 1000, 1<<20)
	if err != nil || ValidateRecord(historical) != nil || historical.RecordID == r.RecordID {
		t.Fatal("historical identity changed", err)
	}
}
