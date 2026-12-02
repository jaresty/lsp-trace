// Standalone controlled provider; built only by the tagged qualification.
// No subprocesses, network, runtime diagnostic APIs, or source-fixture writes.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

const frameLimit = 1 << 20

type receipt struct {
	Schema, Stage, Nonce, Run, Store, Head, URI, RequestID string
	PID, PPID                                              int
	Created                                                int64
}

// protocol is deliberately bounded in bytes and messages. Time is bounded by
// main's watchdog and the real CLI's existing operation deadline. emit records
// reaching documentSymbol, NOT provider exit or completed Wait.
func protocol(in io.Reader, out io.Writer, expected string, emit func(string) error) error {
	r := bufio.NewReader(io.LimitReader(in, 4*frameLimit))
	initialized, notified, opened := false, false, false
	for n := 0; n < 16; n++ {
		line, err := r.ReadString('\n')
		if err != nil || len(line) > 128 || !strings.HasPrefix(line, "Content-Length: ") {
			return errors.New("invalid frame header")
		}
		size, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
		if err != nil || size < 1 || size > frameLimit {
			return errors.New("invalid frame size")
		}
		blank, err := r.ReadString('\n')
		if err != nil || blank != "\r\n" {
			return errors.New("invalid frame separator")
		}
		body := make([]byte, size)
		if _, err = io.ReadFull(r, body); err != nil {
			return err
		}
		var m struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if json.Unmarshal(body, &m) != nil || m.JSONRPC != "2.0" {
			return errors.New("invalid message")
		}
		switch m.Method {
		case "initialize":
			if initialized || len(m.ID) == 0 || string(m.ID) == "null" {
				return errors.New("invalid initialize")
			}
			response, err := json.Marshal(struct {
				JSONRPC string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Result  any             `json:"result"`
			}{"2.0", m.ID, map[string]any{"capabilities": map[string]any{"textDocumentSync": 1, "documentSymbolProvider": true}}})
			if err != nil {
				return err
			}
			if _, err = fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
				return err
			}
			initialized = true
		case "initialized":
			if !initialized || notified || len(m.ID) != 0 {
				return errors.New("invalid initialized")
			}
			notified = true
		case "textDocument/didOpen", "textDocument/documentSymbol":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			if !notified || json.Unmarshal(m.Params, &p) != nil || p.TextDocument.URI != expected {
				return errors.New("unexpected member")
			}
			if m.Method == "textDocument/didOpen" {
				if opened || len(m.ID) != 0 {
					return errors.New("invalid didOpen")
				}
				opened = true
				continue
			}
			if !opened || len(m.ID) == 0 || string(m.ID) == "null" || len(m.ID) > 128 {
				return errors.New("invalid documentSymbol")
			}
			return emit(string(m.ID)) // Deliberately no documentSymbol response.
		default:
			return errors.New("unexpected protocol method")
		}
	}
	return errors.New("message limit")
}

func main() {
	// Fixed invocation: receipt path, nonce, run, store, head, expected member URI.
	if len(os.Args) != 7 {
		os.Exit(81)
	}
	timer := time.AfterFunc(12*time.Second, func() { os.Exit(82) })
	defer timer.Stop()
	err := protocol(os.Stdin, os.Stdout, os.Args[6], func(id string) error {
		r := receipt{"lsp-trace.controlled-start.v1", "documentSymbol", os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6], id, os.Getpid(), os.Getppid(), time.Now().UnixNano()}
		raw, e := json.Marshal(r)
		if e != nil || len(raw) > 16384 {
			return errors.New("receipt size")
		}
		f, e := os.OpenFile(os.Args[1], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		_, e = f.Write(raw)
		return errors.Join(e, f.Close())
	})
	if err != nil {
		os.Exit(83)
	}
	// Source intent only; external test MUST NOT claim an observed provider exit.
	os.Exit(84)
}
