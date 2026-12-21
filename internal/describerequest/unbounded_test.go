package describerequest

import (
	"lsp-trace/internal/targetpacket"
	"strings"
	"testing"
)

func TestMixedFolderUnboundedAboveConservativeLimit(t *testing.T) {
	u := targetpacket.PrivateSourceUnit{ID: "fixture", Version: targetpacket.PrivateSourceVersion, ClaimCeiling: targetpacket.PrivateSourceCeiling, Body: strings.Repeat("x", (8<<20)/6+1), SourceDigest: "sha256:fixture"}
	packet := []byte(`{"body":"` + u.Body + `"}`)
	if _, err := FormatMixedFolderRequest(u, packet, 0, 8<<20); err == nil {
		t.Fatal("witness no longer exceeds old conservative bound")
	}
	r, err := FormatMixedFolderRequestUnbounded(u, packet)
	if err != nil {
		t.Fatal(err)
	}
	got, err := MixedFolderPacket(r)
	if err != nil || string(got) != string(packet) {
		t.Fatal("packet changed", err)
	}
	if _, err = FormatMixedFolderRequestUnbounded(u, []byte(`{"bad":`)); err == nil {
		t.Fatal("malformed JSON accepted")
	}
}
