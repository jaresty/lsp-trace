package sessionruntime

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/discoveryfailure"
	"lsp-trace/internal/managedprocess"
)

type cleanupDeadlineSample struct {
	Available   bool  `json:"available"`
	RemainingNS int64 `json:"remaining_ns"`
}

type cleanupTiming struct {
	AcquisitionReturn cleanupDeadlineSample `json:"acquisition_return"`
	ShutdownEntry     cleanupDeadlineSample `json:"shutdown_entry"`
	ShutdownExit      cleanupDeadlineSample `json:"shutdown_exit"`
}

func sampleCleanupDeadline(deadline time.Time) cleanupDeadlineSample {
	if deadline.IsZero() {
		return cleanupDeadlineSample{}
	}
	return cleanupDeadlineSample{true, time.Until(deadline).Nanoseconds()}
}

func (t *cleanupTiming) shutdown(ctx context.Context, shutdown func(context.Context) error) error {
	deadline, _ := ctx.Deadline()
	t.ShutdownEntry = sampleCleanupDeadline(deadline)
	err := shutdown(ctx)
	t.ShutdownExit = sampleCleanupDeadline(deadline)
	return err
}

// IndexedShutdownDiagnostic describes local operations only, not peer EOF.
type IndexedShutdownDiagnostic struct {
	ShutdownRead    ShutdownReadPrivateV2 `json:"shutdown_read,omitempty"`
	ExitWrite       CleanupStepPrivateV2  `json:"exit_write,omitempty"`
	EarlyStdinClose CleanupStepPrivateV2  `json:"early_stdin_close,omitempty"`
}

const notAttempted = "NOT_ATTEMPTED"

func (s IndexedShutdownDiagnostic) valid() bool {
	switch s.ShutdownRead {
	case ShutdownMatchedPrivateV2:
		switch s.ExitWrite {
		case CleanupFailedPrivateV2:
			return s.EarlyStdinClose == notAttempted
		case CleanupSucceededPrivateV2:
			return s.EarlyStdinClose == CleanupSucceededPrivateV2 || s.EarlyStdinClose == CleanupFailedPrivateV2 || s.EarlyStdinClose == notAttempted
		}
	case notAttempted, ShutdownTimeoutPrivateV2, ShutdownCancelledPrivateV2, ShutdownUnexpectedPrivateV2, ShutdownReadFailedPrivateV2, ShutdownCountLimitPrivateV2, ShutdownByteLimitPrivateV2:
		return s.ExitWrite == notAttempted && s.EarlyStdinClose == notAttempted
	}
	return false
}

type PrivateCleanupDiagnostic struct {
	ShutdownDeadlineBytes *uint64 `json:"shutdown_read_bytes_at_deadline,omitempty"`
	IndexedShutdownDiagnostic
	PreparedDirectTrigger       string                              `json:"prepared_direct_trigger,omitempty"`
	PrivateStderrCloseInitiated bool                                `json:"private_stderr_close_initiated,omitempty"`
	StderrDeliveryCause         string                              `json:"stderr_delivery_cause,omitempty"`
	ChildCondition              string                              `json:"child_condition,omitempty"`
	Timing                      cleanupTiming                       `json:"timing,omitzero"`
	FirstFailed                 string                              `json:"first_failed"`
	Helper                      managedprocess.DarwinHelperEvidence `json:"latest_helper,omitzero"`
}

func privateCleanupPrefix(shutdown func(context.Context) error, ctx context.Context, workers func() int) string {
	switch {
	case shutdown(ctx) != nil:
		return "manager_shutdown"
	case ctx.Err() != nil:
		return "context"
	case workers() != 0:
		return "workers"
	}
	return ""
}

// PrivateDiscoveryRefusal is a bounded value, not authority or a retry permit.
// AmountsAvailable distinguishes an observed zero balance from unknown amounts.
type PrivateDiscoveryRefusal struct {
	Delivery          censusDelivery                    `json:"document_delivery,omitzero"`
	ConsumeExchange   acquisition.FolderExchangePrivate `json:"consume_exchange,omitzero"`
	ConsumeCheck      string                            `json:"consume_check,omitempty"`
	Acquisition       acquisitionDiagnostic             `json:"acquisition,omitzero"`
	CleanupDiagnostic PrivateCleanupDiagnostic          `json:"cleanup_diagnostic,omitzero"`
	RetainedSpend     PrivateDiscoveryRetainedSpend     `json:"retained_spend,omitzero"`
	Site              PrivateDiscoverySite              `json:"site,omitempty"`
	Stage             PrivateDiscoveryRefusalStage      `json:"stage"`
	Currency          PrivateDiscoveryCurrency          `json:"currency"`
	Requested         uint64                            `json:"requested"`
	Remaining         uint64                            `json:"remaining"`
	AmountsAvailable  bool                              `json:"amounts_available"`
	CleanupUncertain  bool                              `json:"cleanup_uncertain"`
}

// PrivateDiscoveryRetainedSpend is a value snapshot of window deductions, not
// observed heap use. Initial includes any independently funded backend pool.
// A zero value denotes absent accounting in a legacy diagnostic.
type PrivateDiscoveryRetainedSpend struct {
	Slice              PrivateDiscoverySliceSpend `json:"slice,omitzero"`
	Initial            uint64                     `json:"initial"`
	Remaining          uint64                     `json:"remaining"`
	SlicePreDispatch   uint64                     `json:"slice_pre_dispatch"`
	Frame              uint64                     `json:"frame"`
	SelectedResultCopy uint64                     `json:"selected_result_copy"`
	SemanticDecode     uint64                     `json:"semantic_decode"`
	Other              uint64                     `json:"other"`
}

func (s PrivateDiscoveryRetainedSpend) valid() bool {
	left := s.Initial
	for _, n := range [...]uint64{s.SlicePreDispatch, s.Frame, s.SelectedResultCopy, s.SemanticDecode, s.Other} {
		if n > left {
			return false
		}
		left -= n
	}
	return left == s.Remaining && s.Slice.valid(s.SlicePreDispatch)
}

type PrivateDiscoveryRefusalStage uint8
type PrivateDiscoveryCurrency uint8

// PrivateDiscoverySite names only audited retained-byte reservation sites.
type PrivateDiscoverySite uint8

const (
	privateDiscoveryNoSite PrivateDiscoverySite = iota
	PrivateDiscoverySlicePreDispatch
	PrivateDiscoverySemanticDecode
	// Internal charge attribution only; never emitted as a refusal site.
	privateDiscoverySelectedCopy
)

func (s PrivateDiscoverySite) MarshalJSON() ([]byte, error) {
	switch s {
	case PrivateDiscoverySlicePreDispatch:
		return []byte(`"slice_pre_dispatch"`), nil
	case PrivateDiscoverySemanticDecode:
		return []byte(`"semantic_decode"`), nil
	}
	return nil, errors.New("invalid private discovery site")
}

func (s *PrivateDiscoverySite) UnmarshalJSON(raw []byte) error {
	var label string
	if err := json.Unmarshal(raw, &label); err != nil {
		return errors.New("invalid private discovery site")
	}
	switch label {
	case "slice_pre_dispatch":
		*s = PrivateDiscoverySlicePreDispatch
	case "semantic_decode":
		*s = PrivateDiscoverySemanticDecode
	default:
		return errors.New("invalid private discovery site")
	}
	return nil
}

const (
	PrivateDiscoveryAccounting PrivateDiscoveryRefusalStage = iota + 1
	PrivateDiscoverySource
	PrivateDiscoveryFrame
	PrivateDiscoveryBackend
	PrivateDiscoveryWrite
	PrivateDiscoveryRead
	PrivateDiscoveryAllSupplied
	PrivateDiscoveryConsume
	PrivateDiscoveryCleanup
	PrivateDiscoveryUnknownStage
)
const (
	PrivateDiscoveryUnknownCurrency PrivateDiscoveryCurrency = iota
	PrivateDiscoverySourceBytes
	PrivateDiscoveryRequestBytes
	PrivateDiscoveryResponseBytes
	PrivateDiscoveryWireBytes
	PrivateDiscoveryRetainedBytes
	PrivateDiscoveryWork
	PrivateDiscoveryMessages
	PrivateDiscoveryRequests
)

func (s PrivateDiscoveryRefusalStage) label() string {
	switch s {
	case PrivateDiscoveryAccounting:
		return "accounting"
	case PrivateDiscoverySource:
		return "source_quote"
	case PrivateDiscoveryFrame:
		return "frame_preflight"
	case PrivateDiscoveryBackend:
		return "backend_preflight"
	case PrivateDiscoveryWrite:
		return "write_reservation"
	case PrivateDiscoveryRead:
		return "read_reservation"
	case PrivateDiscoveryAllSupplied:
		return "all_supplied"
	case PrivateDiscoveryConsume:
		return "consume"
	case PrivateDiscoveryCleanup:
		return "cleanup"
	case PrivateDiscoveryUnknownStage:
		return "unknown"
	}
	return ""
}
func (c PrivateDiscoveryCurrency) label() string {
	switch c {
	case PrivateDiscoveryUnknownCurrency:
		return "unknown"
	case PrivateDiscoverySourceBytes:
		return "source_bytes"
	case PrivateDiscoveryRequestBytes:
		return "request_bytes"
	case PrivateDiscoveryResponseBytes:
		return "response_bytes"
	case PrivateDiscoveryWireBytes:
		return "wire_bytes"
	case PrivateDiscoveryRetainedBytes:
		return "retained_bytes"
	case PrivateDiscoveryWork:
		return "work"
	case PrivateDiscoveryMessages:
		return "messages"
	case PrivateDiscoveryRequests:
		return "requests"
	}
	return ""
}
func (s PrivateDiscoveryRefusalStage) MarshalJSON() ([]byte, error) {
	if s.label() == "" {
		return nil, errors.New("invalid private discovery diagnostic")
	}
	return json.Marshal(s.label())
}
func (c PrivateDiscoveryCurrency) MarshalJSON() ([]byte, error) {
	if c.label() == "" {
		return nil, errors.New("invalid private discovery diagnostic")
	}
	return json.Marshal(c.label())
}
func (s *PrivateDiscoveryRefusalStage) UnmarshalJSON(raw []byte) error {
	var label string
	if json.Unmarshal(raw, &label) != nil {
		return errors.New("invalid private discovery diagnostic")
	}
	for value := PrivateDiscoveryAccounting; value <= PrivateDiscoveryUnknownStage; value++ {
		if value.label() == label {
			*s = value
			return nil
		}
	}
	return errors.New("invalid private discovery diagnostic")
}
func (c *PrivateDiscoveryCurrency) UnmarshalJSON(raw []byte) error {
	var label string
	if json.Unmarshal(raw, &label) != nil {
		return errors.New("invalid private discovery diagnostic")
	}
	for value := PrivateDiscoveryUnknownCurrency; value <= PrivateDiscoveryRequests; value++ {
		if value.label() == label {
			*c = value
			return nil
		}
	}
	return errors.New("invalid private discovery diagnostic")
}
func (d PrivateDiscoveryRefusal) Valid() bool {
	a := d.Acquisition
	if a.SelectedCheck != "" && (a.FolderStop != FolderSelectedAcquisitionFailed || !a.SelectedCheck.valid()) {
		return false
	}
	if a.FolderStop != "" && (a.Outcome != "failed" || !a.FolderStop.valid()) {
		return false
	}
	if a.PrepareReason != "" && (a.PrepareReason != "MULTIPLE" || a.Outcome != "failed" || a.Stage != 0 || a.FirstRPCFailure.Operation != "") {
		return false
	}
	p := a.Partition
	if p != (frozenPartitionDiagnostic{}) && (a.Outcome != "failed" || p.AcquisitionNS < 0 || p.CleanupNS < 0 || p.FailedRPCNS < 0 || p.SinceSliceNS < 0 || p.LastSliceMember < 0 || p.LastSliceMember > 16 || (p.LastSliceMember == 0) != (p.LastSliceMethod == "") || p.LastSliceMethod != "" && !knownAcquisitionOperation(p.LastSliceMethod)) {
		return false
	}
	switch a.Outcome {
	case "", "succeeded":
		if a.Stage != 0 || a.Cause != "" || a.FirstRPCFailure != (acquisitionRPCFailure{}) {
			return false
		}
	case "failed":
		if site := a.FirstRPCFailure.Site; site != nil && (a.FirstRPCFailure.Operation != "textDocument/prepareCallHierarchy" || a.FirstRPCFailure.Cause != discoveryfailure.RPCServer || !site.valid()) {
			return false
		}
		if a.Stage > PrivateDiscoveryUnknownStage || !a.Cause.Valid() || a.FirstRPCFailure != (acquisitionRPCFailure{}) && (!knownAcquisitionOperation(a.FirstRPCFailure.Operation) || !a.FirstRPCFailure.Cause.Valid()) {
			return false
		}
	default:
		return false
	}
	c := d.CleanupDiagnostic
	if c.ShutdownDeadlineBytes != nil && c.ShutdownRead != ShutdownTimeoutPrivateV2 {
		return false
	}
	switch c.FirstFailed {
	case "":
		if c != (PrivateCleanupDiagnostic{}) {
			return false
		}
	case "manager_shutdown", "context", "workers", "child", "indexed_stop":
		if !d.CleanupUncertain {
			return false
		}
	default:
		return false
	}
	if s := c.IndexedShutdownDiagnostic; s != (IndexedShutdownDiagnostic{}) {
		childRefusal := c.FirstFailed == "child" && c.ChildCondition != ""
		unretired := c.FirstFailed == "indexed_stop" && c.ChildCondition == "session_unretired"
		if (!childRefusal && !unretired) || !s.valid() {
			return false
		}
	}
	switch c.PreparedDirectTrigger {
	case "":
		if c.PrivateStderrCloseInitiated {
			return false
		}
	case "grace_timer", "context_done":
		if !c.PrivateStderrCloseInitiated || c.StderrDeliveryCause == "" {
			return false
		}
	default:
		return false
	}
	switch c.StderrDeliveryCause {
	case "": // Legacy diagnostic.
	case "reader_admission_denied", "reader_closed", "unknown":
		if c.ChildCondition != "stderr_delivery_error" {
			return false
		}
	default:
		return false
	}
	switch c.ChildCondition {
	case "":
	case "unavailable":
		if c.FirstFailed != "child" && c.FirstFailed != "indexed_stop" {
			return false
		}
	case "session_unretired":
		if c.FirstFailed != "indexed_stop" {
			return false
		}
	case "reap_incomplete", "resources_not_closed", "stderr_delivery_error", "reap_error", "resource_error", "death_unconfirmed", "direct_census_mismatch", "observed_survivor":
		if c.FirstFailed != "child" {
			return false
		}
	default:
		return false
	}
	switch c.Helper.Disposition {
	case "":
		if c.Helper != (managedprocess.DarwinHelperEvidence{}) {
			return false
		}
	case "not_entered_at_snapshot":
		if c.Helper.DeadlineAvailable || c.Helper.RemainingNS != 0 {
			return false
		}
	case "admitted", "started", "admission_refused", "deadline_refused", "pipe_failed", "start_failed", "inspection_failed", "empty", "nonempty":
	default:
		return false
	}
	if !c.Helper.DeadlineAvailable && c.Helper.RemainingNS != 0 {
		return false
	}
	if !d.RetainedSpend.valid() || (d.RetainedSpend.Initial != 0 && d.Currency == PrivateDiscoveryRetainedBytes && d.RetainedSpend.Remaining != d.Remaining) {
		return false
	}
	if d.Site != privateDiscoveryNoSite && ((d.Site != PrivateDiscoverySlicePreDispatch && d.Site != PrivateDiscoverySemanticDecode) || d.Currency != PrivateDiscoveryRetainedBytes || d.Stage != PrivateDiscoveryAccounting) {
		return false
	}
	if d.ConsumeExchange != (acquisition.FolderExchangePrivate{}) && (!d.ConsumeExchange.Valid() || (d.ConsumeCheck != "exchange_outcome" && d.ConsumeCheck != "exchange_evidence_bytes")) {
		return false
	}
	if d.Delivery != (censusDelivery{}) && (d.ConsumeCheck != "document_delivery_validation" || !d.Delivery.valid()) {
		return false
	}
	switch d.ConsumeCheck {
	case "":
	case "target_not_admitted", "target_selection", "target_evidence_bytes", "exchange_outcome", "exchange_evidence_bytes", "mixed_request_validation", "mixed_acquisition", "document_delivery_validation", "document_manifest_seal", "mixed_transfer_state":
		if d.Stage != PrivateDiscoveryConsume {
			return false
		}
	default:
		return false
	}
	if d.Stage < PrivateDiscoveryAccounting || d.Stage > PrivateDiscoveryUnknownStage {
		return false
	}
	if !d.AmountsAvailable {
		return d.Currency == PrivateDiscoveryUnknownCurrency && d.Requested == 0 && d.Remaining == 0
	}
	return d.Currency >= PrivateDiscoverySourceBytes && d.Currency <= PrivateDiscoveryRequests && d.Requested > d.Remaining && d.Stage <= PrivateDiscoveryRead
}

// Validate the complete value even outside the connected census DTO. The alias
// avoids recursively calling this method; enum marshalers still enforce labels.
func (d PrivateDiscoveryRefusal) MarshalJSON() ([]byte, error) {
	if !d.Valid() {
		return nil, errors.New("invalid private discovery diagnostic")
	}
	type value PrivateDiscoveryRefusal
	return json.Marshal(value(d))
}

// Acquisition describes only the consume boundary, not publication or cleanup.
// Stage is populated from this window's first refusal, never a later Stop error.
type acquisitionDiagnostic struct {
	SelectedCheck   FolderSelectedCheck          `json:"selected_check,omitempty"`
	FolderStop      FolderStopCondition          `json:"folder_stop,omitempty"`
	PrepareReason   string                       `json:"prepare_reason,omitempty"`
	Partition       frozenPartitionDiagnostic    `json:"frozen_partition,omitzero"`
	Outcome         string                       `json:"outcome,omitempty"`
	Stage           PrivateDiscoveryRefusalStage `json:"stage,omitempty"`
	FirstRPCFailure acquisitionRPCFailure        `json:"first_rpc_failure,omitzero"`
	Cause           discoveryfailure.Cause       `json:"cause,omitempty"`
}

// Timings use monotonic samples; the RPC interval is observed at failure,
// not a claim that the peer still owns a request after cancellation.
type frozenPartitionDiagnostic struct {
	AcquisitionNS   int64  `json:"runtime_acquisition_ns"`
	CleanupNS       int64  `json:"checked_cleanup_ns"`
	FailedRPCNS     int64  `json:"failed_round_trip_ns"`
	LastSliceMethod string `json:"last_retained_slice_method,omitempty"`
	LastSliceMember int    `json:"last_retained_slice_member_one_based,omitempty"`
	SinceSliceNS    int64  `json:"since_last_retained_slice_ns,omitempty"`
}

type failedSite struct {
	Member    int                                 `json:"member_one_based"`
	Line      int                                 `json:"line"`
	Character int                                 `json:"character"`
	Code      int                                 `json:"code,omitempty"`
	Category  discoveryfailure.ServerCodeCategory `json:"category"`
}

func (s failedSite) valid() bool {
	return s.Member >= 1 && s.Member <= 16 && s.Line >= 0 && s.Line <= 0x7fffffff && s.Character >= 0 && s.Character <= 0x7fffffff && s.Category == discoveryfailure.ClassifyServerCode(s.Code) && (s.Category != discoveryfailure.ServerCodeOther || s.Code == 0)
}

type acquisitionRPCFailure struct {
	Site      *failedSite            `json:"site,omitempty"`
	Operation string                 `json:"operation"`
	Cause     discoveryfailure.Cause `json:"cause,omitempty"`
}

// Record the first observed failed RPC, not arbitrary request or error text.
func (w *privateDiscoveryWindow) observeRPCFailure(method string, cause discoveryfailure.Cause, sites ...*failedSite) {
	if !w.indexedOrdinaryAckWait || !w.preparedDirect || !knownAcquisitionOperation(method) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.acquisition.Outcome == "" && w.acquisition.FirstRPCFailure.Operation == "" && !w.refusal.Valid() {
		w.acquisition.FirstRPCFailure = acquisitionRPCFailure{Operation: method, Cause: cause}
		if len(sites) == 1 {
			w.acquisition.FirstRPCFailure.Site = sites[0]
		}
	}
}

func knownAcquisitionOperation(method string) bool {
	switch method {
	case "textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		return true
	}
	return false
}

// ErrFolderPrepareMultiple denotes incomplete enumeration with a rejected multiple-item prepare.
var ErrFolderPrepareMultiple = errors.New("folder discovery incomplete: multiple prepare items")

func (w *privateDiscoveryWindow) snapshotConsume(err error) {
	cause := discoveryfailure.FromError(err)
	w.mu.Lock()
	defer w.mu.Unlock()
	d := acquisitionDiagnostic{Outcome: "succeeded"}
	if err != nil || w.failed || w.ownedCallFailed || w.refusal.Valid() {
		d = acquisitionDiagnostic{Outcome: "failed", Cause: cause, Stage: w.refusal.Stage}
		if errors.Is(err, ErrFolderPrepareMultiple) && !w.refusal.Valid() && w.firstMixedCheck == "" && w.acquisition.FirstRPCFailure.Operation == "" {
			d.PrepareReason = "MULTIPLE"
		}
		var stop folderStopError
		if errors.As(err, &stop) {
			d.FolderStop = stop.condition
			var inner folderSelectedError
			if stop.condition == FolderSelectedAcquisitionFailed && errors.As(stop.err, &inner) {
				d.SelectedCheck = inner.check
			}
		}
		d.FirstRPCFailure = w.acquisition.FirstRPCFailure
		d.Partition = w.acquisition.Partition
		if !w.lastSliceAt.IsZero() {
			d.Partition.SinceSliceNS = time.Since(w.lastSliceAt).Nanoseconds()
		}
	}
	w.acquisition = d
}

type privateDiscoveryRefusalError struct{ diagnostic PrivateDiscoveryRefusal }

func (e privateDiscoveryRefusalError) Error() string { return "private discovery enclosure refused" }
func (e privateDiscoveryRefusalError) Unwrap() error { return ErrPrivateDiscovery }

// PrivateDiscoveryRefusalFromError returns a copy; it exposes no mutable recorder.
func PrivateDiscoveryRefusalFromError(err error) (PrivateDiscoveryRefusal, bool) {
	var e privateDiscoveryRefusalError
	if errors.As(err, &e) && e.diagnostic.Valid() {
		return e.diagnostic, true
	}
	return PrivateDiscoveryRefusal{}, false
}
func (w *privateDiscoveryWindow) refusalError(fallback PrivateDiscoveryRefusalStage, cleanupUncertain bool) error {
	return w.refusalErrorFrom(nil, fallback, cleanupUncertain)
}
func (w *privateDiscoveryWindow) refusalErrorFrom(err error, fallback PrivateDiscoveryRefusalStage, cleanupUncertain bool) error {
	prior, priorKnown := PrivateDiscoveryRefusalFromError(err)
	candidate := prior
	if !priorKnown {
		candidate = PrivateDiscoveryRefusal{Stage: fallback}
	}
	w.mu.Lock()
	if !priorKnown && !w.refusal.Valid() && fallback == PrivateDiscoveryConsume {
		candidate.ConsumeCheck = w.firstMixedCheck
		if candidate.ConsumeCheck == "document_delivery_validation" {
			candidate.Delivery = w.firstDelivery
		}
		if candidate.ConsumeCheck == "exchange_outcome" || candidate.ConsumeCheck == "exchange_evidence_bytes" {
			candidate.ConsumeExchange, _ = acquisition.RejectedFolderExchangePrivate(err)
		}
	}
	// Every generated refusal, including finalization's non-budget fallback,
	// is recorded before returning it. The first recorder entry therefore wins
	// over a later supplied error, without making prior arguments always win.
	if priorKnown && !w.refusal.Valid() {
		// A supplied refusal may belong to a different window. Do not
		// attach this window's balance to another window's decision.
		w.refusal = prior
	} else {
		w.recordRefusalLocked(candidate)
	}
	d := w.refusal
	if w.acquisition.Outcome != "" {
		d.Acquisition = w.acquisition
	}
	if w.cleanupDiagnostic.FirstFailed != "" {
		d.CleanupDiagnostic = w.cleanupDiagnostic
	}
	w.mu.Unlock()
	d.CleanupUncertain = d.CleanupUncertain || cleanupUncertain || priorKnown && prior.CleanupUncertain
	return privateDiscoveryRefusalError{d}
}

type privateDiscoveryCharge struct {
	field  *uint64
	amount uint64
}

func (w *privateDiscoveryWindow) currencyLocked(p *uint64) PrivateDiscoveryCurrency {
	switch p {
	case &w.remaining.SourceBytes:
		return PrivateDiscoverySourceBytes
	case &w.remaining.RequestBytes:
		return PrivateDiscoveryRequestBytes
	case &w.remaining.ResponseBytes:
		return PrivateDiscoveryResponseBytes
	case &w.remaining.WireBytes:
		return PrivateDiscoveryWireBytes
	case &w.remaining.RetainedBytes:
		return PrivateDiscoveryRetainedBytes
	case &w.remaining.Work:
		return PrivateDiscoveryWork
	case &w.remaining.Messages:
		return PrivateDiscoveryMessages
	case &w.remaining.Requests:
		return PrivateDiscoveryRequests
	}
	return PrivateDiscoveryUnknownCurrency
}

// Caller holds mu. Validate every currency before mutating any counter. Checks
// use subtraction/comparison, never potentially wrapping cumulative additions.
func (w *privateDiscoveryWindow) canReserveLocked(stage PrivateDiscoveryRefusalStage, charges ...privateDiscoveryCharge) bool {
	return w.canReserveAtLocked(privateDiscoveryNoSite, stage, charges...)
}

func (w *privateDiscoveryWindow) canReserveAtLocked(site PrivateDiscoverySite, stage PrivateDiscoveryRefusalStage, charges ...privateDiscoveryCharge) bool {
	if w.failed || w.ctx.Err() != nil {
		w.failLocked(PrivateDiscoveryRefusal{Stage: stage})
		return false
	}
	for _, c := range charges {
		currency := w.currencyLocked(c.field)
		if currency == PrivateDiscoveryUnknownCurrency {
			w.failLocked(PrivateDiscoveryRefusal{Stage: stage})
			return false
		}
		if counter := w.traversalCounter(c.field); counter != nil {
			if c.amount > *c.field || c.amount > ^uint64(0)-*counter {
				w.failLocked(PrivateDiscoveryRefusal{Stage: stage})
				return false
			}
			continue
		}
		if c.amount > *c.field {
			d := PrivateDiscoveryRefusal{Stage: stage, Currency: currency, Requested: c.amount, Remaining: *c.field, AmountsAvailable: true}
			if stage == PrivateDiscoveryAccounting && currency == PrivateDiscoveryRetainedBytes && (site == PrivateDiscoverySlicePreDispatch || site == PrivateDiscoverySemanticDecode) {
				d.Site = site
			}
			w.failLocked(d)
			return false
		}
	}
	return true
}

func (w *privateDiscoveryWindow) reserveLocked(stage PrivateDiscoveryRefusalStage, charges ...privateDiscoveryCharge) bool {
	return w.reserveAtLocked(privateDiscoveryNoSite, stage, charges...)
}

func (w *privateDiscoveryWindow) reserveAtLocked(site PrivateDiscoverySite, stage PrivateDiscoveryRefusalStage, charges ...privateDiscoveryCharge) bool {
	return w.reserveAttributedLocked(site, stage, &w.retainedSpend.Slice.Other, charges...)
}

func (w *privateDiscoveryWindow) reserveAttributedLocked(site PrivateDiscoverySite, stage PrivateDiscoveryRefusalStage, bucket *PrivateDiscoverySliceBucket, charges ...privateDiscoveryCharge) bool {
	if !w.canReserveAtLocked(site, stage, charges...) {
		return false
	}
	for _, c := range charges {
		if counter := w.traversalCounter(c.field); counter != nil {
			*counter += c.amount
			continue
		}
		*c.field -= c.amount
		if c.field == &w.remaining.RetainedBytes && w.retainedSpend.Initial != 0 {
			s := &w.retainedSpend
			switch {
			case site == PrivateDiscoverySlicePreDispatch:
				s.SlicePreDispatch += c.amount
				bucket.Charges++
				bucket.Bytes += c.amount
			case site == PrivateDiscoverySemanticDecode:
				s.SemanticDecode += c.amount
			case site == privateDiscoverySelectedCopy:
				s.SelectedResultCopy += c.amount
			case stage == PrivateDiscoveryFrame:
				s.Frame += c.amount
			default:
				s.Other += c.amount
			}
		}
	}
	return true
}

// Caller holds mu. Diagnostic identity and accounting poison are independent:
// recording an incomplete/consume refusal must not block bounded Stop cleanup.
func (w *privateDiscoveryWindow) recordRefusalLocked(d PrivateDiscoveryRefusal) {
	if !w.refusal.Valid() && d.Valid() {
		if w.retainedSpend.Initial != 0 && d.RetainedSpend.Initial == 0 {
			d.RetainedSpend = w.retainedSpend
			d.RetainedSpend.Remaining = w.remaining.RetainedBytes
		}
		w.refusal = d
	}
}
func (w *privateDiscoveryWindow) failLocked(d PrivateDiscoveryRefusal) {
	w.recordRefusalLocked(d)
	w.failed = true
}

// finalize is the production post-consume decision. It has no starter, Manager,
// transport, source read, funding, publication or native authority side effect.
func (s *PrivateDiscoverySession) finalize(err error) error {
	s.mu.Lock()
	s.closed = true
	allSupplied := len(s.supplied) == len(s.members)
	s.mu.Unlock()
	if !allSupplied {
		return s.client.w.refusalErrorFrom(err, PrivateDiscoveryAllSupplied, false)
	}
	if err != nil {
		return s.client.w.refusalErrorFrom(err, PrivateDiscoveryConsume, false)
	}
	return nil
}
