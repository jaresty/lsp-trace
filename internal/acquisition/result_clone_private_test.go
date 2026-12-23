package acquisition

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceobject"
)

// Populate every exported reference-bearing branch of the actual Result type,
// including non-wire graph metadata. Future DTO fields participate automatically.
func fillResultCloneFixture(v reflect.Value) {
	if !v.CanSet() {
		return
	}
	if v.Type() == reflect.TypeFor[json.RawMessage]() {
		v.SetBytes([]byte(`{"ordered":[1,1,2]}`))
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			fillResultCloneFixture(v.Field(i))
		}
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillResultCloneFixture(v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := 0; i < v.Len(); i++ {
			fillResultCloneFixture(v.Index(i))
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			fillResultCloneFixture(v.Index(i))
		}
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		k := reflect.New(v.Type().Key()).Elem()
		x := reflect.New(v.Type().Elem()).Elem()
		fillResultCloneFixture(k)
		fillResultCloneFixture(x)
		v.SetMapIndex(k, x)
	case reflect.String:
		v.SetString("fixture")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	}
}
func resultCloneFixture() Result {
	var r Result
	fillResultCloneFixture(reflect.ValueOf(&r).Elem())
	r.Graph.SchemaVersion = graph.SchemaVersionV1
	r.Request.Root.referenceSelection = nil
	for i := range r.Targets {
		for _, d := range []*DirectionResult{&r.Targets[i].Outgoing, &r.Targets[i].Incoming} {
			for j := range d.Expansions {
				d.Expansions[j].completionCandidates = &CallCandidates{Observed: 3, Admitted: 2, OmittedMaxNodes: 1}
				d.Expansions[j].completionCauses = []string{"MAX_NODES", "MAX_NODES"}
			}
		}
	}
	r.Supplies[0].semanticSource = &SourceObservation{Version: new(int64(7)), Content: &sourceobject.Identity{Digest: "identity", ByteLength: 3}}
	return r
}
func mutateResultCloneFixture(v reflect.Value) {
	if !v.CanSet() {
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			mutateResultCloneFixture(v.Field(i))
		}
	case reflect.Pointer:
		if !v.IsNil() {
			mutateResultCloneFixture(v.Elem())
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			mutateResultCloneFixture(v.Index(i))
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			x := reflect.New(v.Type().Elem()).Elem()
			x.Set(v.MapIndex(k))
			mutateResultCloneFixture(x)
			v.SetMapIndex(k, x)
		}
	case reflect.String:
		v.SetString("changed")
	case reflect.Bool:
		v.SetBool(!v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(v.Int() + 1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(v.Uint() + 1)
	}
}
func TestResultMetadataCloneIsolationAndSerialization(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		r := resultCloneFixture()
		copy := r.CloneMetadataPrivate()
		expected := resultCloneFixture()
		if !reflect.DeepEqual(r, copy) {
			t.Fatal("copy changed metadata")
		}
		before, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		after, err := json.Marshal(copy)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("serialized observation changed", err)
		}
		changed, preserved := &r, &copy
		if reverse {
			changed, preserved = &copy, &r
		}
		mutateResultCloneFixture(reflect.ValueOf(changed).Elem())
		changed.Targets[0].Outgoing.Expansions[0].completionCandidates.Observed = 99
		changed.Targets[0].Outgoing.Expansions[0].completionCauses[0] = "changed-private"
		*changed.Supplies[0].semanticSource.Version = 99
		changed.Supplies[0].semanticSource.Content.Digest = "changed-private"
		if !reflect.DeepEqual(*preserved, expected) {
			t.Fatalf("mutable metadata alias survived reverse=%v", reverse)
		}
	}
}
func TestResultMetadataCloneNilEmpty(t *testing.T) {
	for _, r := range []Result{
		{},
		{Targets: []TargetResult{}, Supplies: []Supply{}, Requests: []RequestRecord{}, RequestCompletion: &RequestCompletion{Targets: []TargetCompletion{}}, Graph: graph.Result{Invocation: graph.Invocation{Server: graph.ServerInvocation{Environment: map[string]string{}}}}},
		{Targets: []TargetResult{{Outgoing: DirectionResult{Expansions: []Expansion{{completionCauses: []string{}, Methods: []MethodOutcome{}}}}, Incoming: DirectionResult{Expansions: []Expansion{{}}}}}},
	} {
		copy := r.CloneMetadataPrivate()
		if !reflect.DeepEqual(r, copy) {
			t.Fatal("nil/empty distinction changed")
		}
	}
}
