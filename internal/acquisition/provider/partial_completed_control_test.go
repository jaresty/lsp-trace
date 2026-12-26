package provider

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"lsp-trace/internal/sourceobject"
)

func TestPartialPolicyCompletedRecordUnchanged(t *testing.T) {
	raw, err := os.ReadFile("../../../cmd/lsp-trace/testdata/inventory-provider-record.json")
	if err != nil {
		t.Fatal(err)
	}
	var r Record
	if err = json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	if r.Failure != "" {
		t.Fatal("not a completed control")
	}
	if err = r.Validate(); err != nil {
		t.Fatal(err)
	}
	p, objects, err := RetainRecord(r)
	if err != nil {
		t.Fatal(err)
	}
	lookup := &retainedTestLookup{objects: map[sourceobject.Identity][]byte{}, gets: map[sourceobject.Identity]int{}}
	for _, object := range objects {
		lookup.objects[object.Identity] = object.Bytes
	}
	retained, err := ValidateRetained(p, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = retained.GroupingInput(context.Background()); err != nil {
		t.Fatal(err)
	}
}
