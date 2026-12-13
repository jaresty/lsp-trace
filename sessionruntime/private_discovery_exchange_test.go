package sessionruntime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"testing"
	"time"
)

func TestFirstRejectedFolderExchange(t *testing.T) {
	loc := acquisition.Locator{URI: "file:///fixture", Symbol: "test"}
	q, err := (acquisition.Request{Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "test", SessionID: "test", Generation: 1, PositionEncoding: "utf-8"}, Root: acquisition.Target{ID: "root", Locator: loc}, RequiredTargets: []acquisition.Target{{ID: "other", Locator: loc}}, Limits: acquisition.Limits{MaxNodes: 2, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1, MaxMessages: 1}}).WithFolderGroupsPrivate(1)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "PrivateWireCanary"
	for _, tc := range []struct {
		method, outcome, reason, check string
		present                        bool
	}{
		{"textDocument/references", "FAILED", secret, "exchange_outcome", true},
		{"callHierarchy/outgoingCalls", "CAPTURE_INCOMPLETE", "EVIDENCE_BYTES", "exchange_evidence_bytes", true},
		{secret, "CAPTURE_FAILED", secret, "exchange_outcome", false},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			r := acquisition.Result{Request: q, Requests: []acquisition.RequestRecord{{Outcome: "SUCCESS"}, {Method: tc.method, Outcome: tc.outcome, Reason: tc.reason, ID: secret}, {Method: "textDocument/definition", Outcome: "BUDGET_BLOCKED"}}}
			check, e := r.FolderDeliveryCheckPrivate()
			if e == nil || check != tc.check {
				t.Fatal(check, e)
			}
			w := privateDiscoveryWindow{firstMixedCheck: check}
			refusal := w.refusalErrorFrom(fmt.Errorf("wrapped: %w", e), PrivateDiscoveryConsume, false)
			d, ok := PrivateDiscoveryRefusalFromError(refusal)
			b, err := json.Marshal(d)
			if !ok || err != nil || bytes.Contains(b, []byte(secret)) || d.ConsumeCheck != check || bytes.Contains(b, []byte(`"consume_exchange"`)) != tc.present {
				t.Fatal(string(b), err)
			}
			if tc.present && (d.ConsumeExchange.Method != tc.method || d.ConsumeExchange.Outcome != tc.outcome) {
				t.Fatal(d.ConsumeExchange)
			}
			prior := privateDiscoveryWindow{firstMixedCheck: check}
			prior.recordRefusalLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryRead})
			p, ok := PrivateDiscoveryRefusalFromError(prior.refusalErrorFrom(e, PrivateDiscoveryConsume, false))
			if !ok || p.Stage != PrivateDiscoveryRead || p.ConsumeExchange.Method != "" {
				t.Fatal(p)
			}
		})
	}
	d := PrivateDiscoveryRefusal{Stage: PrivateDiscoveryConsume, ConsumeCheck: "exchange_outcome", ConsumeExchange: acquisition.FolderExchangePrivate{Method: "textDocument/definition", Outcome: secret}}
	if _, e := json.Marshal(d); e == nil {
		t.Fatal("serialized unknown outcome")
	}
}
