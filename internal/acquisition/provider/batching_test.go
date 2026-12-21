package provider

import (
	"context"
	"errors"
	"fmt"
	"lsp-trace/internal/acquisition"
	"strings"
	"testing"
)

func TestAcquireBatchCoverage(t *testing.T) {
	var text strings.Builder
	text.WriteString("package p\n")
	for i := 0; i < 65; i++ {
		fmt.Fprintf(&text, "func F%d() { F%d() }\n", i, (i+1)%65)
	}
	client, scope := fixture(t, &peer{sourceText: text.String()})
	// Typed acquisition already treats node/request/path counts as observations.
	// Logical scope must not regain a quota through grouped legacy preflight.
	scope.Limits.MaxNodes = 1
	zero := 0
	scope.Limits.MaxRequests = &zero
	scope.Limits.MaxPathWork = 0
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Discovery.Targets) != 65 || len(got.Execution.Targets) != 65 {
		t.Fatalf("coverage: discovered=%d acquired=%d", len(got.Discovery.Targets), len(got.Execution.Targets))
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	r, err := got.Record()
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Validate(); err != nil {
		t.Fatal(err)
	}
	byID := map[string]string{}
	for _, n := range got.Execution.Graph.Nodes {
		byID[n.ID] = n.Name
	}
	cross := false
	for _, edge := range got.Execution.Graph.Edges {
		if byID[edge.CallerNodeID] == "F64" && byID[edge.CalleeNodeID] == "F0" {
			cross = true
		}
	}
	if !cross {
		t.Fatal("last target cross-group relation lost")
	}
	changed, _ := got.Record()
	changed.Discovery.Targets[64].Name = "tampered"
	if changed.Validate() == nil {
		t.Fatal("tampered discovery membership accepted")
	}
	r.Observations[0].Params = []byte(`{}`)
	if r.Validate() == nil {
		t.Fatal("tampered parameters accepted")
	}
}

func TestSourceCaptureAccountingRecord(t *testing.T) {
	client, scope := fixture(t, &peer{})
	scope.Limits.MaxResponseBytes = 1
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal("accounting became admission", err)
	}
	record, recordErr := got.Record()
	if recordErr != nil {
		t.Fatal(recordErr)
	}
	if len(record.Observations) == 0 || record.Failure != "" {
		t.Fatal("accounting lost original observations")
	}
	if err = record.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireCancelAfterResolutionGroup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var text strings.Builder
	text.WriteString("package p\n")
	for i := 0; i < 65; i++ {
		fmt.Fprintf(&text, "func F%d() {}\n", i)
	}
	p := &peer{sourceText: text.String(), afterPrepare: func(_ string, n int) {
		if n == 130 {
			cancel()
		}
	}}
	client, scope := fixture(t, p)
	got, err := Acquire(ctx, client, scope)
	if !errors.Is(err, context.Canceled) || got.Complete() {
		t.Fatalf("cancel result: %v", err)
	}
	if len(got.Discovery.Targets) != 65 || len(got.Execution.Targets) != 65 {
		t.Fatal("lost denominator")
	}
	for i := 0; i < 64; i++ {
		if got.Execution.Targets[i].Resolution.Status != acquisition.Resolved {
			t.Fatalf("lost completed target %d", i)
		}
	}
	canceled := false
	for _, event := range got.Execution.Operations {
		if event.Result.Reason == context.Canceled.Error() {
			if event.Result.Outcome != "CANCELED" {
				t.Fatalf("caller cancellation mislabeled %s", event.Result.Outcome)
			}
			canceled = true
		}
	}
	if !canceled {
		t.Fatal("missing explicit cancellation outcome")
	}
	record, err := got.Record()
	if err != nil {
		t.Fatal(err)
	}
	if record.Failure == "" {
		t.Fatal("lost interrupted qualification")
	}
	if err = record.Validate(); err != nil {
		t.Fatal(err)
	}
}
