package inventory

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGroupingAnswerAboveFormerLimit(t *testing.T) {
	p := GroupProposal{Groups: []Group{}, RejectionConditions: []string{"unsupported behavior"}, Uncertainty: strings.Repeat("x", 8<<20)}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseGroups(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Uncertainty != p.Uncertainty {
		t.Fatal("answer bytes changed")
	}
	if _, err := parseGroups(append(raw, 0xff), nil); err == nil {
		t.Fatal("invalid UTF8 accepted")
	}
}
