//go:build (darwin || linux) && lsp_trace_retained_stage

package inventorysuccessor

import (
	"errors"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestRetainedSymbolQualificationFallback(t *testing.T) {
	type carrier = privateDiscoveryOperationResponseFailureV2
	base := carrier{known: true, diagnostic: sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoveryConsume}, responses: sessionruntime.PrivateDiscoveryResponseFacts{Available: true, Count: 1}}
	r := &base.responses.Records[0]
	r.Ordinal = 1
	r.Sent = true
	r.Correlation.Method = sessionruntime.PrivateMethodDocumentSymbol
	r.Classification.Observed = true
	r.Classification.Status = sessionruntime.PrivateClassificationFailure
	if retainedSymbolBoundary(&base) != RetainedSymbolNoSelection {
		t.Fatal("missing positive control")
	}
	for _, tc := range []struct {
		name   string
		change func(*carrier)
	}{
		{"unknown-refusal", func(c *carrier) { c.known = false }}, {"absent", func(c *carrier) { c.responses.Available = false }}, {"truncated", func(c *carrier) { c.responses.Truncated = true }}, {"ambiguous", func(c *carrier) {
			c.responses.Count = 2
			c.responses.Records[1] = c.responses.Records[0]
			c.responses.Records[1].Ordinal = 2
		}}, {"invalid", func(c *carrier) { c.responses.Records[0].Ordinal = 7 }}, {"unsent", func(c *carrier) { c.responses.Records[0].Sent = false }}, {"other-method", func(c *carrier) {
			c.responses.Records[0].Correlation.Method = sessionruntime.PrivateMethodPrepareCallHierarchy
		}}, {"not-failed", func(c *carrier) {
			c.responses.Records[0].Classification.Status = sessionruntime.PrivateClassificationSuccess
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			tc.change(&c)
			if retainedSymbolBoundary(&c) != RetainedBatchQueries {
				t.Fatal("unexpected refinement")
			}
		})
	}
	if retainedSymbolBoundary(errors.Join(&base, &base)) != RetainedBatchQueries {
		t.Fatal("joined carrier admitted")
	}
}
