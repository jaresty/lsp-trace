package sessionruntime

import (
	"context"
	"reflect"
	"testing"
	"time"

	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/session"
)

func TestDiagnosticHandlesExposeNoConstructibleSemanticFields(t *testing.T) {
	for _, typ := range []reflect.Type{
		reflect.TypeOf(DiagnosticSessionHandle{}),
		reflect.TypeOf(DiagnosticGenerationHandle{}),
		reflect.TypeOf(DiagnosticOperationHandle{}),
	} {
		for i := 0; i < typ.NumField(); i++ {
			if typ.Field(i).IsExported() {
				t.Fatalf("ASSERT_RUNTIME_HANDLE_UNFORGEABLE: %s.%s is exported", typ, typ.Field(i).Name)
			}
		}
	}
}

func TestReadinessCancellationCleanupHasSingleOwnerAndJoinsReader(t *testing.T) {
	tests := []struct {
		name        string
		mode        string
		begin       func(*Manager, StartResult, context.Context) (ReadinessSnapshot, func())
		wantFailure session.Failure
	}{
		{
			name: "caller cancellation",
			mode: "hang",
			begin: func(m *Manager, started StartResult, parent context.Context) (ReadinessSnapshot, func()) {
				ctx, cancel := context.WithCancel(parent)
				pending := m.BeginReadiness(ctx, started.SessionID, started.Generation, time.Now().Add(time.Second))
				return pending, cancel
			},
			wantFailure: session.RequestCancelled,
		},
		{
			name: "readiness deadline",
			mode: "hang",
			begin: func(m *Manager, started StartResult, parent context.Context) (ReadinessSnapshot, func()) {
				pending := m.BeginReadiness(parent, started.SessionID, started.Generation, time.Unix(1, 0))
				return pending, func() {}
			},
			wantFailure: session.InitializationTimeout,
		},
		{
			name: "cleanup error",
			mode: "cleanup-error",
			begin: func(m *Manager, started StartResult, parent context.Context) (ReadinessSnapshot, func()) {
				ctx, cancel := context.WithCancel(parent)
				pending := m.BeginReadiness(ctx, started.SessionID, started.Generation, time.Now().Add(time.Second))
				return pending, cancel
			},
			wantFailure: session.RequestCancelled,
		},
		{
			name: "already exited",
			mode: "already-exited",
			begin: func(m *Manager, started StartResult, parent context.Context) (ReadinessSnapshot, func()) {
				ctx, cancel := context.WithCancel(parent)
				pending := m.BeginReadiness(ctx, started.SessionID, started.Generation, time.Now().Add(time.Second))
				return pending, cancel
			},
			wantFailure: session.RequestCancelled,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			child := newReadinessChild(test.mode)
			store := manageddiagnostic.NewStore(manageddiagnostic.Bounds{MaxRecords: 16, MaxBytes: 16384})
			m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 4, MaxObservations: 32, MaxOperations: 4}, Starter: oneChildStarter{child}, Diagnostics: store})
			if err != nil {
				t.Fatal(err)
			}
			started := m.Start(context.Background(), StartRequest{Profile: profile(t)})
			ctx, _ := diagnosticTestScope(t, m, started.DiagnosticGeneration)
			pending, trigger := test.begin(m, started, ctx)
			trigger()
			terminal, found := m.WaitReadiness(context.Background(), pending.ID)
			if !found || terminal.Failure != test.wantFailure {
				t.Fatalf("ASSERT_RUNTIME_READINESS_CANCELLATION_TERMINAL: found=%t terminal=%+v", found, terminal)
			}
			teardowns, closes := child.cleanupCounts()
			if teardowns != 1 || closes != 1 {
				t.Fatalf("ASSERT_RUNTIME_READINESS_SINGLE_CLEANUP_OWNER: teardown=%d close=%d", teardowns, closes)
			}
			set := diagnosticTestSnapshot(t, m, string(started.AttemptID), started.DiagnosticGeneration, terminal.DiagnosticOperation)
			snapshot := set.Operations()[0]
			if !snapshot.Events.Closed {
				t.Fatal("readiness source not closed")
			}
			lateIndex, terminalIndex := -1, -1
			for i, event := range snapshot.Events.Events {
				switch event.Code {
				case diagnosticEventLate:
					lateIndex = i
				case diagnosticEventTerminalFailure:
					terminalIndex = i
				}
			}
			if lateIndex < 0 || terminalIndex < 0 || lateIndex >= terminalIndex {
				t.Fatalf("ASSERT_RUNTIME_READINESS_READER_JOINED_BEFORE_DIAGNOSTIC_FINALIZATION: late=%d terminal=%d events=%+v", lateIndex, terminalIndex, snapshot.Events.Events)
			}
		})
	}
}
