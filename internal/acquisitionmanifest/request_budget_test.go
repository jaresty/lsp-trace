package acquisitionmanifest_test

import (
	"encoding/json"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisitionmanifest"
)

func TestManifestOptionalRequestBudget(t *testing.T) {
	for _, budget := range []*int{nil, new(0), new(1001), new(100001)} {
		m := fixture()
		m.Limits.MaxRequests = budget
		q, err := m.Request(acquisitionmanifest.SliceV3)
		if err != nil {
			t.Fatal(err)
		}
		if budget == nil {
			if q.Limits.MaxRequests != nil {
				t.Fatal("invented default request budget")
			}
		} else {
			if q.Limits.MaxRequests == nil || *q.Limits.MaxRequests != *budget {
				t.Fatal("lost explicit budget")
			}
			if q.Limits.MaxRequests == budget {
				t.Fatal("retained mutable caller pointer")
			}
		}
		raw, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		if (budget != nil) != strings.Contains(string(raw), "\"max_requests\"") {
			t.Fatal("wire presence mismatch")
		}
		var decoded acquisition.Request
		if err = json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if err = acquisition.ValidateRequest(decoded); err != nil {
			t.Fatal(err)
		}
	}
	m := fixture()
	m.Limits.MaxRequests = new(-1)
	if _, err := m.Request(acquisitionmanifest.SliceV3); err == nil {
		t.Fatal("negative budget accepted")
	}
}
