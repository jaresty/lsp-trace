package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
)

func retainedCarrier(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../cmd/lsp-trace/testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRetainedBatchValidation(t *testing.T) {
	raw := retainedCarrier(t)
	scope, batch, err := RetainedBatch(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Evidence) != 2 || batch.Coverage.PlanMembers != 2 || batch.Coverage.EligibleSources != 2 {
		t.Fatal("fixture coverage", batch.Coverage)
	}
	if err = validateBatchContext(t.Context(), batch, &scope); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Batch){
		"coverage":         func(b *Batch) { b.Coverage.PlanMembers++ },
		"body":             func(b *Batch) { b.Evidence[0].Unit.Body += "forged" },
		"source identity":  func(b *Batch) { b.Evidence[0].Unit.URI += "other" },
		"request":          func(b *Batch) { b.Evidence[0].Request.Envelope.AdmissionID = "other" },
		"policy":           func(b *Batch) { b.Structure.Proposal = []byte(`{}`) },
		"missing evidence": func(b *Batch) { b.Evidence = b.Evidence[1:] },
		"shared context":   func(b *Batch) { b.Evidence[0].Retained.SharedContext = []byte(`{}`) },
	} {
		t.Run(name, func(t *testing.T) {
			changed := clone(batch)
			mutate(&changed)
			if validateBatchContext(t.Context(), changed, &scope) == nil {
				t.Fatal("forged derived batch accepted")
			}
		})
	}
	wrong := Scope{Roots: []string{"other"}}
	if validateBatchContext(t.Context(), batch, &wrong) == nil {
		t.Fatal("scope mismatch accepted")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err = RetainedBatch(canceled, raw); !errors.Is(err, context.Canceled) {
		t.Fatal("caller cancellation", err)
	}
	if _, _, err = RetainedBatch(nil, raw); err == nil {
		t.Fatal("nil context accepted")
	}
}

func TestRetainedBatchRejectsCarrierCorrespondence(t *testing.T) {
	raw := retainedCarrier(t)
	for name, mutate := range map[string]func(*census.MixedCollection){
		"scope":   func(c *census.MixedCollection) { c.Discovery.Discovery.Workspace += "/other" },
		"depth":   func(c *census.MixedCollection) { c.Planning.DownDepth++ },
		"result":  func(c *census.MixedCollection) { c.Results[0].Projection = []byte(`{}`) },
		"payload": func(c *census.MixedCollection) { c.Executions[0].Proof = []byte(`{}`) },
		"source": func(c *census.MixedCollection) {
			c.Discovery.Sources[0].Supply.Content = append(c.Discovery.Sources[0].Supply.Content, 'x')
		},
	} {
		t.Run(name, func(t *testing.T) {
			var c census.MixedCollection
			if err := json.Unmarshal(raw, &c); err != nil {
				t.Fatal(err)
			}
			mutate(&c)
			changed, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			changed = append(changed, '\n')
			if bytes.Equal(raw, changed) {
				t.Fatal("ineffective negative")
			}
			if _, _, err = RetainedBatch(t.Context(), changed); err == nil {
				t.Fatal("inconsistent carrier accepted")
			}
		})
	}
}

func TestRetainedUnboundedFormatter(t *testing.T) {
	_, b, err := RetainedBatch(t.Context(), retainedCarrier(t))
	if err != nil {
		t.Fatal(err)
	}
	e := b.Evidence[0]
	ordinary, err := dr.FormatRetainedWorkspaceReferenceRequestV4(e.Unit, e.Trace, 0, 1<<20)
	if err != nil || !bytes.Equal([]byte(ordinary.Envelope.Prompt), []byte(e.Request.Envelope.Prompt)) {
		t.Fatal("ordinary formatter drift", err)
	}
	large, err := json.Marshal(struct{ Content string }{string(bytes.Repeat([]byte("x"), 2<<20))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = dr.FormatRetainedWorkspaceReferenceRequestV4(e.Unit, large, 0, 1<<20); err == nil {
		t.Fatal("legacy bound changed")
	}
	if _, err = dr.FormatRetainedWorkspaceReferenceRequestV4Unbounded(e.Unit, large); err != nil {
		t.Fatal("common byte quota", err)
	}
	if _, err = dr.FormatRetainedWorkspaceReferenceRequestV4Unbounded(e.Unit, []byte(`{`)); err == nil {
		t.Fatal("malformed accepted")
	}
}

func TestRetainedBatchOwnerReopenScope(t *testing.T) {
	raw := retainedCarrier(t)
	scope, b, err := RetainedBatch(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "run.json")
	o, err := NewRetained(path, func(ctx context.Context, _ Scope) (Batch, error) { return b, ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), scope)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	for {
		v, err := o.Read(run, Selection{})
		if err != nil {
			t.Fatal(err)
		}
		if v.Status != "acquiring" {
			if v.Status != "ready" {
				t.Fatal(v.Failure)
			}
			break
		}
		select {
		case <-deadline:
			t.Fatal("startup timeout")
		case <-time.After(time.Millisecond):
		}
	}
	if _, err = Reopen(path); err != nil {
		t.Fatal(err)
	}
	// Recompute the ordinary snapshot digest: scope/projection checks, not just
	// the envelope hash, must reject a consistent-looking modified snapshot.
	for name, change := range map[string]func(*snapshot){
		"wrong_scope":       func(s *snapshot) { s.Scope.Roots = []string{"forged scope"} },
		"wrong_coverage":    func(s *snapshot) { s.Batch.Coverage.PlanMembers++ },
		"wrong_body":        func(s *snapshot) { s.Batch.Evidence[0].Unit.Body += "forged body" },
		"missing_native":    func(s *snapshot) { s.Batch.Structure.Native = nil },
		"missing_structure": func(s *snapshot) { s.Batch.Structure = nil },
		"unknown_origin":    func(s *snapshot) { s.Origin = "unknown" },
	} {
		t.Run(name, func(t *testing.T) {
			s := clone(o.state)
			change(&s)
			if err := (&Owner{path: path}).save(t.Context(), s); err != nil {
				t.Fatal(err)
			}
			if _, err := Reopen(path); !errors.Is(err, ErrInvalid) {
				t.Fatalf("modified snapshot: got %v, want ErrInvalid", err)
			}
		})
	}
}
