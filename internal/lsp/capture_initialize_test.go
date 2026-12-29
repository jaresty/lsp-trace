package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"lsp-trace/internal/jsonrpc"
)

type captureInitWriter struct {
	reply        *io.PipeWriter
	result       string
	requestError bool
	notifyError  bool
	params       []byte
	notified     bool
}

func (w *captureInitWriter) Write(raw []byte) (int, error) {
	body := bytes.SplitN(raw, []byte("\r\n\r\n"), 2)[1]
	var request struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		return 0, err
	}
	if request.Method == "initialized" {
		w.notified = true
		if w.notifyError {
			return 0, errors.New("controlled initialized write failure")
		}
		return len(raw), nil
	}
	w.params = append([]byte(nil), request.Params...)
	response := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, request.ID, w.result)
	if w.requestError {
		response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32603,"message":"controlled initialization error"}}`, request.ID)
	}
	go func() { _, _ = fmt.Fprintf(w.reply, "Content-Length: %d\r\n\r\n%s", len(response), response) }()
	return len(raw), nil
}
func captureInitClient(t *testing.T, w *captureInitWriter) *Client {
	t.Helper()
	r, p := io.Pipe()
	w.reply = p
	conn := jsonrpc.New(r, w)
	t.Cleanup(func() { _ = p.Close(); _ = r.Close(); <-conn.Done() })
	return NewClient(conn)
}
func TestCaptureObservedInitialization(t *testing.T) {
	t.Run("original-result-and-params", func(t *testing.T) {
		raw := `{ "capabilities" : {"definitionProvider":{},"referencesProvider":false,"positionEncoding":"utf-16"}, "extension" : [1, 2] }`
		w := &captureInitWriter{result: raw}
		c := captureInitClient(t, w)
		o, err := c.InitializeObserved(context.Background(), "file:///scope")
		captureCheck(t, "P1-initialize-success", func() bool { return err == nil })
		captureCheck(t, "P2-original-result", func() bool { return string(o.Result) == raw })
		captureCheck(t, "P2-original-params", func() bool { return bytes.Equal(o.Params, w.params) })
		captureCheck(t, "P1-utf16-offer", func() bool { return strings.Contains(string(o.Params), `"positionEncodings":["utf-16"]`) })
		captureCheck(t, "P1-notification-receipt", func() bool { return o.NotificationAttempted })
		captureCheck(t, "P1-notification-wire", func() bool { return w.notified })
	})
	t.Run("notification-failure", func(t *testing.T) {
		w := &captureInitWriter{result: `{"capabilities":{}}`, notifyError: true}
		o, err := captureInitClient(t, w).InitializeObserved(context.Background(), "file:///scope")
		captureCheck(t, "P4-notification-error", func() bool { return err != nil })
		captureCheck(t, "P4-notification-diagnostic", func() bool { return o.NotificationError != "" })
		captureCheck(t, "P4-notification-attempt", func() bool { return o.NotificationAttempted })
		captureCheck(t, "P2-notification-result", func() bool { return string(o.Result) == w.result })
		captureCheck(t, "P4-request-independent", func() bool { return o.RequestError == "" })
	})
	t.Run("request-failure", func(t *testing.T) {
		w := &captureInitWriter{result: `null`, requestError: true}
		o, err := captureInitClient(t, w).InitializeObserved(context.Background(), "file:///scope")
		captureCheck(t, "P4-request-error", func() bool { return err != nil })
		captureCheck(t, "P4-request-diagnostic", func() bool { return o.RequestError != "" })
		captureCheck(t, "P4-request-no-notify-receipt", func() bool { return !o.NotificationAttempted })
		captureCheck(t, "P4-request-no-notify-wire", func() bool { return !w.notified })
	})
	for _, raw := range []string{`null`, `[]`, `{}`, `{"capabilities":null}`, `{"capabilities":[]}`, `{"Capabilities":{}}`, `{"capabilities":"invalid","Capabilities":{}}`, `{"Capabilities":{},"capabilities":"invalid"}`} {
		t.Run("invalid-"+raw, func(t *testing.T) {
			w := &captureInitWriter{result: raw}
			o, err := captureInitClient(t, w).InitializeObserved(context.Background(), "file:///scope")
			captureCheck(t, "P1-invalid-init-error", func() bool { return err != nil })
			captureCheck(t, "P1-invalid-init-diagnostic", func() bool { return o.DecodeError != "" })
			captureCheck(t, "P1-invalid-init-no-notify", func() bool { return !o.NotificationAttempted })
			captureCheck(t, "P2-invalid-init-bytes", func() bool { return string(o.Result) == raw })
		})
	}
	t.Run("legacy-offer-unchanged", func(t *testing.T) {
		w := &captureInitWriter{result: `{"capabilities":{}}`}
		c := captureInitClient(t, w)
		err := c.Initialize(context.Background(), "file:///scope")
		captureCheck(t, "P6-legacy-initialize", func() bool { return err == nil })
		captureCheck(t, "P6-legacy-no-encoding-offer", func() bool { return !strings.Contains(string(w.params), "positionEncodings") })
		captureCheck(t, "P6-legacy-no-definition-offer", func() bool { return !strings.Contains(string(w.params), `"definition"`) })
	})
}
