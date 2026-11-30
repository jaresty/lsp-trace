package sessionruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/session"
)

// Historical Go1.26.5 stream.go receipt; retained, not reused for Go1.27.4.
const privateB4QualifiedJSONStreamSHA256 = "bb26b2442db6a686fc7f823ea9cc89babe26ac988ec7d8caf4a157aeb60d92f2"

func TestPrivateB4QualifiedJSONEncoderSource(t *testing.T) {
	if !privateB4EncoderVersionSupported(runtime.Version()) {
		t.Fatalf("ASSERT_C15_JSON_TOOLCHAIN_VERSION got=%q want=%q", runtime.Version(), privateB4QualifiedEncoderGoVersion)
	}
	for _, version := range []string{"", "go1.26.5", "go1.27.3", "go1.27.5", "devel go1.27"} {
		if privateB4EncoderVersionSupported(version) {
			t.Fatalf("unqualified encoder version admitted: %q", version)
		}
	}
	for name, want := range map[string]string{
		"encoding/json/v2_stream.go":                 "ae20daf462b86bf14884637fc2e8256aaadd9bba91c580fbb6840020e6a12898",
		"encoding/json/v2_options.go":                "253e7ccb9c38463ab47b5c78e1bc1f103b2e95f976dfe0805e23f4922d59ab0a",
		"encoding/json/internal/jsonopts/options.go": "8aaafad353441d2ffd12b4217df815cb202d605c728ba075b0087b55651a4998",
		"encoding/json/internal/jsonflags/flags.go":  "f53bf09eb0b28ecd9e79b845a1672b9d619570285e88baa1f3c95d14ff0852f2",
		"encoding/json/v2/arshal.go":                 "54dc9704a72fe6836422f3ca4a216d32c55e5ffdf964c84ccb868e171997d5eb",
		"encoding/json/v2/arshal_methods.go":         "4d3e44dd3c4cd7a1b39e081016a3fd69c86f6f1c1862add2194c621eeb0e0ef6",
		"encoding/json/jsontext/pools.go":            "d4469d019ee19bde54d2c3b2e1bbceea831acc91290ad82938c62a98b9db3ec2",
		"encoding/json/jsontext/encode.go":           "1ad3b78ff3e407a13a3f3d05f3cc7ecba92fcd7a3edc95c14c0f65d09e932ef8",
		"encoding/json/jsontext/value.go":            "e113bab38d4f93ac5c88ed48560366735298c89d22fa542d16b3310d14c3556e",
	} {
		source, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "src", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(source)
		if got := hex.EncodeToString(digest[:]); got != want {
			t.Fatalf("ASSERT_C15_JSON_ENCODER_SOURCE file=%s got=%s want=%s", name, got, want)
		}
	}
}

func TestEncodePrivateB4RequestOnePassExactBodyAndReservation(t *testing.T) {
	message := lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`1`), Method: "textDocument/definition", Params: json.RawMessage(`{"x":"<&>"}`)}
	want, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	ledger := mustPrivateB4ByteAccountV2(t)
	body, lease, failure, err := encodePrivateB4Request(message, ledger, lspwire.DefaultLimits(), nil)
	if err != nil || failure != "" {
		t.Fatalf("ASSERT_C15_JSON_ONE_PASS failure=%q err=%v", failure, err)
	}
	if string(body) != string(want) || len(body) != cap(body) {
		t.Fatalf("ASSERT_C15_JSON_EXACT_BODY len=%d cap=%d body=%q want=%q", len(body), cap(body), body, want)
	}
	wantBytes := uint64(canonicalRequestFrameBytes(len(want)))
	if got := ledger.snapshot(); got != (privateB4ByteLedgerSnapshot{Live: privateB4ByteLedgerV2TableBytes + wantBytes, Cumulative: privateB4ByteLedgerV2TableBytes + wantBytes}) {
		t.Fatalf("ASSERT_C15_JSON_EXACT_RESERVATION got=%+v want=%d", got, wantBytes)
	}
	lease.release()
	if got := ledger.snapshot().Live; got != privateB4ByteLedgerV2TableBytes {
		t.Fatalf("ASSERT_C15_JSON_RELEASE live=%d", got)
	}
}

func TestEncodePrivateB4RequestPlusOneRefusesBeforeBodyCopy(t *testing.T) {
	message := lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`1`), Method: "textDocument/definition", Params: json.RawMessage(`{"x":1}`)}
	want, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	need := uint64(canonicalRequestFrameBytes(len(want)))
	ledger := mustPrivateB4ByteAccountV2(t)
	filler, failure := ledger.reserve(privateB4MaxOwnedBytes - privateB4ByteLedgerV2TableBytes - need + 1)
	if failure != "" {
		t.Fatal(failure)
	}
	before := ledger.snapshot()
	body, lease, failure, err := encodePrivateB4Request(message, ledger, lspwire.DefaultLimits(), nil)
	if failure != session.ResourceExhausted || err == nil || body != nil || lease != (privateB4ByteLeaseV2{}) {
		t.Fatalf("ASSERT_C15_JSON_PLUS_ONE body=%v lease=%+v failure=%q err=%v", body, lease, failure, err)
	}
	if after := ledger.snapshot(); after != before {
		t.Fatalf("ASSERT_C15_JSON_PLUS_ONE_ATOMIC before=%+v after=%+v", before, after)
	}
	filler.release()
}
