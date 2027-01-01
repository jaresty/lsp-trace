package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/server"
)

func TestRestartProviderPeer(t *testing.T) {
	if os.Getenv("RESTART_TEST_COUNTER") == "" {
		return
	}
	if err := os.Setenv("RESTART_TEST_PEER", "provider"); err != nil {
		t.Fatal(err)
	}
	TestRestartPrivatePeer(t)
}

// File controls belong to a unique test-created directory, never a numeric PID.
// Abrupt CLI death does not promise cleanup of grandchildren. This watchdog is
// solely a bounded test-fixture backstop; stop acknowledgement is explicit.
func restartPeerControl(heartbeat bool) {
	control := os.Getenv("RESTART_TEST_CONTROL")
	if control == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(control, "pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		os.Exit(86)
	}
	go func() {
		deadline := time.Now().Add(20 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(control, "stop")); err == nil {
				if os.WriteFile(filepath.Join(control, "stopped"), []byte("explicit fixture stop\n"), 0600) != nil {
					os.Exit(85)
				}
				os.Exit(0)
			}
			if time.Now().After(deadline) {
				os.Exit(84)
			}
			if heartbeat {
				f, err := os.OpenFile(filepath.Join(control, "heartbeat"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					os.Exit(83)
				}
				_, err = f.WriteString("beat\n")
				closed := f.Close()
				if err != nil || closed != nil {
					os.Exit(82)
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
}

// File barriers synchronize observable states; the deadline only bounds failure.
func restartPeerWait(path string) {
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		select {
		case <-deadline.C:
			os.Exit(78)
		case <-tick.C:
		}
	}
}

type restartBrokenOutput struct{}

func (restartBrokenOutput) Write([]byte) (int, error) {
	return 0, errors.New("controlled stdout failure")
}

// All fault selection lives in the test binary, not in the CLI binary.
func TestRestartPrivatePeer(t *testing.T) {
	mode := os.Getenv("RESTART_TEST_PEER")
	if mode == "" {
		return
	}
	if mode == "cli" {
		var args []string
		if json.Unmarshal([]byte(os.Getenv("RESTART_TEST_ARGS")), &args) != nil {
			os.Exit(96)
		}
		if barrier := os.Getenv("RESTART_TEST_ADMISSION"); barrier != "" {
			if os.WriteFile(filepath.Join(barrier, os.Getenv("RESTART_TEST_CONTENDER")), []byte("ready\n"), 0600) != nil {
				os.Exit(81)
			}
			restartPeerWait(filepath.Join(barrier, "release"))
		}
		point := os.Getenv("RESTART_TEST_STOP")
		testHookRestartCheckpoint = func(p string) error {
			if point == "changed-after-reservation" && p == "reserved" {
				return os.WriteFile(os.Getenv("RESTART_TEST_SOURCE"), []byte("package dirty\n"), 0600)
			}
			if p == point {
				os.Exit(97)
			}
			return nil
		}
		if point == "cleanup-failure" {
			testHookOwnedTransportClosed = func(*server.Process, *jsonrpc.Conn) error { return errors.New("controlled owned cleanup failure") }
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if point == "cancel-inflight" {
			control := os.Getenv("RESTART_TEST_CONTROL")
			go func() {
				for {
					if _, err := os.Stat(filepath.Join(control, "cancel")); err == nil {
						cancel()
						return
					}
					select {
					case <-ctx.Done():
						return
					case <-time.After(5 * time.Millisecond):
					}
				}
			}()
			testHookOwnedTransportClosed = func(*server.Process, *jsonrpc.Conn) error {
				raw, err := os.ReadFile(filepath.Join(args[3], "capture.json"))
				if err != nil {
					return err
				}
				var manifest struct{ Status string }
				if json.Unmarshal(raw, &manifest) != nil || manifest.Status != "acquiring" {
					return errors.New("terminal publication preceded owned cleanup")
				}
				return os.WriteFile(filepath.Join(control, "closed-before-terminal"), []byte("Stop/Wait and reader join returned while acquiring\n"), 0600)
			}
		}
		var output io.Writer = os.Stdout
		if point == "stdout-failure" {
			output = restartBrokenOutput{}
		}
		os.Exit(runContext(ctx, args, output, os.Stderr))
	}
	if mode == "sentinel" {
		restartPeerControl(true)
		select {}
	}
	if mode != "provider" {
		os.Exit(95)
	}
	log := func(s string) {
		f, e := os.OpenFile(os.Getenv("RESTART_TEST_COUNTER"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			os.Exit(94)
		}
		_, e = f.WriteString(s + "\n")
		e2 := f.Close()
		if e != nil || e2 != nil {
			os.Exit(93)
		}
	}
	// One native append binds each start to its unique instance, even when
	// competing providers launch concurrently in a negative control.
	log(fmt.Sprintf("start\ninstance=%s control=%s pid=%d", rand.Text(), os.Getenv("RESTART_TEST_CONTROL"), os.Getpid()))
	restartPeerControl(false)
	input := bufio.NewReader(os.Stdin)
	for {
		n := 0
		for {
			line, e := input.ReadString('\n')
			if e != nil {
				os.Exit(0)
			}
			if line == "\r\n" {
				break
			}
			if strings.HasPrefix(line, "Content-Length: ") {
				n, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
			}
		}
		raw := make([]byte, n)
		if _, e := io.ReadFull(input, raw); e != nil {
			os.Exit(92)
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(raw, &m) != nil {
			os.Exit(91)
		}
		log(m.Method)
		if m.Method == "exit" {
			os.Exit(0)
		}
		if len(m.ID) == 0 {
			continue
		}
		if m.Method == "textDocument/documentSymbol" && os.Getenv("RESTART_TEST_BLOCK") == "1" {
			control := os.Getenv("RESTART_TEST_CONTROL")
			if control == "" {
				os.Exit(88)
			}
			if err := os.WriteFile(filepath.Join(control, "inflight"), []byte(m.Method+"\n"), 0600); err != nil {
				os.Exit(87)
			}
			// No response is fabricated. The owning transport kills a canceled
			// peer; the crash driver explicitly stops its orphaned fixture.
			select {}
		}
		if hold := os.Getenv("RESTART_TEST_HOLD"); hold != "" && m.Method == "textDocument/documentSymbol" {
			if os.WriteFile(filepath.Join(hold, "inflight"), []byte("query pending\n"), 0600) != nil {
				os.Exit(80)
			}
			restartPeerWait(filepath.Join(hold, "release"))
		}
		result := "null"
		if marker := os.Getenv("RESTART_TEST_SYMBOL"); marker != "" {
			switch m.Method {
			case "textDocument/documentSymbol":
				result = `[{"name":` + strconv.Quote(marker) + `,"kind":12,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":11}},"selectionRange":{"start":{"line":1,"character":5},"end":{"line":1,"character":6}}}]`
			case "textDocument/definition", "textDocument/references":
				var p struct {
					TextDocument struct {
						URI string `json:"uri"`
					} `json:"textDocument"`
				}
				if json.Unmarshal(m.Params, &p) != nil {
					os.Exit(79)
				}
				result = `[{"uri":` + strconv.Quote(p.TextDocument.URI) + `,"range":{"start":{"line":1,"character":5},"end":{"line":1,"character":6}}}]`
			}
		}
		if m.Method == "initialize" {
			result = `{"capabilities":{"documentSymbolProvider":true,"definitionProvider":true,"referencesProvider":true,"callHierarchyProvider":true}}`
		}
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, m.ID, result)
		if _, e := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); e != nil {
			os.Exit(90)
		}
		log("complete:" + m.Method)
	}
}
