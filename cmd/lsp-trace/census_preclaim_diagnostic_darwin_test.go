package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"testing"
)

func TestFolderPreclaimRefusal(t *testing.T) {
	cause := errors.New("private fixture details")
	for _, r := range []*is.RangePreclaimRefusal{nil, {Cause: cause, Reason: "context_ended"}, {Cause: cause, Reason: "transfer_binding"}, {Cause: cause, Reason: "summary_bytes", ComputedBytes: 8388609, LimitBytes: 8388608}} {
		var buf bytes.Buffer
		var err error = cause
		if r != nil {
			err = fmt.Errorf("outer: %w", r)
			if !errors.Is(err, cause) {
				t.Fatal("lost refusal cause")
			}
		}
		if folderAcquisitionFailure(&buf, "run", is.FolderPartitionsV2{}, 0, err) != 1 || bytes.Contains(buf.Bytes(), []byte(cause.Error())) {
			t.Fatal(buf.String())
		}
		var d struct {
			Status, Action string
			Retry          *bool
			Preclaim       map[string]json.RawMessage
		}
		if json.Unmarshal(buf.Bytes(), &d) != nil || d.Status != "CLAIMED_OUTCOME_UNCONFIRMED" || d.Action != "OBSERVE_OWNER_STATUS" || d.Retry == nil || *d.Retry {
			t.Fatal(buf.String())
		}
		if r == nil {
			if d.Preclaim != nil {
				t.Fatal(buf.String())
			}
			continue
		}
		if string(d.Preclaim["reason"]) != fmt.Sprintf("%q", r.Reason) {
			t.Fatal(buf.String())
		}
		if r.Reason == "summary_bytes" {
			if len(d.Preclaim) != 3 || string(d.Preclaim["computed_bytes"]) != "8388609" || string(d.Preclaim["limit_bytes"]) != "8388608" {
				t.Fatal(buf.String())
			}
		} else if len(d.Preclaim) != 1 {
			t.Fatal(buf.String())
		}
	}
}
