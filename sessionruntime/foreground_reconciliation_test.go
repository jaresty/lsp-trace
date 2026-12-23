package sessionruntime

import (
	"context"
	"errors"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/session"
	"testing"
)

func TestForegroundReconciliationExactGeneration(t *testing.T) {
	for _, mode := range []string{"joined", "bare", "stderr-unjoined", "stderr-failed", "resource-failed", "reader-unjoined", "contained-failed", "contained-unknown", "wrong-generation"} {
		t.Run(mode, func(t *testing.T) {
			child := newReapJoinChild()
			m, starter := reapManager(t, 1, child, referenceChild{})
			start := m.Start(context.Background(), StartRequest{Profile: profile(t)})
			stop := m.Stop(context.Background(), start.SessionID, "stop")
			failed := waitOperation(t, m, stop.IntentID, OperationFailed)
			if failed.Failure != session.SessionReapIncomplete {
				t.Fatal(failed)
			}
			o := completedReapObservation()
			o.DirectChildJoined = true
			o.Census = managedprocess.GroupCensusObservation{NotChecked: true}
			switch mode {
			case "bare":
				o.DirectChildJoined = false
			case "stderr-unjoined":
				o.StderrJoined = false
			case "stderr-failed":
				o.Death.StderrDelivery.Err = errors.New("stderr failed")
			case "contained-failed":
				o.Census = managedprocess.GroupCensusObservation{Bounded: true, Err: errors.New("census failed")}
			case "contained-unknown":
				o.Census = managedprocess.GroupCensusObservation{Bounded: true, NotChecked: true}
			}
			m.mu.Lock()
			state := m.sessions[start.SessionID].reap
			switch mode {
			case "resource-failed":
				state.resources = managedprocess.ResourceObservation{Kind: managedprocess.ResourcesCloseFailed}
			case "reader-unjoined":
				state.readersJoined = false
			case "wrong-generation":
				state.generation++
			}
			m.mu.Unlock()
			child.join <- o
			next := m.Restart(context.Background(), start.SessionID, "restart")
			if mode == "joined" {
				if next.Failure != "" {
					t.Fatal("explicit foreground join rejected", next)
				}
				terminal := waitOperation(t, m, next.IntentID, OperationComplete)
				if terminal.Failure != "" || recordByID(t, m, start.SessionID).Generation != 2 || starter.Starts() != 2 || child.joins.Load() != 1 || child.teardowns.Load() != 1 || child.closeCalls.Load() != 1 {
					t.Fatal("generation/custody changed", terminal)
				}
			} else {
				if next.Failure != session.SessionReapIncomplete || recordByID(t, m, start.SessionID).Generation != 1 || starter.Starts() != 1 {
					t.Fatal("unconfirmed retirement promoted", next)
				}
			}
		})
	}
}
