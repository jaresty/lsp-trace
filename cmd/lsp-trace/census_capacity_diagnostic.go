//go:build darwin || linux

package main

import (
	"encoding/json"
	"errors"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/censusresult"
	is "lsp-trace/internal/inventorysuccessor"
)

func writeCensusCapacityFailure(w io.Writer, err error) bool {
	var refusal *ai.CapacityRefusal
	if !errors.As(err, &refusal) {
		return false
	}
	d := censusresult.CapacityDiagnostic{SchemaVersion: censusresult.CapacityDiagnosticSchemaVersion, Operation: "start", Reason: refusal.Reason, Action: "STOP"}
	if m := refusal.Metrics; m != nil {
		d.Metrics = &censusresult.CapacityDiagnosticMetrics{Unit: m.Unit, Spent: m.Spent, Protected: m.Protected, Limit: m.Limit, Available: m.Available, Deficit: m.Deficit}
	}
	raw, e := censusresult.MarshalCapacityDiagnostic(d)
	if e != nil {
		return false
	} // existing generic failure remains fail-closed
	_, _ = w.Write(raw)
	return true
}

// A pre-claim range refusal is not a legacy Start quote: it can follow paid
// ranges and its explicit cumulative ceiling can exceed the per-step limit.
func writeRangeCapacityFailure(w io.Writer, run string, ordinal int, err error, progress is.ConfirmedRangeProgress) bool {
	var refusal *ai.CapacityRefusal
	if !errors.As(err, &refusal) || refusal.Metrics == nil {
		return false
	}
	_ = json.NewEncoder(w).Encode(struct {
		Schema, Operation, RunID, Reason, Status, Action string
		ConfirmedProgress                                is.ConfirmedRangeProgress
		Ordinal                                          int
		Metrics                                          *ai.CapacityMetrics
	}{"lsp-trace.range-capture-refusal.v1", "range_capture", run, refusal.Reason, "NOT_CLAIMED", "STOP", progress, ordinal, refusal.Metrics})
	return true
}
