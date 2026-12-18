//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"lsp-trace/internal/publication"
)

func TestRecordLegacyAndSharedPolicy(t *testing.T) {
	s, task := recordFixture(t, 2, true)
	ctx := context.Background()
	h, old, e := s.head(task.RunID)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(old, []byte(`"RecordsVersion"`)) || bytes.Contains(old, []byte(`"ClaimedRecord"`)) {
		t.Fatal("legacy serialization changed")
	}
	state, e := s.readRecordObject(ctx, "inventory-state-", h.State)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(state, []byte(`"Completed"`)) || bytes.Contains(state, []byte(`"RecordsVersion"`)) {
		t.Fatal("legacy state migrated")
	}
	var decoded durableInventoryState
	if e = strictInventory(state, &decoded); e != nil {
		t.Fatal(e)
	}
	again, _ := json.Marshal(decoded)
	if !bytes.Equal(state, again) {
		t.Fatal("legacy canonical bytes")
	}
	if _, e = s.Work(ctx, task.RunID); e == nil {
		t.Fatal("legacy implicitly opted in")
	}
	next, e := s.Submit(ctx, task.RunID, task.TaskID, "interpreter", recordAnswer())
	if e != nil {
		t.Fatal("legacy semantic denied by one-byte estimate", e)
	}
	if next.Phase != "Describe" {
		t.Fatal("legacy barrier")
	}
	h, _, e = s.head(task.RunID)
	if e != nil || h.RecordsVersion != "" || h.ClaimedRecord != nil {
		t.Fatal("legacy mode changed", e)
	}
}

func TestRecordCASAndInterruptedClaims(t *testing.T) {
	t.Run("collision", func(t *testing.T) {
		s, task := recordFixture(t, 2)
		ctx := context.Background()
		work, e := s.Work(ctx, task.RunID)
		if e != nil {
			t.Fatal(e)
		}
		var wg sync.WaitGroup
		results := make(chan error, 2)
		start := make(chan struct{})
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				_, e := s.SubmitRecord(ctx, task.TaskID, work.Records[i].Binding, recordAnswer())
				results <- e
			}(i)
		}
		close(start)
		wg.Wait()
		close(results)
		success := 0
		for e := range results {
			if e == nil {
				success++
			}
		}
		if success != 1 {
			t.Fatalf("CAS winners=%d", success)
		}
		after, e := s.Work(ctx, task.RunID)
		if e != nil {
			t.Fatal(e)
		}
		completed := 0
		for _, r := range after.Records {
			if r.Status == "COMPLETED" {
				completed++
			}
		}
		if completed != 1 || after.Task.Status != "PENDING" {
			t.Fatal("CAS lost committed completion")
		}
	})
	for _, boundary := range []string{"after-claim", "final-cas-cancel"} {
		t.Run(boundary, func(t *testing.T) {
			s, task := recordFixture(t, 2)
			ctx := context.Background()
			work, e := s.Work(ctx, task.RunID)
			if e != nil {
				t.Fatal(e)
			}
			h, _, e := s.head(task.RunID)
			if e != nil {
				t.Fatal(e)
			}
			binding := work.Records[1].Binding
			c, cancel := context.WithCancel(ctx)
			defer cancel()
			reached := false
			stage := "claimed"
			if boundary == "final-cas-cancel" {
				stage = "successor-CAS"
			}
			_, e = s.submitRecordOrTask(c, task.RunID, task.TaskID, "interpreter", recordAnswer(), &binding, func(at string) {
				if at == stage {
					reached = true
					cancel()
				}
			})
			if !reached || !errors.Is(e, context.Canceled) {
				t.Fatal("interruption did not reach full submit boundary", stage, e)
			}
			claimed, claimBytes, e := s.head(task.RunID)
			if e != nil {
				t.Fatal(e)
			}
			if claimed.ClaimedRecord == nil || *claimed.ClaimedRecord != binding || claimed.Used != h.Used || claimed.DeliverySpent != h.DeliverySpent || claimed.Status != "CLAIMED" {
				t.Fatal("claim identity or fictional unread charge")
			}
			reopened, e := publication.OpenRoot(s.Directory)
			if e != nil {
				t.Fatal(e)
			}
			defer reopened.Close()
			ss := DurableStore{Root: reopened, Directory: s.Directory}
			status, e := ss.Work(ctx, task.RunID)
			if e != nil || status.Task.Status != "UNCERTAIN_SPENT" {
				t.Fatal("uncertainty lost", status.Task.Status, e)
			}
			if _, e = ss.SubmitRecord(ctx, task.TaskID, binding, recordAnswer()); e == nil {
				t.Fatal("interrupted claim replayed")
			}
			_, after, e := ss.head(task.RunID)
			if e != nil || !bytes.Equal(after, claimBytes) {
				t.Fatal("replay changed claim", e)
			}
		})
	}
}

func TestRecordCompletionStructure(t *testing.T) {
	s, task := recordFixture(t, 2)
	ctx := context.Background()
	w, e := s.Work(ctx, task.RunID)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SubmitRecord(ctx, task.TaskID, w.Records[1].Binding, recordAnswer()); e != nil {
		t.Fatal(e)
	}
	h, _, e := s.head(task.RunID)
	if e != nil {
		t.Fatal(e)
	}
	b, e := h.sliceBudget(time.Now().Add(time.Minute), 0, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	v, e := s.state(ctx, h, b)
	if e != nil {
		t.Fatal(e)
	}
	if v.Cursor != 0 || !reflect.DeepEqual(v.Completed, []int{1}) {
		t.Fatal("first pending cursor")
	}
	for _, change := range []func(*durableInventoryState){func(v *durableInventoryState) { v.Cursor = 1 }, func(v *durableInventoryState) { v.Completed = []int{0} }, func(v *durableInventoryState) { v.Completed = []int{1, 1} }, func(v *durableInventoryState) { v.RecordsVersion = "unknown" }} {
		x := v
		change(&x)
		if e = validateRecordCompletions(ctx, x, b); e == nil {
			t.Fatal("invalid completion index accepted")
		}
	}
	// Empty/unavailable records remain present in the census, never eligible work.
	v.Prepared = append(v.Prepared, publication.StoredObject{})
	v.Report.Census = append(v.Report.Census, Lead{ID: "empty"})
	v.Report.Dispositions = append(v.Report.Dispositions, Disposition{LeadID: "empty", Status: "OBSERVED_EMPTY"})
	if e = validateRecordCompletions(ctx, v, b); e != nil {
		t.Fatal("non-source disposition lost", e)
	}
}

func TestRecordNativeCLI(t *testing.T) {
	binary := os.Getenv("LSP_RECORD_CLI")
	if binary == "" {
		t.Skip("set LSP_RECORD_CLI to a freshly built CLI for this integration gate")
	}
	s, task := recordFixture(t, 2)
	invoke := func(input []byte, args ...string) ([]byte, error) {
		t.Helper()
		argv := append([]string{"census", "durable"}, args...)
		argv = append(argv, "--store", s.Directory)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, argv...)
		cmd.Stdin = bytes.NewReader(input)
		return cmd.CombinedOutput()
	}
	raw, e := invoke(nil, "work", task.RunID)
	if e != nil {
		t.Fatalf("work: %v %s", e, raw)
	}
	var work WorkManifest
	if e = json.Unmarshal(raw, &work); e != nil {
		t.Fatal(e)
	}
	for _, r := range work.Records {
		if !strings.Contains(strings.Join(r.Operations["record_packet"], " "), "--store "+s.Directory) {
			t.Fatal("missing exact store argv")
		}
	}
	raw, e = invoke(nil, "record-packet", task.RunID, "1")
	if e != nil {
		t.Fatalf("packet: %v %s", e, raw)
	}
	var packet RecordEvidencePacket
	if e = json.Unmarshal(raw, &packet); e != nil {
		t.Fatal(e)
	}
	var adapter struct{ Text string }
	if e = json.Unmarshal(recordAnswer(), &adapter); e != nil {
		t.Fatal(e)
	}
	input, _ := json.Marshal(struct {
		Binding RecordBinding
		Answer  json.RawMessage
	}{packet.Binding, json.RawMessage(adapter.Text)})
	raw, e = invoke(input, "record-answer", task.RunID, task.TaskID)
	if e != nil {
		t.Fatalf("answer: %v %s", e, raw)
	}
	var response struct {
		Binding RecordBinding
		Task    DurableTask
	}
	if e = json.Unmarshal(raw, &response); e != nil {
		t.Fatal(e)
	}
	if response.Binding != packet.Binding || response.Task.Phase != "Describe" {
		t.Fatal("worker binding not echoed")
	}
	if raw, e = invoke(input, "record-answer", task.RunID, task.TaskID); e == nil {
		t.Fatal("CLI stale task silently replaced", string(raw))
	} else {
		var exit *exec.ExitError
		if !errors.As(e, &exit) {
			t.Fatal(e)
		}
	}
	raw, e = invoke(nil, "packet", task.RunID, response.Task.TaskID)
	if e != nil || !json.Valid(raw) {
		t.Fatalf("legacy packet route: %v %s", e, raw)
	}
	raw, e = invoke([]byte(adapter.Text), "answer", task.RunID, response.Task.TaskID)
	if e != nil {
		t.Fatalf("legacy answer route: %v %s", e, raw)
	}
	var final DurableTask
	if e = json.Unmarshal(raw, &final); e != nil || final.Phase != "GroupDecision" {
		t.Fatal("CLI completion barrier", e)
	}
}
