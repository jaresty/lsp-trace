package graphprovenance

import (
	"encoding/json"
	"reflect"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/sessionruntime"
)

func TestNativeReplayManagedMixedWithoutBodies(t *testing.T) {
	original, _, _ := mixedEnvelopeFixture(t)
	in := acquisition.ReplayInput{Request: original.Request, Policy: original.Policy, Records: original.Requests}
	admissions := 0
	admit := func(rec acquisition.RequestRecord, s acquisition.Supply) (acquisition.SupplyMetadata, error) {
		admissions++
		return AdmitManagedReplaySupply(rec, s)
	}
	n, err := acquisition.AdmitNativeReplay(in, admit)
	if err != nil {
		t.Fatal(err)
	}
	count := admissions
	// No source-object lookup is accepted by ReplayNative, and the owner callback
	// must not be retained. Original source observations may now be discarded.
	for i := range in.Records {
		if in.Records[i].Method == "source/prepareDocument" {
			in.Records[i].Response = nil
		}
	}
	for i := range original.Supplies {
		original.Supplies[i].Observation = nil
	}
	out, err := acquisition.ReplayNative(n)
	if err != nil {
		t.Fatal(err)
	}
	want, got := original, out.Result
	want.Requests = nil
	got.Requests = nil
	want.Supplies = nil
	got.Supplies = nil
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	if string(a) != string(b) || !reflect.DeepEqual(original.Graph.SiblingCandidates, out.Siblings) {
		t.Fatal("mixed typed semantic or sibling/charge drift")
	}
	if admissions != count || count == 0 {
		t.Fatal("replay re-entered body admission")
	}
	for _, row := range n.NativeSupplyObservations() {
		if row.Content == nil || !row.VersionKnown || row.NotificationMethod == "" {
			t.Fatal("managed metadata missing")
		}
	}
}

func TestManagedReplaySupplyNotificationAdmission(t *testing.T) {
	for _, body := range []string{"", "source"} {
		for _, version := range []int{1, 2} {
			method := "textDocument/didOpen"
			params := map[string]any{"textDocument": map[string]any{"uri": "file:///a.go", "languageId": "go", "version": version, "text": body}}
			if version == 2 {
				method = "textDocument/didChange"
				params = map[string]any{"textDocument": map[string]any{"uri": "file:///a.go", "version": version}, "contentChanges": []any{map[string]any{"text": body}}}
			}
			rawParams, _ := json.Marshal(params)
			d := sessionruntime.DocumentSupply{Classification: Supplied, SessionID: "s", Generation: 1, URI: "file:///a.go", DocumentVersion: version, Method: method, Content: []byte(body), Params: rawParams}
			observation, _ := json.Marshal(d)
			locator, _ := json.Marshal(acquisition.Locator{URI: d.URI, LanguageID: "go"})
			rec := acquisition.RequestRecord{ID: "request-000001", Method: "source/prepareDocument", Outcome: "SUCCESS", Context: acquisition.AcquisitionContext{SessionID: "s", Generation: 1}, Params: locator, EvidenceBytes: 123}
			supply := acquisition.Supply{URI: d.URI, LanguageID: "go", Observation: observation}
			m, err := AdmitManagedReplaySupply(rec, supply)
			if err != nil {
				t.Fatal(err)
			}
			if m.Content == nil || m.Content.ByteLength != uint64(len(body)) || m.Version != int64(version) || !m.VersionKnown || m.EvidenceBytes != 123 {
				t.Fatal("metadata mismatch")
			}
			for _, mutation := range []string{"version", "uri", "session", "body", "post-traversal"} {
				changed := d
				switch mutation {
				case "version":
					changed.DocumentVersion++
				case "uri":
					changed.URI = "file:///foreign.go"
				case "session":
					changed.SessionID = "foreign"
				case "body":
					changed.Content = []byte("different")
				case "post-traversal":
					changed.Classification = "POST_TRAVERSAL"
				}
				bad := supply
				bad.Observation, _ = json.Marshal(changed)
				if _, err := AdmitManagedReplaySupply(rec, bad); err == nil {
					t.Fatal("unsupported observation mutation accepted", mutation)
				}
			}
			absent := supply
			absent.Observation = nil
			none, err := AdmitManagedReplaySupply(rec, absent)
			if err != nil || none.VersionKnown || none.Content != nil || none.NotificationMethod != "" {
				t.Fatal("no-notification became supplied content/version")
			}
		}
	}
}
