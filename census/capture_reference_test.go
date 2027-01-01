package census

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func TestCaptureReferenceIndependentOfManifest(t *testing.T) {
	d, manifest, _ := captureSymbolFixture(t, symbolBody, relationCaps, true, symbolResponses())
	raw, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	// Independent expected token: exact manifest bytes, not re-encoded fields
	// or the production CaptureSnapshotToken/identity helpers.
	expectedToken := func(raw []byte) string {
		identity := fmt.Sprintf(`{"ID":"%x","Bytes":%d}`, sha256.Sum256(raw), len(raw))
		return base64.RawURLEncoding.EncodeToString([]byte(identity))
	}
	view, err := InspectCapture(context.Background(), manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	if view.SnapshotToken == "" || view.SnapshotToken != expectedToken(raw) {
		t.Fatalf("P1 exact raw manifest token: %q", view.SnapshotToken)
	}
	// Whitespace is valid manifest JSON but changes its exact-byte identity.
	formatted := append([]byte("\n "), raw...)
	formatted = append(formatted, '\n')
	if err := os.WriteFile(manifest, formatted, 0600); err != nil {
		t.Fatal(err)
	}
	formattedView, err := InspectCapture(context.Background(), manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	if formattedView.SnapshotToken != expectedToken(formatted) || formattedView.SnapshotToken == view.SnapshotToken {
		t.Fatalf("P1 differently formatted manifest token: %q", formattedView.SnapshotToken)
	}
	if err = os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	got, err := InspectCaptureReference(context.Background(), *view.Manifest.Evidence, d)
	if err != nil {
		t.Fatal(err)
	}
	if got.SnapshotToken != "" || got.Successor != nil {
		t.Fatalf("P1 reference invented manifest metadata: token=%q successor=%+v", got.SnapshotToken, got.Successor)
	}
	// Only path-specific tokens differ. Never normalize the reference view or
	// omit any other field (including Successor) from the comparison.
	view.SnapshotToken = ""
	formattedView.SnapshotToken = ""
	if !reflect.DeepEqual(got, view) || !reflect.DeepEqual(got, formattedView) {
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
