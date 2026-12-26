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

	"lsp-trace/internal/acquisition/provider"
	dr "lsp-trace/internal/describerequest"
)

func retainedCarrier(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../cmd/lsp-trace/testdata/inventory-provider-record.json")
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
		"record source":    func(b *Batch) { b.Source.Sources[0].Content[0] ^= 1 },
		"classic carrier":  func(b *Batch) { b.Structure.Native = []byte(`{}`) },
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
	for name, mutate := range map[string]func(*provider.Record){
		"scope":   func(c *provider.Record) { c.Scope.Workspace += "/other" },
		"depth":   func(c *provider.Record) { c.Scope.DownDepth++ },
		"result":  func(c *provider.Record) { c.Observations[0].Result = []byte(`{}`) },
		"payload": func(c *provider.Record) { c.Observations[0].Params = []byte(`{}`) },
		"source":  func(c *provider.Record) { c.Sources[0].Content = append(c.Sources[0].Content, 'x') },
		"absent completion": func(c *provider.Record) {
			c.Execution = bytes.Replace(c.Execution, []byte(`"completion_policy":"CENSUS_EVIDENCE_V1",`), nil, 1)
			c.Inputs.Request = bytes.Replace(c.Inputs.Request, []byte(`"completion_policy":"CENSUS_EVIDENCE_V1",`), nil, 1)
		},
		"absent traversal": func(c *provider.Record) {
			c.Execution = bytes.Replace(c.Execution, []byte(`"root_traversal_policy":"CENSUS_FRONTIERS_V1",`), nil, 1)
			c.Inputs.Request = bytes.Replace(c.Inputs.Request, []byte(`"root_traversal_policy":"CENSUS_FRONTIERS_V1",`), nil, 1)
		},
		"unknown completion": func(c *provider.Record) {
			c.Execution = bytes.Replace(c.Execution, []byte(`CENSUS_EVIDENCE_V1`), []byte(`UNKNOWN`), 1)
			c.Inputs.Request = bytes.Replace(c.Inputs.Request, []byte(`CENSUS_EVIDENCE_V1`), []byte(`UNKNOWN`), 1)
		},
		"unknown traversal": func(c *provider.Record) {
			c.Execution = bytes.Replace(c.Execution, []byte(`CENSUS_FRONTIERS_V1`), []byte(`UNKNOWN`), 1)
			c.Inputs.Request = bytes.Replace(c.Inputs.Request, []byte(`CENSUS_FRONTIERS_V1`), []byte(`UNKNOWN`), 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var c provider.Record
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
	packet := bytes.TrimPrefix([]byte(e.Request.Envelope.Prompt), []byte(dr.VariantEPromptPrefix+dr.MixedFolderInstructions))
	ordinary, err := dr.FormatMixedFolderRequest(e.Unit, packet, 0, 1<<20)
	if err != nil || !bytes.Equal([]byte(ordinary.Envelope.Prompt), []byte(e.Request.Envelope.Prompt)) {
		t.Fatal("ordinary formatter drift", err)
	}
	large, err := json.Marshal(struct{ Content string }{string(bytes.Repeat([]byte("x"), 2<<20))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = dr.FormatMixedFolderRequest(e.Unit, large, 0, 1<<20); err == nil {
		t.Fatal("explicit caller bound ignored")
	}
	if _, err = dr.FormatMixedFolderRequestUnbounded(e.Unit, large); err != nil {
		t.Fatal("common byte quota", err)
	}
	if _, err = dr.FormatMixedFolderRequestUnbounded(e.Unit, []byte(`{`)); err == nil {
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
		"missing_source":    func(s *snapshot) { s.Batch.Source = nil },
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
