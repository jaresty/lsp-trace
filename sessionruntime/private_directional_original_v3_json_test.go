package sessionruntime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/session"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

// Identical bounded fixtures run before and after the V3-only library change.
// Invalid UTF-8 acceptance is compatibility, not a claim of RFC conformance.
func TestPrivateDirectionalOriginalV3JSONCompatibilityPure(t *testing.T) {
	cases := []struct {
		name, result string
		valid        bool
	}{
		{"empty", `[]`, true},
		{"space-empty", `[  ]`, true},
		{"multiline-empty", "[\n \t\r ]", true},
		{"null", `null`, true},
		{"nonempty", `[{"value":"a\u0062"}]`, true},
		{"duplicate", `[{"x":1,"x":2}]`, false},
		{"escaped-duplicate", `[{"x":1,"\u0078":2}]`, false},
		{"nested-duplicate", `[{"inner":{"x":1,"x":2}}]`, false},
		{"invalid-utf8-value", "[\"\xff\"]", true},
		{"invalid-utf8-duplicate-name", "[{\"\xff\":1,\"\\ufffd\":2}]", false},
		{"large-number", `[1e10000]`, true},
		{"malformed", `[`, false},
		{"invalid-escape", `["\q"]`, false},
		{"trailing-value", `[] null`, false},
		{"trailing-junk", `[]x`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"jsonrpc":"2.0","id":1,"result":` + tc.result + `}`
			frame := []byte(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body))
			before := bytes.Clone(frame)
			m, ok := directionalOriginalMessageV3(frame)
			if ok != tc.valid {
				t.Fatalf("JSON_COMPAT %s accepted=%v want=%v", tc.name, ok, tc.valid)
			}
			if !bytes.Equal(frame, before) || (ok && !bytes.Equal(m.Result, []byte(tc.result))) {
				t.Fatalf("RAW_CUSTODY %s changed", tc.name)
			}
			t.Logf("JSON_COMPAT %s accepted=%v RAW_CUSTODY unchanged", tc.name, ok)
		})
	}
}

func TestPrivateDiscoveryUpgradeRepresentationPure(t *testing.T) {
	t.Logf("B4_REPRESENTATION version=%s qualified=%s versionEqual=%t entry=%d/%d ledger=%d/%d ledgerV2=%d/%d sourceEntry=%d/%d sourceIngressLease=%d/%d sourceLease=%d/%d total=%d max=%d", runtime.Version(), privateB4QualifiedGoVersion, runtime.Version() == privateB4QualifiedGoVersion, unsafe.Sizeof(privateB4ByteEntry{}), unsafe.Alignof(privateB4ByteEntry{}), unsafe.Sizeof(privateB4ByteLedger{}), unsafe.Alignof(privateB4ByteLedger{}), unsafe.Sizeof(privateB4ByteLedgerV2{}), unsafe.Alignof(privateB4ByteLedgerV2{}), unsafe.Sizeof(privateB4SourceIngressEntry{}), unsafe.Alignof(privateB4SourceIngressEntry{}), unsafe.Sizeof(privateB4SourceIngressLease{}), unsafe.Alignof(privateB4SourceIngressLease{}), unsafe.Sizeof(privateB4SourceLease{}), unsafe.Alignof(privateB4SourceLease{}), privateB4SourceIngressTotalBytes, privateB4MaxOwnedBytes)
	owner, failure := newPrivateB4SourceIngressOwner()
	if failure != "" || owner == nil {
		t.Fatalf("B4_SOURCE_INGRESS_AVAILABLE failure=%s", failure)
	}
	owner.releaseTableBacking()
}

// Layout admission must not silently grant the independently qualified codec.
func TestPrivateDiscoveryUpgradePreservesEncoderGatePure(t *testing.T) {
	account := mustPrivateB4ByteAccountV2(t)
	before := account.snapshot()
	message := lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`1`), Method: "textDocument/definition", Params: json.RawMessage(`{"x":1}`)}
	body, lease, failure, err := encodePrivateB4Request(message, account, lspwire.DefaultLimits(), nil)
	if privateB4EncoderVersionSupported(runtime.Version()) {
		if err != nil || failure != "" || len(body) == 0 {
			t.Fatal("ENCODER_QUALIFICATION qualified codec refused", failure, err)
		}
		lease.release()
	} else if body != nil || lease != (privateB4ByteLeaseV2{}) || failure != session.ResourceExhausted || err == nil || account.snapshot() != before {
		t.Fatal("ENCODER_QUALIFICATION unqualified codec admitted or spent", failure, err)
	}
	t.Logf("ENCODER_QUALIFICATION version=%s qualified=%t preserved", runtime.Version(), privateB4EncoderVersionSupported(runtime.Version()))
}

func BenchmarkPrivateDirectionalOriginalV3JSON(b *testing.B) {
	for _, size := range []int{8, 32000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			body := `{"jsonrpc":"2.0","id":1,"result":[{"value":"` + strings.Repeat("x", size) + `"}]}`
			frame := []byte(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body))
			b.SetBytes(int64(len(frame)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok := directionalOriginalMessageV3(frame); !ok {
					b.Fatal("bounded frame refused")
				}
			}
		})
	}
}
