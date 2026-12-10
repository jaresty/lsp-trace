package sessionruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"testing"

	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
)

// Observe the buffer offered below the charging reader. Force short body
// reads so a post-read byte counter cannot accidentally satisfy the test.
type lifecycleShortReader struct{ io.Reader }

func (r lifecycleShortReader) Read(p []byte) (int, error) { return r.Reader.Read(p[:min(len(p), 7)]) }

type lifecycleScriptChild struct {
	*discoveryPipeChild
	reads *discoveryCountReader
}

func (c *lifecycleScriptChild) Stdout() io.ReadCloser { return io.NopCloser(c.reads) }

type lifecycleScriptStarter struct {
	child  *lifecycleScriptChild
	window *privateDiscoveryWindow
	before PrivateDiscoveryLimits
}

func (s *lifecycleScriptStarter) Start(ctx context.Context, spec managedprocess.Spec) (Child, managedprocess.StartObservation) {
	s.window = privateDiscoveryFrom(ctx)
	s.window.mu.Lock()
	s.before = s.window.remaining
	s.window.mu.Unlock()
	return (oneChildStarter{s.child}).Start(ctx, spec)
}

type lifecycleTranscript struct {
	outbound       []string
	inbound        int
	sent, received uint64
	err            error
}

func (p *lifecycleTranscript) serve(c *discoveryPipeChild) error {
	reader := lspwire.NewReader(c.input, lspwire.DefaultLimits())
	send := func(m lspwire.Message) error {
		var b bytes.Buffer
		if err := lspwire.NewWriter(&b, lspwire.DefaultLimits()).Write(m); err != nil {
			return err
		}
		n, err := c.output.Write(b.Bytes())
		if err != nil {
			return err
		}
		if n != b.Len() {
			return io.ErrShortWrite
		}
		p.inbound++
		p.sent += uint64(n)
		return nil
	}
	for {
		m, _, frame, err := reader.ReadWithExactFrame(1 << 20)
		if err != nil {
			return err
		}
		p.received += uint64(len(frame))
		p.outbound = append(p.outbound, m.Method)
		var result json.RawMessage
		switch m.Method {
		case "initialize":
			result = json.RawMessage(`{"capabilities":{"documentSymbolProvider":true}}`)
		case "initialized", "textDocument/didOpen":
			continue
		case "textDocument/documentSymbol":
			// Ordinary discovery retains this control message; it is not a responder.
			if err := send(lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`"peer"`), Method: "workspace/configuration", Params: json.RawMessage(`{}`)}); err != nil {
				return err
			}
			result = json.RawMessage(`[]`)
		case "shutdown":
			result = json.RawMessage(`null`)
		case "exit":
			return nil
		default:
			return fmt.Errorf("unexpected peer input: method=%q id=%s", m.Method, m.ID)
		}
		if err := send(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: result}); err != nil {
			return err
		}
	}
}

// Even an empty stream spends a message reservation before its first read.
// Keep that failed attempt out of the successful lifecycle's completed frames.
func TestPrivateDiscoveryLifecycleEOFReservation(t *testing.T) {
	limits := discoveryLimitsTest()
	w := &privateDiscoveryWindow{ctx: context.Background(), limits: limits, remaining: limits}
	r := &discoveryCountReader{Reader: bytes.NewReader(nil)}
	child := &privateDiscoveryChild{wireChild: discoveryRawChild{reader: io.NopCloser(r)}, window: w}
	w.child = child
	_, err := w.frameRecord(child)
	if err == nil || r.calls != 1 || r.bytes != 0 || r.requested == 0 {
		t.Fatalf("empty frame attempt: err=%v reads=%d bytes=%d reserved=%d", err, r.calls, r.bytes, r.requested)
	}
	if limits.Messages-w.remaining.Messages != 1 || limits.ResponseBytes-w.remaining.ResponseBytes != uint64(r.requested) || limits.WireBytes-w.remaining.WireBytes != uint64(r.requested) {
		t.Fatalf("EOF reservations: messages=%d response=%d wire=%d; read requested=%d", limits.Messages-w.remaining.Messages, limits.ResponseBytes-w.remaining.ResponseBytes, limits.WireBytes-w.remaining.WireBytes, r.requested)
	}
}

func TestPrivateDiscoveryLifecycleAccounting(t *testing.T) {
	cfg, _ := suppliedDigestConstruction(t, 1)
	f := cfg.Members[0]
	input, stdin := io.Pipe()
	stdout, output := io.Pipe()
	child := &discoveryPipeChild{input: input, stdin: stdin, stdout: stdout, output: output}
	defer child.Close()
	reads := &discoveryCountReader{Reader: lifecycleShortReader{stdout}}
	starter := &lifecycleScriptStarter{child: &lifecycleScriptChild{child, reads}}
	cfg.NewStarter = func() (Starter, error) { return starter, nil }
	done := make(chan lifecycleTranscript, 1)
	go func() {
		var p lifecycleTranscript
		p.err = p.serve(child)
		child.output.Close()
		child.input.Close()
		done <- p
	}()
	o, err := RunPrivateDiscovery(context.Background(), cfg, func(ctx context.Context, s *PrivateDiscoverySession) error {
		if err := s.Supply(ctx, f.URI, f.LanguageID); err != nil {
			return err
		}
		_, err := s.DocumentSymbols(ctx, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}})
		return err
	})
	child.Close()
	p := <-done
	if err != nil || o.Failed || !o.CleanupJoined || p.err != nil {
		t.Fatalf("session error=%v failed=%v joined=%v peer=%+v", err, o.Failed, o.CleanupJoined, p)
	}
	want := []string{"initialize", "initialized", "textDocument/didOpen", "textDocument/documentSymbol", "shutdown", "exit"}
	if !reflect.DeepEqual(p.outbound, want) || p.inbound != 4 {
		t.Fatalf("unexpected transcript: %+v", p)
	}
	before, after := starter.before, starter.window.remaining
	if got := before.Messages - after.Messages; got != uint64(len(p.outbound)+p.inbound) {
		t.Errorf("message debits=%d; completed outbound=%d inbound=%d", got, len(p.outbound), p.inbound)
	}
	if got := before.Requests - after.Requests; got != 3 {
		t.Errorf("request debits=%d; want initialize, documentSymbol, shutdown", got)
	}
	if uint64(reads.bytes) != p.sent || reads.requested <= reads.bytes {
		t.Fatalf("peer sent=%d read=%d reserved=%d", p.sent, reads.bytes, reads.requested)
	}
	if got := before.RequestBytes - after.RequestBytes; got != p.received {
		t.Errorf("request byte debit=%d; outbound wire=%d", got, p.received)
	}
	if got := before.ResponseBytes - after.ResponseBytes; got != uint64(reads.requested) {
		t.Errorf("response byte debit=%d; inbound read reservations=%d", got, reads.requested)
	}
	if got := before.WireBytes - after.WireBytes; got != p.received+uint64(reads.requested) {
		t.Errorf("wire debit=%d; outbound=%d inbound reservations=%d", got, p.received, reads.requested)
	}
	t.Logf("complete frames out=%d in=%d; message debits=%d; requests=%d; outbound bytes=%d inbound delivered=%d inbound reserved=%d", len(p.outbound), p.inbound, before.Messages-after.Messages, before.Requests-after.Requests, p.received, p.sent, reads.requested)
}
