package sessionruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/session"
)

func TestExclusiveRoundTripSurfaceExists(t *testing.T) {
	if _, ok := reflect.TypeOf((*Manager)(nil)).MethodByName("RoundTrip"); !ok {
		t.Fatal("ASSERT_ROUNDTRIP_SURFACE: missing transport-neutral RoundTrip")
	}
}

func TestRuntimeObservationSurfaceAccountsOwnedWireAndThermalPhase(t *testing.T) {
	type fieldExpectation struct {
		name string
		typ  reflect.Type
	}
	for _, subject := range []struct {
		name   string
		typ    reflect.Type
		fields []fieldExpectation
	}{
		{"round trip", reflect.TypeOf(RoundTripResult{}), []fieldExpectation{{"Duration", reflect.TypeOf(time.Duration(0))}, {"RequestMessages", reflect.TypeOf(0)}, {"RequestBytes", reflect.TypeOf(int64(0))}, {"ThermalPhase", reflect.TypeOf("")}}},
		{"readiness", reflect.TypeOf(ReadinessSnapshot{}), []fieldExpectation{{"Duration", reflect.TypeOf(time.Duration(0))}, {"RequestMessages", reflect.TypeOf(0)}, {"RequestBytes", reflect.TypeOf(int64(0))}, {"ResponseMessages", reflect.TypeOf(0)}, {"ResponseBytes", reflect.TypeOf(int64(0))}, {"ThermalPhase", reflect.TypeOf("")}}},
	} {
		for _, want := range subject.fields {
			field, ok := subject.typ.FieldByName(want.name)
			if !ok || field.Type != want.typ {
				t.Fatalf("ASSERT_RUNTIME_OBSERVATION_SURFACE: %s field %s missing or has wrong type", subject.name, want.name)
			}
		}
	}
}

type roundTripChild struct {
	input           *io.PipeReader
	stdin           *io.PipeWriter
	output          *io.PipeWriter
	stdout          *io.PipeReader
	mode            string
	mu              sync.Mutex
	requests        []lspwire.Message
	teardowns       int
	requestSeen     chan struct{}
	releaseResponse chan struct{}
	observation     *roundTripObservation // opt-in; protected by mu
}

// roundTripObservation separates consumed frames from recorded messages. Hooks
// run outside mu so tests can inspect the stream while recording is held.
type roundTripObservation struct {
	beforeAppend func(int, lspwire.Message)
	changed      chan struct{}
	done         chan struct{}
	writeEntered chan struct{} // opt-in signal immediately before the underlying pipe write
	attempts     int
	bytes        int
}

type roundTripObservedWriter struct{ child *roundTripChild }

func (w roundTripObservedWriter) Write(p []byte) (int, error) {
	c := w.child
	c.mu.Lock()
	c.observation.attempts++
	c.observation.bytes += len(p) // attempted bytes, including blocked/failed writes
	entered := c.observation.writeEntered
	c.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	return c.stdin.Write(p)
}
func (w roundTripObservedWriter) Close() error { return w.child.stdin.Close() }

func (c *roundTripChild) observeWrites(beforeAppend func(int, lspwire.Message)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.observation = &roundTripObservation{beforeAppend: beforeAppend, changed: make(chan struct{}), done: make(chan struct{})}
}

func (c *roundTripChild) awaitRecorded(want int) {
	for {
		c.mu.Lock()
		if len(c.requests) >= want {
			c.mu.Unlock()
			return
		}
		changed, done := c.observation.changed, c.observation.done
		c.mu.Unlock()
		select {
		case <-changed:
		case <-done:
			return
		}
	}
}

func (c *roundTripChild) observedWrites() (attempts, bytes int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.observation.attempts, c.observation.bytes
}

func newRoundTripChild(mode string) *roundTripChild {
	return newRoundTripChildWithReadGate(mode, nil)
}

// The optional gate is installed before the receiver starts; existing fixtures
// retain their immediate-read behavior.
func newRoundTripChildWithReadGate(mode string, readGate <-chan struct{}) *roundTripChild {
	input, stdin := io.Pipe()
	stdout, output := io.Pipe()
	c := &roundTripChild{input: input, stdin: stdin, output: output, stdout: stdout, mode: mode}
	go func() {
		if readGate != nil {
			<-readGate
		}
		c.serve()
	}()
	return c
}
func (c *roundTripChild) serve() {
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.observation != nil {
			close(c.observation.done)
		}
	}()
	r := lspwire.NewReader(c.input, lspwire.DefaultLimits())
	w := lspwire.NewWriter(c.output, lspwire.DefaultLimits())
	for {
		msg, err := r.Read()
		if err != nil {
			return
		}
		c.mu.Lock()
		observation, ordinal := c.observation, len(c.requests)+1
		c.mu.Unlock()
		if observation != nil && observation.beforeAppend != nil {
			observation.beforeAppend(ordinal, msg)
		}
		c.mu.Lock()
		c.requests = append(c.requests, msg)
		if c.observation != nil {
			close(c.observation.changed)
			c.observation.changed = make(chan struct{})
		}
		c.mu.Unlock()
		if msg.Method == "$/cancelRequest" {
			if c.mode == "call-hierarchy-hang-incoming" || c.mode == "call-hierarchy-hang-outgoing" {
				_ = c.output.Close()
			}
			continue
		}
		if msg.Method == "textDocument/didOpen" || msg.Method == "textDocument/didChange" {
			continue
		}
		if c.requestSeen != nil && msg.Method != "$/cancelRequest" {
			select {
			case c.requestSeen <- struct{}{}:
			default:
			}
		}
		switch c.mode {
		case "controlled-success":
			<-c.releaseResponse
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`{"ok":true}`)})
		case "success":
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, Method: "window/logMessage", Params: json.RawMessage(`{"type":3}`)})
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`999`), Result: json.RawMessage(`null`)})
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`{"ok":true}`)})
		case "references-empty":
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`[]`)})
		case "document-success-then-malformed":
			if msg.Method == "textDocument/documentSymbol" {
				_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`[]`)})
			} else {
				_, _ = io.WriteString(c.output, "Content-Length: nope\r\n\r\n{}")
			}
		case "references-null":
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`null`)})
		case "call-hierarchy-hang-incoming", "call-hierarchy-hang-outgoing":
			switch msg.Method {
			case "textDocument/prepareCallHierarchy":
				var params struct {
					TextDocument struct {
						URI string `json:"uri"`
					} `json:"textDocument"`
				}
				_ = json.Unmarshal(msg.Params, &params)
				item := fmt.Sprintf(`[{"name":"Target","kind":12,"uri":%q,"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":6}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":6}}}]`, params.TextDocument.URI)
				_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(item)})
			case "callHierarchy/incomingCalls":
				if c.mode == "call-hierarchy-hang-outgoing" {
					_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`[]`)})
				}
			case "callHierarchy/outgoingCalls":
				if c.mode == "call-hierarchy-hang-incoming" {
					_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`[]`)})
				}
			}
		case "unmatched-only":
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`999`), Result: json.RawMessage(`[]`)})
		case "references-repeated":
			location := `{"uri":"file:///fixture/main.go","range":{"start":{"line":1,"character":0},"end":{"line":1,"character":1}}}`
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, Method: "window/logMessage", Params: json.RawMessage(`{"type":3}`)})
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`999`), Result: json.RawMessage(`null`)})
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`[` + location + `,` + location + `]`)})
		case "server-error":
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Error: &lspwire.RPCError{Code: -32603, Message: "boom"}})
		case "malformed":
			_, _ = io.WriteString(c.output, "Content-Length: nope\r\n\r\n{}")
		case "empty-header-block":
			_, _ = io.WriteString(c.output, "\r\n")
		case "nonempty-header-missing-length":
			_, _ = io.WriteString(c.output, "X-Test: yes\r\n\r\n")
		case "eof":
			_ = c.output.Close()
		case "hang":
		case "duplicate":
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`1`)})
			_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: msg.ID, Result: json.RawMessage(`2`)})
		}
	}
}
func (c *roundTripChild) Stdin() io.WriteCloser {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.observation != nil {
		return roundTripObservedWriter{c}
	}
	return c.stdin
}
func (c *roundTripChild) Stdout() io.ReadCloser { return c.stdout }
func (c *roundTripChild) Teardown(context.Context) managedprocess.TeardownObservation {
	c.mu.Lock()
	c.teardowns++
	c.mu.Unlock()
	_ = c.stdin.Close()
	_ = c.input.Close()
	_ = c.output.Close()
	return managedprocess.TeardownObservation{NoOSProcessJoined: true, Death: managedprocess.DeathObservation{Kind: managedprocess.DeathExited, Reap: managedprocess.ReapObservation{Kind: managedprocess.ReapComplete}}}
}
func (c *roundTripChild) Close() managedprocess.ResourceObservation {
	_ = c.stdout.Close()
	return managedprocess.ResourceObservation{Kind: managedprocess.ResourcesClosed}
}
func (c *roundTripChild) snapshot() ([]lspwire.Message, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]lspwire.Message(nil), c.requests...), c.teardowns
}

func (c *roundTripChild) waitForCancels(want int) ([]lspwire.Message, int) {
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		requests, teardowns := c.snapshot()
		count := 0
		for _, request := range requests {
			if request.Method == "$/cancelRequest" {
				count++
			}
		}
		if count >= want {
			return requests, teardowns
		}
		time.Sleep(time.Millisecond)
	}
	return c.snapshot()
}

func roundTripManager(t *testing.T, mode string) (*Manager, StartResult, *roundTripChild) {
	t.Helper()
	child := newRoundTripChild(mode)
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 4, MaxObservations: 64, MaxOperations: 2}, Starter: oneChildStarter{child}})
	if err != nil {
		t.Fatal(err)
	}
	s := m.Start(context.Background(), StartRequest{Profile: profile(t)})
	if got := m.ObserveInitialization(s.SessionID, s.Generation, true); got.State != session.Ready {
		t.Fatal(got)
	}
	return m, s, child
}

func runRoundTripAssertions(supported bool, portableAssertions, privateAssertions func()) {
	portableAssertions()
	if supported {
		privateAssertions()
	}
}

func TestRoundTripPrivateAssertionsFollowRepresentationSupport(t *testing.T) {
	for _, tc := range []struct {
		name             string
		supported        bool
		wantPrivateCalls int
	}{{"supported", true, 1}, {"unsupported", false, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			portableCalls, privateCalls := 0, 0
			runRoundTripAssertions(tc.supported, func() { portableCalls++ }, func() { privateCalls++ })
			if portableCalls != 1 || privateCalls != tc.wantPrivateCalls {
				t.Fatalf("ASSERT_ROUNDTRIP_ASSERTION_POLICY: case=%s portable=%d private=%d want_private=%d", tc.name, portableCalls, privateCalls, tc.wantPrivateCalls)
			}
		})
	}
}

func TestRoundTripRetainsProviderClassificationBeforeTerminal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		match bool
		code  uint16
	}{{"matched", true, diagnosticEventSemanticMatched}, {"mismatch", false, diagnosticEventSemanticUnmatched}} {
		t.Run(tc.name, func(t *testing.T) {
			child := newRoundTripChild("success")
			store := manageddiagnostic.NewStore(manageddiagnostic.Bounds{MaxRecords: 64, MaxBytes: 65536})
			m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 4, MaxObservations: 64, MaxOperations: 2}, Starter: oneChildStarter{child}, Diagnostics: store})
			if err != nil {
				t.Fatal(err)
			}
			s := m.Start(context.Background(), StartRequest{Profile: profile(t)})
			m.ObserveInitialization(s.SessionID, s.Generation, true)
			classified := false
			got := m.roundTrip(context.Background(), RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "textDocument/documentSymbol", Params: json.RawMessage(`{"x":1}`), Deadline: time.Now().Add(time.Second), MaxMessages: 3, MaxBytes: 4096}, func(json.RawMessage, *lspwire.RPCError) bool {
				classified = true
				return tc.match
			})
			runRoundTripAssertions(manageddiagnostic.EventRepresentationSupported(), func() {
				if got.Failure != "" || string(got.Result) != `{"ok":true}` || !classified {
					t.Fatalf("ASSERT_DOCUMENT_SYMBOL_PORTABLE_%s_CLASSIFICATION: got=%+v classified=%t", tc.name, got, classified)
				}
			}, func() {
				snapshot, ok := m.DiagnosticSnapshotFor(s.AttemptID, got.DiagnosticOperation)
				if !ok {
					t.Fatal("ASSERT_DOCUMENT_SYMBOL_COLLECTOR_SNAPSHOT")
				}
				seen, terminal := false, false
				for _, event := range snapshot.Events.Events {
					if event.Code == tc.code {
						seen = true
						if terminal {
							t.Fatal("ASSERT_DOCUMENT_SYMBOL_CLASSIFICATION_AFTER_TERMINAL")
						}
					}
					if event.Kind == manageddiagnostic.EventTerminal {
						terminal = true
					}
				}
				if !seen {
					t.Fatalf("ASSERT_DOCUMENT_SYMBOL_%s_CLASSIFICATION: %+v", tc.name, snapshot.Events)
				}
			})
		})
	}
}

func TestRoundTripMatchesWithinBoundsAndRetainsInterleaving(t *testing.T) {
	m, s, _ := roundTripManager(t, "success")
	got := m.RoundTrip(context.Background(), RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "test/method", Params: json.RawMessage(`{"x":1}`), Deadline: time.Now().Add(time.Second), MaxMessages: 3, MaxBytes: 4096})
	if got.Failure != "" || string(got.Result) != `{"ok":true}` || got.Key.ID != 1 || len(got.Notifications) != 1 || len(got.Responses) != 1 || got.Messages != 3 {
		t.Fatalf("ASSERT_ROUNDTRIP_CORRELATED_BOUNDED_SUCCESS: %+v", got)
	}
	if got.RequestMessages != 1 || got.RequestBytes <= 0 || got.Bytes <= 0 || got.Duration < 0 || got.ThermalPhase != "WARM" {
		t.Fatalf("ASSERT_ROUNDTRIP_ACCOUNTING_WARM: %+v", got)
	}
	if c := m.Census(); c.Requests != 0 || c.Workers != 0 {
		t.Fatalf("ASSERT_ROUNDTRIP_OWNERSHIP_RELEASE: %+v", c)
	}
}

func TestRoundTripRejectsNonReadyStaleAndConcurrentLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { testRoundTripCancellationOrdering(t, false, false) })
}

func TestRoundTripCancellationBeforeRequestWriteCompletes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { testRoundTripCancellationOrdering(t, true, false) })
}

func TestRoundTripCancellationWaitsForReceiverAcknowledgment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { testRoundTripCancellationOrdering(t, false, true) })
}

func testRoundTripCancellationOrdering(t *testing.T, prewrite, holdAppend bool) {
	t.Helper()
	readGate, appendGate := make(chan struct{}), make(chan struct{})
	var readOnce, appendOnce sync.Once
	releaseRead := func() { readOnce.Do(func() { close(readGate) }) }
	releaseAppend := func() { appendOnce.Do(func() { close(appendGate) }) }
	child := newRoundTripChildWithReadGate("hang", readGate)
	child.requestSeen = make(chan struct{}, 1)
	child.observeWrites(func(ordinal int, _ lspwire.Message) {
		if holdAppend && ordinal == 1 {
			<-appendGate
		}
	})
	entered := make(chan struct{}, 1)
	child.observation.writeEntered = entered
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan RoundTripResult, 1)
	started, joined := false, false
	restoreHook := func() {}
	defer func() {
		cancel()
		// Close first: early assertion failures must not accidentally complete a
		// held request, nor strand either the writer or the receiver.
		_ = child.stdin.Close()
		_ = child.input.Close()
		_ = child.output.Close()
		_ = child.stdout.Close()
		releaseAppend()
		releaseRead()
		if started && !joined {
			<-done
		}
		<-child.observation.done
		restoreHook()
	}()
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 4, MaxObservations: 64, MaxOperations: 2}, Starter: oneChildStarter{child}})
	if err != nil {
		t.Fatal(err)
	}
	written := make(chan struct{})
	previousHook := m.roundTripRequestWriteAccountedTestHook
	m.roundTripRequestWriteAccountedTestHook = func() { close(written) }
	restoreHook = func() { m.roundTripRequestWriteAccountedTestHook = previousHook }
	s := m.Start(context.Background(), StartRequest{Profile: profile(t)})
	if got := m.RoundTrip(context.Background(), RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "x"}); got.Failure != session.LifecycleConflict {
		t.Fatalf("ASSERT_ROUNDTRIP_READY_ONLY: %+v", got)
	}
	m.ObserveInitialization(s.SessionID, s.Generation, true)
	if got := m.RoundTrip(context.Background(), RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation + 1, Method: "x"}); got.Failure != session.StaleGeneration {
		t.Fatalf("ASSERT_ROUNDTRIP_EXACT_GENERATION: %+v", got)
	}
	started = true
	go func() {
		done <- m.RoundTrip(ctx, RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "x", Deadline: time.Now().Add(time.Second), MaxMessages: 1, MaxBytes: 1024})
	}()
	synctest.Wait()
	select {
	case <-entered:
	default:
		t.Fatal("ASSERT_ROUNDTRIP_WRITE_ENTRY: writer never entered pipe write")
	}
	if m.Census().Workers != 1 {
		t.Fatalf("ASSERT_ROUNDTRIP_ADMITTED_WORKER: %+v", m.Census())
	}
	if !prewrite {
		releaseRead()
		synctest.Wait()
		select {
		case <-written:
		default:
			t.Fatal("ASSERT_ROUNDTRIP_COMPLETED_REQUEST_WRITE: no successful sender completion")
		}
		if holdAppend {
			select {
			case <-child.requestSeen:
				t.Fatal("ASSERT_ROUNDTRIP_RECEIVER_HELD: write completion substituted for recording")
			default:
			}
			releaseAppend()
			synctest.Wait()
		}
		select {
		case <-child.requestSeen:
		default:
			t.Fatal("ASSERT_ROUNDTRIP_RECEIVER_ACK: no recorded request")
		}
	} else {
		select {
		case <-written:
			t.Fatal("ASSERT_ROUNDTRIP_PREWRITE_BLOCKED: request completed without consumption")
		default:
		}
	}
	if second := m.RoundTrip(context.Background(), RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "y"}); second.Failure != session.LifecycleConflict {
		t.Fatalf("ASSERT_ROUNDTRIP_EXCLUSIVE_REJECT: %+v", second)
	}
	if stop := m.Stop(context.Background(), s.SessionID, "caller"); stop.Failure != session.LifecycleConflict {
		t.Fatalf("ASSERT_ROUNDTRIP_LIFECYCLE_CONFLICT: %+v", stop)
	}
	cancel()
	synctest.Wait()
	var got RoundTripResult
	select {
	case got = <-done:
		joined = true
	default:
		t.Fatal("ASSERT_ROUNDTRIP_CANCEL_JOIN: cancellation stranded the request")
	}
	if got.Failure != session.RequestCancelled {
		t.Fatalf("ASSERT_ROUNDTRIP_CANCEL_TERMINAL: %+v", got)
	}
	// Prewrite cancellation joins before consumption is released. A postwrite
	// cancel is verified from decoded frames, never from the cancel counter.
	releaseRead()
	synctest.Wait()
	requests, teardowns := child.snapshot()
	cancels := 0
	for _, r := range requests {
		if r.Method == "$/cancelRequest" {
			cancels++
		}
	}
	wantCancels, wantRequests := 1, 2
	if prewrite {
		wantCancels, wantRequests = 0, 0
		select {
		case <-written:
			t.Fatal("ASSERT_ROUNDTRIP_PREWRITE_COMPLETION: cancelled initial write was accounted")
		default:
		}
	}
	if cancels != wantCancels || len(requests) != wantRequests {
		t.Fatalf("ASSERT_ROUNDTRIP_CANCEL_EXACTLY_ONCE: prewrite=%t count=%d requests=%+v", prewrite, cancels, requests)
	}
	t.Logf("cancellation witness: prewrite=%t heldAppend=%t recorded=%d cancels=%d joined=%t", prewrite, holdAppend, len(requests), cancels, joined)
	if teardowns != 1 || m.Census().Workers != 0 || m.Census().Requests != 0 {
		t.Fatalf("ASSERT_ROUNDTRIP_FAIL_CLOSED_RELEASE: teardown=%d census=%+v", teardowns, m.Census())
	}
}

func TestRoundTripServerAndProtocolFailures(t *testing.T) {
	m, s, _ := roundTripManager(t, "server-error")
	got := m.RoundTrip(context.Background(), RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "x", Deadline: time.Now().Add(time.Second), MaxMessages: 1, MaxBytes: 1024})
	if got.Failure != "" || got.ServerError == nil || got.ServerError.Code != -32603 {
		t.Fatalf("ASSERT_ROUNDTRIP_SERVER_ERROR: %+v", got)
	}
	for _, tc := range []struct {
		mode string
		want session.Failure
	}{{"malformed", session.SessionPoisoned}, {"eof", session.SessionCrashed}} {
		t.Run(tc.mode, func(t *testing.T) {
			m, s, _ := roundTripManager(t, tc.mode)
			got := m.RoundTrip(context.Background(), RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "x", Deadline: time.Now().Add(time.Second), MaxMessages: 1, MaxBytes: 1024})
			if got.Failure != tc.want {
				t.Fatalf("ASSERT_ROUNDTRIP_PROTOCOL_%s: %+v", tc.mode, got)
			}
		})
	}
}

func benchmarkProfile(b *testing.B) runtimeprofile.Profile {
	b.Helper()
	validated, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "benchmark", Workspace: "/workspace", Profile: "go", EnvironmentReference: "local"})
	if err != nil {
		b.Fatal(err)
	}
	return runtimeprofile.Resolve(validated)
}

func benchmarkManager(b *testing.B, child Child) (*Manager, StartResult) {
	b.Helper()
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 4, MaxObservations: 64, MaxOperations: 2}, Starter: oneChildStarter{child}})
	if err != nil {
		b.Fatal(err)
	}
	return m, m.Start(context.Background(), StartRequest{Profile: benchmarkProfile(b), Process: managedprocess.Spec{Path: "fixture"}})
}

func BenchmarkRuntimeColdReadiness(b *testing.B) {
	for i := 0; i < b.N; i++ {
		child := newReadinessChild("ready")
		m, started := benchmarkManager(b, child)
		pending := m.BeginReadiness(context.Background(), started.SessionID, started.Generation, time.Now().Add(time.Second))
		terminal, ok := m.WaitReadiness(context.Background(), pending.ID)
		if !ok || terminal.ThermalPhase != "COLD" || terminal.RequestMessages != 2 || terminal.ResponseMessages != 1 {
			b.Fatalf("cold readiness accounting: %+v", terminal)
		}
		_ = child.Teardown(context.Background())
		_ = child.Close()
	}
}

func BenchmarkRuntimeWarmRoundTrip(b *testing.B) {
	m, started, child := roundTripManagerForBenchmark(b, "success")
	b.Cleanup(func() { _ = child.Teardown(context.Background()); _ = child.Close() })
	request := RoundTripRequest{SessionID: started.SessionID, Generation: started.Generation, Method: "benchmark/method", Params: json.RawMessage(`{"x":1}`), MaxMessages: 3, MaxBytes: 4096}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		request.Deadline = time.Now().Add(time.Second)
		got := m.RoundTrip(context.Background(), request)
		if got.Failure != "" || got.ThermalPhase != "WARM" || got.RequestMessages != 1 || got.Messages != 3 {
			b.Fatalf("warm round trip accounting: %+v", got)
		}
	}
}

func BenchmarkRuntimeBusyRejection(b *testing.B) {
	m, started, child := roundTripManagerForBenchmark(b, "success")
	b.Cleanup(func() { _ = child.Teardown(context.Background()); _ = child.Close() })
	m.mu.Lock()
	m.sessions[started.SessionID].protocolOwned = true
	m.mu.Unlock()
	request := RoundTripRequest{SessionID: started.SessionID, Generation: started.Generation, Method: "benchmark/rejected"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := m.RoundTrip(context.Background(), request); got.Failure == "" {
			b.Fatal("busy round trip unexpectedly admitted")
		}
	}
}

func roundTripManagerForBenchmark(b *testing.B, mode string) (*Manager, StartResult, *roundTripChild) {
	b.Helper()
	child := newRoundTripChild(mode)
	m, started := benchmarkManager(b, child)
	m.ObserveInitialization(started.SessionID, started.Generation, true)
	return m, started, child
}

func TestRoundTripTimeoutCancelsOnceAndTerminalIsImmutable(t *testing.T) {
	m, s, child := roundTripManager(t, "hang")
	got := m.RoundTrip(context.Background(), RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "x", Deadline: time.Now().Add(15 * time.Millisecond), MaxMessages: 1, MaxBytes: 1024})
	if got.Failure != session.RequestTimeout {
		t.Fatalf("ASSERT_ROUNDTRIP_TIMEOUT_TERMINAL: %+v", got)
	}
	requests, _ := child.waitForCancels(1)
	cancels := 0
	for _, r := range requests {
		if r.Method == "$/cancelRequest" {
			cancels++
		}
	}
	if cancels != 1 {
		t.Fatalf("ASSERT_ROUNDTRIP_TIMEOUT_CANCEL_ONCE: %d", cancels)
	}
	obs := m.Observations()
	copyObs := m.Observations()
	if !reflect.DeepEqual(obs, copyObs) {
		t.Fatalf("ASSERT_ROUNDTRIP_TERMINAL_IMMUTABLE: first=%+v again=%+v", obs, copyObs)
	}
}
