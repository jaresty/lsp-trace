package census

import (
	"context"
	"os"
	"reflect"
	"testing"
)

func TestCaptureReferenceIndependentOfManifest(t *testing.T) {
	d, manifest, _ := captureSymbolFixture(t, symbolBody, relationCaps, true, symbolResponses())
	view, err := InspectCapture(context.Background(), manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	got, err := InspectCaptureReference(context.Background(), *view.Manifest.Evidence, d)
	if err != nil || !reflect.DeepEqual(got, view) {
		t.Fatalf("P1 exact immutable reference: %v", err)
	}
	projection, err := ProjectCaptureReference(context.Background(), *view.Manifest.Evidence, d)
	if err != nil || len(projection.Symbols.Occurrences) == 0 {
		t.Fatalf("P1 shared reference projection: %v", err)
	}
	s := projection.Symbols.Occurrences[0]
	actual, body, err := ReadCaptureOccurrenceReference(context.Background(), *view.Manifest.Evidence, d, s.Occurrence, false)
	if err != nil || actual.Occurrence != s.Occurrence || body.Text == "" {
		t.Fatalf("P5 reference source: %v", err)
	}
}

func TestCaptureCallEmptyAttemptProjection(t *testing.T) {
	responses := symbolResponses()
	responses[symbolOutgoing] = "[]"
	d, manifest, _ := captureSymbolFixture(t, symbolBody, relationCaps, true, responses)
	view, err := InspectCapture(context.Background(), manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ProjectCaptureReference(context.Background(), *view.Manifest.Evidence, d)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, call := range p.Calls {
		if call.Attempt.Locator.Method != symbolOutgoing {
			continue
		}
		found = true
		if call.Query.Item == nil || call.Query.Item.Occurrence == "" || call.Attempt.RawResult != "empty-array" || len(call.Relationships) != 0 || len(call.Diagnostics) != 0 {
			t.Fatalf("P1 empty attempt attribution: %+v", call)
		}
		if err := os.Remove(manifest); err != nil {
			t.Fatal(err)
		}
		page, err := ReadCaptureReadingReference(context.Background(), *view.Manifest.Evidence, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: call.Query.Item.Occurrence}})
		if err != nil || page.Symbol == nil || page.Symbol.Occurrence != call.Query.Item.Occurrence {
			t.Fatal("P4 shared exact-reference pager", err)
		}
	}
	if !found {
		t.Fatal("P1 missing empty call attempt")
	}
}

func TestCaptureRelationshipPartialSiteSurvival(t *testing.T) {
	responses := symbolResponses()
	responses[symbolOutgoing] = `[{"to":` + symbolWire("run", 2, 5, 8, true) + `,"fromRanges":[{"start":{"line":1,"character":14},"end":{"line":1,"character":17}},{"start":{"line":1,"character":14}}]}]`
	d, manifest, _ := captureSymbolFixture(t, symbolBody, relationCaps, true, responses)
	out := relationshipList(t, d, manifest, CaptureRelationshipsRequest{Method: "outgoing"})
	if len(out.Occurrences) != 1 {
		t.Fatalf("P3 row count: %d", len(out.Occurrences))
	}
	row := out.Occurrences[0]
	good := relationshipComponent(t, row, "call-site", 0)
	bad := relationshipComponent(t, row, "call-site", 1)
	if !good.Readable || bad.Readable || len(bad.Limitations) == 0 || len(row.Diagnostics) != 0 {
		t.Fatalf("P3 local invalid site must not poison valid sibling: good=%+v bad=%+v diagnostics=%v", good, bad, row.Diagnostics)
	}
}
