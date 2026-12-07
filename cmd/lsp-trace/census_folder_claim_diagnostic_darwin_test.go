package main

import (
	"bytes"
	"encoding/json"
	"errors"
	ai "lsp-trace/internal/applicationinventory"
	"testing"
)

func TestFolderClaimDiagnosticCustody(t *testing.T) {
	for _, tc := range []struct {
		status, action string
		failure        error
	}{{"NOT_CLAIMED_BY_INVOCATION", "STOP", ai.ErrDurableInventory}, {"CLAIM_UNCONFIRMED", "OBSERVE_OWNER_STATUS", errors.Join(ai.ErrFolderClaimUnconfirmed, errors.New("CAS reply unavailable"))}, {"CLAIMED_OUTCOME_UNCONFIRMED", "OBSERVE_OWNER_STATUS", nil}} {
		var buf bytes.Buffer
		var rc int
		if tc.failure == nil {
			rc = writeClaimedFolderFailure(&buf, "run", "range_acquisition")
		} else {
			rc = writeFolderClaimFailure(&buf, "run", tc.failure)
		}
		var got struct {
			RunID, Status, Action string
			Retry                 *bool
		}
		if rc == 0 || json.Unmarshal(buf.Bytes(), &got) != nil || got.Status != tc.status || got.Action != tc.action || got.RunID != "run" || got.Retry == nil || *got.Retry {
			t.Fatal(tc, buf.String())
		}
	}
}
