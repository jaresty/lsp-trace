package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"lsp-trace/internal/sourceobject"
)

type retainedTestLookup struct {
	objects map[sourceobject.Identity][]byte
	gets    map[sourceobject.Identity]int
	corrupt bool
}

func (l *retainedTestLookup) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	l.gets[id]++
	raw, ok := l.objects[id]
	if !ok {
		return sourceobject.Object{}, &sourceobject.Error{Code: sourceobject.CodeMissing}
	}
	if l.corrupt {
		raw = append(bytes.Clone(raw), '!')
	}
	return sourceobject.Object{Identity: id, Bytes: raw}, nil
}
func retainedFixture(t *testing.T) (Record, RetainedRecord, *retainedTestLookup) {
	t.Helper()
	p := &peer{sourceText: "package p\n// λ🙂\nfunc First() { Second() }\nfunc Second() {}\n"}
	client, scope := fixture(t, p)
	e, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Record()
	if err != nil {
		t.Fatal(err)
	}
	for i := range r.Observations {
		o := &r.Observations[i]
		if o.Phase == "discovery" && o.Method == "textDocument/documentSymbol" {
			o.Result = append(append([]byte(" \n"), o.Result...), '\t')
			o.Digest = digest(o.Result)
			break
		}
	}
	retained, objects, err := RetainRecord(r)
	if err != nil {
		t.Fatal(err)
	}
	lookup := &retainedTestLookup{objects: map[sourceobject.Identity][]byte{}, gets: map[sourceobject.Identity]int{}}
	for _, object := range objects {
		if _, ok := lookup.objects[object.Identity]; ok {
			t.Fatal("duplicate object")
		}
		lookup.objects[object.Identity] = object.Bytes
	}
	return r, retained, lookup
}
func TestRetainedNativeSemantics(t *testing.T) {
	r, p, lookup := retainedFixture(t)
	if err := AdmitRetainedRecord(p); err != nil || len(lookup.gets) != 0 {
		t.Fatal("metadata admission", err)
	}
	got, err := ValidateRetained(p, lookup)
	if err != nil {
		t.Fatal(err)
	}
	want, err := r.Projection()
	if err != nil {
		t.Fatal(err)
	}
	actual := got.Projection()
	if !equalJSON(actual.Graph, want.Graph) || !equalJSON(actual.Targets, want.Targets) || !equalJSON(actual.Definitions, want.Definitions) || !equalJSON(actual.References, want.References) || !equalJSON(actual.Usage, want.Usage) {
		t.Fatal("native semantic projection differs")
	}
	view, err := got.View()
	if err != nil {
		t.Fatal(err)
	}
	viewRaw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var delivered ReferenceView
	if err = json.Unmarshal(viewRaw, &delivered); err != nil {
		t.Fatal(err)
	}
	for i, o := range r.Observations {
		if !bytes.Equal(delivered.Observations[i].Params, o.Params) {
			t.Fatal("delivery changed exact params")
		}
		if o.Method != "source/prepareDocument" && !bytes.Equal(delivered.Observations[i].Result, o.Result) {
			t.Fatal("delivery changed exact protocol bytes")
		}
		native := got.e.Observations[i]
		if !bytes.Equal(o.Params, native.Params) {
			t.Fatal("exact params changed")
		}
		if o.Method != "source/prepareDocument" && !bytes.Equal(o.Result, native.Result) {
			t.Fatal("exact protocol token changed")
		}
	}
	for _, s := range p.Sources {
		if lookup.gets[s.Object] != 0 {
			t.Fatal("semantic replay fetched source content")
		}
	}
	for _, count := range lookup.gets {
		if count != 1 {
			t.Fatal("global object not deduplicated")
		}
	}
	global, err := GlobalReferenceObjects(p)
	if err != nil || len(global) != len(lookup.gets) {
		t.Fatal("global dependencies not explicit", err)
	}
	raw, _ := json.Marshal(p)
	for _, s := range r.Sources {
		encoded := []byte(base64.StdEncoding.EncodeToString(s.Content))
		if bytes.Contains(raw, s.Content) || bytes.Contains(raw, encoded) {
			t.Fatal("metadata embeds source")
		}
		for id, data := range lookup.objects {
			if id != retainedIdentity(s.Content) && (bytes.Contains(data, s.Content) || bytes.Contains(data, encoded)) {
				t.Fatal("local supply source copy persisted")
			}
		}
		resolved, err := got.ResolveSource(s.URI, lookup)
		if err != nil || !bytes.Equal(resolved.Content, s.Content) {
			t.Fatal("selected Unicode source", err)
		}
	}
	oldGrouping, err := r.GroupingInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	newGrouping, err := got.GroupingInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !equalJSON(oldGrouping, newGrouping) {
		t.Fatal("native grouping differs")
	}
}
func TestRetainedNativeCorrespondence(t *testing.T) {
	_, original, base := retainedFixture(t)
	for _, name := range []string{"scope", "source", "range", "scheduler", "observation", "input", "supply"} {
		t.Run(name, func(t *testing.T) {
			raw, _ := json.Marshal(original)
			var p RetainedRecord
			_ = json.Unmarshal(raw, &p)
			lookup := &retainedTestLookup{objects: map[sourceobject.Identity][]byte{}, gets: map[sourceobject.Identity]int{}}
			for id, data := range base.objects {
				lookup.objects[id] = data
			}
			var state referenceState
			if err := decodeReference(lookup.objects[p.State], &state); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "scope":
				state.Scope.Context.ID = "changed"
			case "source":
				p.Sources[0].Path = "other.go"
			case "range":
				state.Execution.Graph.Nodes[0].Range.End.Character++
			case "scheduler":
				state.Execution.Operations[0].Scheduled.Sequence++
			case "observation":
				for i, o := range state.Observations {
					if o.Method == "textDocument/documentSymbol" {
						body := []byte(`[]`)
						id := retainedIdentity(body)
						lookup.objects[id] = body
						p.Observations[i].Result = &id
						state.Observations[i].Digest = id.Digest
						break
					}
				}
			case "input":
				state.Inputs.Scope.Workspace = "/different"
			case "supply":
				for i := range p.Observations {
					if p.Observations[i].Supply != nil {
						p.Observations[i].Supply.Object.ByteLength++
						break
					}
				}
			}
			data, _ := json.Marshal(state)
			p.State = retainedIdentity(data)
			lookup.objects[p.State] = data
			if _, err := ValidateRetained(p, lookup); err == nil {
				t.Fatal("forged semantic correspondence accepted")
			}
		})
	}
}
func TestRetainedNativeDependencies(t *testing.T) {
	_, p, lookup := retainedFixture(t)
	delete(lookup.objects, p.Sources[0].Object)
	e, err := ValidateRetained(p, lookup)
	if err != nil {
		t.Fatal("unselected source required", err)
	}
	if _, err = e.ResolveSource(p.Sources[0].URI, lookup); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
		t.Fatal("missing selected source", err)
	}
	lookup.corrupt = true
	if _, err = ValidateRetained(p, lookup); !sourceobject.IsCode(err, sourceobject.CodeCorrupt) {
		t.Fatal("corrupt global object", err)
	}
	lookup.corrupt = false
	delete(lookup.objects, p.Observations[0].Params)
	if _, err = ValidateRetained(p, lookup); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
		t.Fatal("missing global protocol dependency", err)
	}
	if err = AdmitRetainedRecord(p); err != nil {
		t.Fatal("metadata claimed content availability", err)
	}
}
