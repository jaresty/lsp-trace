package sessionruntime

import (
	"bytes"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/session"
)

// These probes exercise the actual standard-library invocation before changing
// production admission. They are not native-process or lifecycle qualification.
func TestGo127EncoderInvocationPure(t *testing.T) {
	if runtime.Version() != "go1.27.4" {
		t.Fatalf("qualification requires Go1.27.4, got %s", runtime.Version())
	}
	for _, tc := range []struct{ name, raw, want string }{
		{"escaping", ` { "x" : "<&>\u2028\u2029" } `, `{"x":"\u003c\u0026\u003e\u2028\u2029"}`},
		{"raw-spelling", `{"x":"\u0061","n":1.00}`, `{"x":"\u0061","n":1.00}`},
		{"empty", `[  ]`, `[]`},
		{"null", `null`, `null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.raw)
			saved := bytes.Clone(raw)
			m := lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`1`), Method: "m", Params: raw}
			want := []byte(`{"jsonrpc":"2.0","id":1,"method":"m","params":` + tc.want + `}`)
			a := mustPrivateB4ByteAccountV2(t)
			before := a.snapshot()
			called := false
			var sink *privateB4EncoderSink
			sink = &privateB4EncoderSink{account: a, maxBody: int64(len(want)), beforeReserve: func(got *privateB4ByteAccountV2) {
				called = true
				if got != a || sink.body != nil || a.snapshot() != before {
					t.Fatal("reserve-before-copy/order violated")
				}
			}}
			if err := json.NewEncoder(sink).Encode(m); err != nil {
				t.Fatal(err)
			}
			if !called || sink.calls != 1 || !bytes.Equal(sink.body, want) || len(sink.body) != cap(sink.body) || !bytes.Equal(raw, saved) {
				t.Fatalf("shape/custody mismatch calls=%d body=%q want=%q", sink.calls, sink.body, want)
			}
			need := uint64(canonicalRequestFrameBytes(len(want)))
			after := a.snapshot()
			if after.Live != before.Live+need || after.Cumulative != before.Cumulative+need {
				t.Fatalf("canonical charge %+v -> %+v need=%d", before, after, need)
			}
			sink.lease.release()
			sink.lease.release()
			if got := a.snapshot(); got.Live != before.Live || got.Cumulative != after.Cumulative {
				t.Fatalf("release/refund mismatch %+v", got)
			}
		})
	}
	t.Run("default-limit-equality-and-plus-one", func(t *testing.T) {
		const prefix = `{"jsonrpc":"2.0","id":1,"method":"m","params":"`
		const suffix = `"}`
		max := int(lspwire.DefaultLimits().MaxBodyBytes)
		for _, bodySize := range []int{max, max + 1} {
			m := lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`1`), Method: "m", Params: json.RawMessage(`"` + strings.Repeat("x", bodySize-len(prefix)-len(suffix)) + `"`)}
			a := mustPrivateB4ByteAccountV2(t)
			before := a.snapshot()
			called := false
			sink := &privateB4EncoderSink{account: a, maxBody: int64(max), beforeReserve: func(*privateB4ByteAccountV2) { called = true }}
			err := json.NewEncoder(sink).Encode(m)
			if bodySize == max {
				if err != nil || sink.calls != 1 || len(sink.body) != max || !called {
					t.Fatalf("exact limit refused: %v len=%d", err, len(sink.body))
				}
				sink.lease.release()
			} else if err == nil || sink.failure != session.ResourceExhausted || sink.body != nil || called || a.snapshot() != before {
				t.Fatal("plus-one copied/spent/admitted")
			}
		}
	})
	t.Run("malformed-before-write", func(t *testing.T) {
		a := mustPrivateB4ByteAccountV2(t)
		before := a.snapshot()
		sink := &privateB4EncoderSink{account: a, maxBody: 1024}
		err := json.NewEncoder(sink).Encode(lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`1`), Method: "m", Params: json.RawMessage(`{"x":`)})
		if err == nil || sink.calls != 0 || sink.body != nil || a.snapshot() != before {
			t.Fatal("malformed input reached write or spending")
		}
	})
	t.Run("sink-negative-shapes", func(t *testing.T) {
		for _, raw := range [][]byte{nil, []byte(`{}`)} {
			a := mustPrivateB4ByteAccountV2(t)
			before := a.snapshot()
			s := &privateB4EncoderSink{account: a, maxBody: 1024}
			if _, err := s.Write(raw); err == nil || s.body != nil || a.snapshot() != before {
				t.Fatal("invalid shape accepted/spent")
			}
		}
		a := mustPrivateB4ByteAccountV2(t)
		s := &privateB4EncoderSink{account: a, maxBody: 1024}
		if _, err := s.Write([]byte("{}\n")); err != nil {
			t.Fatal(err)
		}
		before := a.snapshot()
		if _, err := s.Write([]byte("{}\n")); err == nil || a.snapshot() != before {
			t.Fatal("second write admitted/spent")
		}
		s.lease.release()
	})
}

func TestGo127DiagnosticAdmissionPure(t *testing.T) {
	for _, version := range []string{"", "go1.26.5", "go1.27.3", "go1.27.5", "devel go1.27"} {
		if privateDiagnosticVersionSupported(version) {
			t.Fatalf("unqualified diagnostic version admitted: %q", version)
		}
	}
	if !manageddiagnostic.EventRepresentationSupported() {
		if managerDiagnosticRepresentationSupported() || privateDiagnosticHistoryRepresentationSupported() {
			t.Fatal("unsupported event platform admitted by parent")
		}
		return
	}
	if !managerDiagnosticRepresentationSupported() || !privateDiagnosticHistoryRepresentationSupported() {
		t.Fatal("qualified diagnostic layout refused")
	}
	owner, failure := newManagerDiagnosticOwner()
	if failure != "" || owner == nil || owner.snapshot().Live != managerDiagnosticFixedBytes() {
		t.Fatal("qualified fixed reservation refused", failure)
	}
	if !owner.releaseTableBacking() || owner.releaseTableBacking() {
		t.Fatal("fixed release not one-shot")
	}
}

func TestGo127DiagnosticLayoutPure(t *testing.T) {
	if runtime.Version() != "go1.27.4" {
		t.Fatal("unqualified toolchain")
	}
	for _, x := range []struct {
		name              string
		size, align, want uintptr
	}{
		{"event", unsafe.Sizeof(manageddiagnostic.Event{}), unsafe.Alignof(manageddiagnostic.Event{}), 40},
		{"entry", unsafe.Sizeof(managerDiagnosticEntry{}), unsafe.Alignof(managerDiagnosticEntry{}), 24},
		{"lease", unsafe.Sizeof(managerDiagnosticLease{}), unsafe.Alignof(managerDiagnosticLease{}), 24},
		{"owner", unsafe.Sizeof(managerDiagnosticOwner{}), unsafe.Alignof(managerDiagnosticOwner{}), 24608},
		{"slot", unsafe.Sizeof(privateDiagnosticHistorySlot{}), unsafe.Alignof(privateDiagnosticHistorySlot{}), 528},
		{"history", unsafe.Sizeof(privateDiagnosticHistory{}), unsafe.Alignof(privateDiagnosticHistory{}), 542744},
		{"ref", unsafe.Sizeof(privateDiagnosticHistoryRef{}), unsafe.Alignof(privateDiagnosticHistoryRef{}), 16},
		{"handle", unsafe.Sizeof(DiagnosticOperationHandle{}), unsafe.Alignof(DiagnosticOperationHandle{}), 72},
	} {
		if x.size != x.want || x.align != 8 {
			t.Fatalf("%s size/align=%d/%d want=%d/8", x.name, x.size, x.align, x.want)
		}
	}
	if unsafe.Offsetof(managerDiagnosticOwner{}.entries) != 24 || unsafe.Offsetof(managerDiagnosticOwner{}.backingReleased) != 24600 {
		t.Fatal("owner offsets changed")
	}
	t.Logf("GO127_LAYOUT event=40/8 owner=24608/8 history=542744/8 fixed=%d platform=%s/%s", managerDiagnosticFixedBytes(), runtime.GOOS, runtime.GOARCH)
}
