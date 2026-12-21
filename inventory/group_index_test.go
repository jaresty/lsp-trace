package inventory

import (
	"encoding/json"
	"testing"
)

// JSON keeps the behavioral guard executable before the additive selector exists.
func TestGroupIndexSelectionExplicit(t *testing.T) {
	o, run, _ := startSample(t)
	var selection Selection
	if err := json.Unmarshal([]byte(`{"GroupIndex":{"Size":1}}`), &selection); err != nil {
		t.Fatal(err)
	}
	v, err := o.Read(run, selection)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields["GroupIndex"]) == 0 || string(fields["GroupIndex"]) == "null" {
		t.Fatal("P1 explicit GroupIndex selection must deliver discovery, not default index")
	}
}
