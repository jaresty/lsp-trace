package sessionruntime

import (
	"context"
	"fmt"
	"lsp-trace/internal/acquisition"
	"strconv"
	"strings"
)

type censusFailure struct {
	Stage string `json:"stage"`
	// Zero is explicitly unknown: scheduler request ordinals start at one.
	RequestOrdinal int `json:"request_ordinal"`
}
type censusDelivery struct {
	Reason string        `json:"reason"`
	First  censusFailure `json:"first_failure,omitzero"`
	Index  int           `json:"comparison_ordinal,omitempty"`
}

func (d *censusDocumentWriter) fail(ctx context.Context, stage string) {
	if d.failed {
		return
	}
	d.failed = true
	d.first.Stage = stage
	if ctx == nil {
		return
	}
	id := acquisition.ScheduledSupplyID(ctx)
	if len(id) > len("request-")+19 {
		return
	}
	n, e := strconv.Atoi(strings.TrimPrefix(id, "request-"))
	if e == nil && n > 0 && fmt.Sprintf("request-%06d", n) == id {
		d.first.RequestOrdinal = n
	}
}
func (d censusDelivery) valid() bool {
	switch d.Reason {
	case "empty_supply", "count_mismatch":
		return d.First == (censusFailure{}) && d.Index == 0
	case "ordinal_length", "ordinal_digest":
		return d.First == (censusFailure{}) && d.Index > 0
	case "already_failed":
		if d.Index != 0 || d.First.RequestOrdinal < 0 {
			return false
		}
		switch d.First.Stage {
		case "unknown", "capture_supply", "capture_reference", "capture_accounting", "capture_page_publish", "capture_reference_publish", "compact_scope", "compact_live_supply", "compact_accounting", "compact_digest", "compact_reference", "compact_replay_accounting", "compact_replay", "compact_live_comparison", "probe_accounting", "probe_scope", "capture_schedule", "capture_schedule_accounting":
			return true
		}
	}
	return false
}
