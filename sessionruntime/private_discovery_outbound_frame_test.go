package sessionruntime

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"lsp-trace/internal/directionalraw"
	"lsp-trace/internal/lspwire"
)

func TestPrivateDiscoveryOutboundNotificationAccounting(t *testing.T) {
	const body = `{"jsonrpc":"2.0","method":"initialized","params":{}}`
	wantWire := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
	for _, tc := range []struct {
		name string
		send func(*lspwire.Writer) error
	}{
		{"ordinary", func(out *lspwire.Writer) error {
			return out.Write(lspwire.Message{JSONRPC: lspwire.Version, Method: "initialized", Params: []byte(`{}`)})
		}},
		{"preencoded", func(out *lspwire.Writer) error { return out.WriteEncodedBodyPrivate([]byte(body)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limits := discoveryLimitsTest()
			window := &privateDiscoveryWindow{ctx: context.Background(), limits: limits, remaining: limits}
			var sink bytes.Buffer
			var rawCalls uint64
			want := limits
			want.RequestBytes -= uint64(len(wantWire))
			want.WireBytes -= uint64(len(wantWire))
			want.Messages--
			transport := privateDiscoveryWriter{WriteCloser: discoveryWriteCloser{frameChunkWriter(func(p []byte) (int, error) {
				if window.remaining != want {
					t.Fatalf("before transport write: remaining = %+v; want %+v", window.remaining, want)
				}
				rawCalls++
				return sink.Write(p)
			})}, w: window}
			counter := &shutdownCountingWriterPrivateV2{source: transport}
			capture := newFramedWriteCaptureBounded(checkedWriter{counter.wireWriter()}, 1024)
			if err := tc.send(lspwire.NewWriter(capture, lspwire.DefaultLimits())); err != nil {
				t.Fatal(err)
			}
			if got := sink.String(); got != wantWire {
				t.Fatalf("wire = %q; want %q", got, wantWire)
			}
			if captured, ok := capture.retainedFrame(); !ok || string(captured) != wantWire || counter.bytes != uint64(len(wantWire)) || counter.calls != rawCalls {
				t.Fatal("capture or raw-write observations differ", ok, counter.bytes, counter.calls)
			}
			if window.remaining != want {
				t.Errorf("remaining = %+v; want %+v", window.remaining, want)
			}
		})
	}
}

func TestPrivateDiscoveryOutboundDirectionalAccounting(t *testing.T) {
	const method = "callHierarchy/incomingCalls"
	limits := discoveryLimitsTest()
	window := &privateDiscoveryWindow{ctx: context.Background(), limits: limits, remaining: limits}
	var sink bytes.Buffer
	out := privateDiscoveryWriter{WriteCloser: discoveryWriteCloser{&sink}, w: window}
	r := directionalraw.NewReservation()
	var observed directionalraw.Observation
	if !r.AttachPrivate(func(_, _ string, n int) ([]byte, error) { return make([]byte, n), nil }, func(o directionalraw.Observation) { observed = o }, func() bool { return true }, func() {}) {
		t.Fatal("lease setup")
	}
	body := `{"id":1,"jsonrpc":"2.0","method":"` + method + `","params":{}}`
	wire := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
	n, frame, err := lspwire.WriteDirectionalReserved(checkedWriter{out}, []byte("1"), method, []byte(`{}`), r.Begin(method, 1, 1), 1024)
	if err != nil || n != int64(len(body)) || frame.FrameBytes != int64(len(wire)) || observed.Length != uint64(len(wire)) || sink.String() != wire {
		t.Fatalf("directional write: body=%d frame=%+v observed=%+v err=%v", n, frame, observed, err)
	}
	want := limits
	want.Messages--
	want.RequestBytes -= uint64(len(wire))
	want.WireBytes -= uint64(len(wire))
	if window.remaining != want {
		t.Fatalf("remaining = %+v; want %+v", window.remaining, want)
	}
}
