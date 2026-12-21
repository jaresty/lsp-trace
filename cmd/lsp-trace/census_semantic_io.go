//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/strictjson"
)

type censusSemanticStore interface {
	Task(context.Context, string, string) (ai.DurableTask, error)
	Read(context.Context, string, string, string, int, int) (sc.DurableDescribePageV1, error)
	Submit(context.Context, string, string, string, []byte) (ai.DurableTask, error)
}

// A packet is emitted only after every page has been checked. A failed read is
// never retried, and no partial JSON is exposed as a complete evidence packet.
func censusSemanticPacket(ctx context.Context, s censusSemanticStore, run, id string) (json.RawMessage, error) {
	if id == "" {
		return nil, ai.ErrDurableInventory
	}
	t, e := s.Task(ctx, run, id)
	if e != nil {
		return nil, e
	}
	if t.RunID != run || t.TaskID != id || t.Status != "PENDING" {
		return nil, ai.ErrDurableInventory
	}
	total := -1
	for _, a := range t.Artifacts {
		if a.ID == "input" {
			total = a.Bytes
			break
		}
	}
	if total <= 0 {
		return nil, ai.ErrDurableInventory
	}
	var raw []byte
	for len(raw) < total {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		p, e := s.Read(ctx, run, id, "input", len(raw), 32768)
		if e != nil {
			return nil, e
		}
		if p.RunID != run || p.TaskID != id || p.ArtifactID != "input" || p.Offset != len(raw) || p.Total != total || len(p.Data) == 0 || len(p.Data) > 32768 || len(p.Data) > total-len(raw) {
			return nil, ai.ErrDurableInventory
		}
		raw = append(raw, p.Data...)
	}
	if t.InputSHA256 != "" {
		sum := sha256.Sum256(raw)
		if strings.TrimPrefix(t.InputSHA256, "sha256:") != hex.EncodeToString(sum[:]) {
			return nil, ai.ErrDurableInventory
		}
	}
	if !json.Valid(raw) {
		return nil, ai.ErrDurableInventory
	}
	// Reads retain their own accounting and task checks. Observe once more after
	// assembly so a transition during the final read cannot be silently treated
	// as a still-current packet. This is an observation, not a delivery lease.
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	final, e := s.Task(ctx, run, id)
	if e != nil {
		return nil, e
	}
	if final.RunID != run || final.TaskID != id || final.Status != "PENDING" || final.Phase != t.Phase || final.InputSHA256 != t.InputSHA256 {
		return nil, ai.ErrDurableInventory
	}
	finalTotal := -1
	for _, a := range final.Artifacts {
		if a.ID == "input" {
			finalTotal = a.Bytes
			break
		}
	}
	if finalTotal != total {
		return nil, ai.ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	return json.RawMessage(raw), nil
}

// Only caller-authored semantics are wrapped. Mechanical identity and role come
// from the exact task; Submit remains the sole claim/CAS owner.
func censusSemanticAnswer(ctx context.Context, s censusSemanticStore, run, id string, read func() ([]byte, error)) (ai.DurableTask, error) {
	bad := func(e error) (ai.DurableTask, error) { return ai.DurableTask{}, e }
	if id == "" {
		return bad(ai.ErrDurableInventory)
	}
	t, e := s.Task(ctx, run, id)
	if e != nil {
		return bad(e)
	}
	if t.RunID != run || t.TaskID != id || t.Status != "PENDING" {
		return bad(ai.ErrDurableInventory)
	}
	if t.Phase != "Describe" && t.Phase != "DescriptionReview" && t.Phase != "GroupDecision" && t.Phase != "Reviewer" {
		return bad(errors.New("task does not accept semantic answers"))
	}
	if t.Phase == "Describe" && t.DescriptionReview != "" {
		return bad(errors.New("exact-candidate authoring requires record-answer with Binding and original Answer"))
	}
	raw, e := read()
	if e != nil {
		return bad(e)
	}
	if t.Phase == "Describe" {
		_, canonical, e := describerequest.ParseSemanticResponseV2(raw)
		if e != nil {
			return bad(e)
		}
		raw = dw.EncodeAdapterResultV2(string(canonical))
		if t.Contract.RouteHeader != "" {
			raw = append([]byte(t.Contract.RouteHeader+"\n"), raw...)
		}
	}
	if e := ctx.Err(); e != nil {
		return bad(e)
	}
	return s.Submit(ctx, run, id, t.Role, raw)
}

type censusRecordStore interface {
	SubmitRecord(context.Context, string, ai.RecordBinding, []byte) (ai.DurableTask, error)
}

type censusRecordResponse struct {
	Binding ai.RecordBinding
	Task    ai.DurableTask
}

// The worker echoes identity supplied by record-packet. Only caller-authored
// semantics are adapted; the store owns binding validation and the single CAS.
func censusRecordAnswer(ctx context.Context, s censusRecordStore, run, task string, raw []byte) (censusRecordResponse, error) {
	var input struct {
		Binding ai.RecordBinding
		Answer  json.RawMessage
	}
	var out censusRecordResponse
	if ctx == nil || task == "" {
		return out, ai.ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return out, e
	}
	if owner, ok := s.(interface {
		Task(context.Context, string, string) (ai.DurableTask, error)
	}); ok {
		current, err := owner.Task(ctx, run, task)
		if err != nil {
			return out, err
		}
		if current.DescriptionReview != "" {
			if err = strictjson.RejectDuplicates(raw); err != nil {
				return out, err
			}
			var fields map[string]json.RawMessage
			if json.Unmarshal(raw, &fields) != nil || len(fields) != 2 || len(fields["Binding"]) == 0 || len(fields["Answer"]) == 0 || bytes.Equal(bytes.TrimSpace(fields["Answer"]), []byte("null")) {
				return out, ai.ErrDurableInventory
			}
			var binding map[string]json.RawMessage
			if json.Unmarshal(fields["Binding"], &binding) != nil || len(binding) != 6 {
				return out, ai.ErrDurableInventory
			}
			for _, key := range []string{"Version", "RunID", "Index", "LeadID", "SHA256", "Bytes"} {
				if len(binding[key]) == 0 || bytes.Equal(bytes.TrimSpace(binding[key]), []byte("null")) {
					return out, ai.ErrDurableInventory
				}
			}
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(&input); e != nil {
		return out, e
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return out, ai.ErrDurableInventory
	}
	if input.Binding.RunID != run {
		return out, ai.ErrDurableInventory
	}
	if native, ok := s.(interface {
		SubmitRecordSemantic(context.Context, string, ai.RecordBinding, []byte) (ai.DurableTask, error)
	}); ok {
		next, err := native.SubmitRecordSemantic(ctx, task, input.Binding, input.Answer)
		if err != nil {
			return out, err
		}
		return censusRecordResponse{Binding: input.Binding, Task: next}, nil
	}
	_, canonical, e := describerequest.ParseSemanticResponseV2(input.Answer)
	if e != nil {
		return out, e
	}
	next, e := s.SubmitRecord(ctx, task, input.Binding, dw.EncodeAdapterResultV2(string(canonical)))
	if e != nil {
		return out, e
	}
	return censusRecordResponse{Binding: input.Binding, Task: next}, nil
}

func censusAdvertiseSemanticIO(t ai.DurableTask) ai.DurableTask {
	if t.ReviewerRecovery != nil {
		return censusRecoveryFence(t)
	}
	// Re-decoration must not retain an ineligible readable Describe operation.
	delete(t.Contract.Operations, "packet_view")
	if t.Status != "PENDING" {
		return t
	}
	for _, p := range []struct{ from, to string }{{"read", "packet"}, {"submit", "answer"}} {
		a := t.Contract.Operations[p.from]
		if len(a) < 6 {
			continue
		}
		b := append([]string(nil), a[:6]...)
		b[3] = p.to
		for i := 6; i < len(a); i++ {
			if strings.HasPrefix(a[i], "--") {
				b = append(b, a[i:]...)
				break
			}
		}
		t.Contract.Operations[p.to] = b
		if p.to == "packet" && t.InputSHA256 != "" && (t.Phase == "GroupDecision" || t.Phase == "Reviewer") {
			view := append([]string(nil), b[:6]...)
			view[3] = "aggregate-view"
			view = append(view, t.InputSHA256, "-", "0")
			view = append(view, b[6:]...)
			t.Contract.Operations["aggregate_view"] = view
		}
		if p.to == "packet" && t.Phase == "Describe" {
			pin := t.InputSHA256
			if pin == "" {
				pin = "-"
			}
			view := append([]string(nil), b[:6]...)
			view[3] = "packet-view"
			view = append(view, pin, "-", "0", "text")
			view = append(view, b[6:]...)
			t.Contract.Operations["packet_view"] = view
		}
	}
	return t
}
