package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"lsp-trace/acquisitionops"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/v5sourcesnapshot"
	v3 "lsp-trace/internal/v5sourcesnapshotv3"
	v4 "lsp-trace/internal/v5sourcesnapshotv4"
	v5 "lsp-trace/internal/v5sourcesnapshotv5"
	v6 "lsp-trace/internal/v5sourcesnapshotv6"
	"lsp-trace/sessionruntime"
)

type mixedOtherDocumentRuntime struct{ fakeRuntime }

func (r *mixedOtherDocumentRuntime) PrepareDocument(ctx context.Context, q sessionruntime.DocumentRequest) sessionruntime.DocumentResult {
	d := r.fakeRuntime.PrepareDocument(ctx, q)
	if d.Supply != nil {
		d.Supply.Params, _ = json.Marshal(map[string]any{"textDocument": map[string]any{"uri": q.URI, "languageId": "go", "version": 1, "text": string(d.Supply.Content)}})
	}
	return d
}
func (r *mixedOtherDocumentRuntime) RoundTrip(ctx context.Context, q sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult {
	if q.Method == "callHierarchy/outgoingCalls" {
		var p struct {
			Item lsp.CallHierarchyItem `json:"item"`
		}
		_ = json.Unmarshal(q.Params, &p)
		if p.Item.URI == "file:///w/a.go" {
			target := p.Item
			target.URI = "file:///w/b.go"
			target.Name = "Other"
			raw, _ := json.Marshal([]lsp.CallHierarchyOutgoingCall{{To: target, FromRanges: []lsp.Range{p.Item.SelectionRange}}})
			return sessionruntime.RoundTripResult{Result: raw}
		}
	}
	return r.fakeRuntime.RoundTrip(ctx, q)
}
func TestPublicMixedPreparedRootDelegatesOtherDocument(t *testing.T) {
	r := &mixedOtherDocumentRuntime{}
	store := traceNativeRoot(t)
	result, failure := (&traceExecutor{runtime: r}).Execute(context.Background(), operation.Request{Name: traceOperation, ArtifactStore: store, Input: []byte(`{"session_id":"s","generation":1,"uri":"file:///w/a.go","line":1,"character":2}`)})
	if failure != nil {
		t.Fatal(failure)
	}
	opened, err := graphprovenance.OpenNativeRecordBytes(context.Background(), store, result.Artifact, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	root, other := 0, 0
	for _, op := range opened.Record.Operations {
		if s := op.Observation.Source; s != nil {
			switch s.URI {
			case "file:///w/a.go":
				root++
			case "file:///w/b.go":
				other++
			}
		}
	}
	if root != 1 || other != 1 {
		t.Fatalf("expected exact root and delegated non-root supplies: root=%d other=%d preparations=%+v", root, other, r.preparations)
	}
	for _, op := range opened.Record.Operations {
		rec := op.Observation
		if rec.Method == "source/prepareDocument" && rec.Outcome != "SUCCESS" {
			t.Fatalf("non-root preparation refused: %+v", rec)
		}
	}
}

func TestPlainMixedV4AndClosedV5SnapshotAdmission(t *testing.T) {
	r := &fakeRuntime{}
	a := &fakeAcquirer{}
	_, failure := (&traceExecutor{runtime: r, acquisition: a}).Execute(context.Background(), operation.Request{Name: traceOperation, ArtifactStore: traceNativeRoot(t), Input: []byte(`{"session_id":"s","generation":1,"uri":"file:///w/a.go","line":1,"character":2}`)})
	if failure != nil || len(a.requests) != 1 {
		t.Fatalf("fixture: %v", failure)
	}
	var in acquisitionops.Input
	if err := json.Unmarshal(a.requests[0].Input, &in); err != nil {
		t.Fatal(err)
	}
	historical := historicalMixedV4TraceFixture(t)
	if _, err := graphprovenance.ValidateFor(historical, graphprovenance.Family, "v4"); err != nil {
		t.Fatal(err)
	}
	var e graphprovenance.EvidenceV4
	if err := json.Unmarshal(historical, &e); err != nil || e.Acquisition.Policy != acquisition.MixedRelationPolicy {
		t.Fatalf("plain V4 did not retain mixed acquisition: %v", err)
	}
	for _, version := range []string{graphprovenance.VersionV4, graphprovenance.VersionV5, v5sourcesnapshot.Version} {
		in.OutputVersion = version
		raw, _ := json.Marshal(in)
		r.methods = nil
		r.preparations = nil
		_, failure = acquisitionops.NewExecutor(r).Execute(context.Background(), operation.Request{Name: acquisitionops.SliceV3, Input: raw})
		if failure == nil || len(r.methods) != 0 || len(r.preparations) != 0 {
			t.Fatalf("unqualified output acquired evidence: version=%s failure=%v", version, failure)
		}
		if version == graphprovenance.VersionV5 && !strings.Contains(failure.Error(), "embedded mixed output is retired") {
			t.Fatalf("ordinary V5 custody boundary changed: %v", failure)
		}
		if version == v5sourcesnapshot.Version && failure.Code != "OUTPUT_VERSION_INCOMPATIBLE" {
			t.Fatalf("snapshot boundary changed: %v", failure)
		}
	}
}

func TestHistoricalMixedV5GraphOnlyConsumersReject(t *testing.T) {
	r := &fakeRuntime{}
	store := traceNativeRoot(t)
	native, failure := (&traceExecutor{runtime: r}).Execute(context.Background(), operation.Request{Name: traceOperation, ArtifactStore: store, Input: []byte(`{"session_id":"s","generation":1,"uri":"file:///w/a.go","line":1,"character":2}`)})
	if failure != nil {
		t.Fatal(failure)
	}
	if _, err := graphprovenance.OpenNativeRecordBytes(context.Background(), store, native.Artifact, graphprovenance.NativeRetentionLimits{}, nil); err != nil {
		t.Fatal(err)
	}
	historical, err := os.ReadFile("../../internal/graphprovenance/testdata/historical-mixed-v5.json")
	if err != nil {
		t.Fatal(err)
	}
	result := operation.Result{Artifact: historical}
	var e graphprovenance.EvidenceV5
	if err := json.Unmarshal(result.Artifact, &e); err != nil || e.MixedProfile != graphprovenance.MixedProfileV5 || e.MixedAcquisition == nil {
		t.Fatalf("historical admission fixture lost profile: %v", err)
	}
	if _, err := graphprovenance.ValidateFor(result.Artifact, graphprovenance.Family, "v5"); err != nil {
		t.Fatal(err)
	}
	if _, f := programc.Project(result.Artifact); f == nil || !strings.Contains(f.Message, "graph-only") {
		t.Fatalf("grouping direct admission: %v", f)
	}
	reject := func(t *testing.T, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "graph-only") {
			t.Fatalf("expected mixed-profile rejection, got %v", err)
		}
	}
	t.Run("snapshot-v1", func(t *testing.T) { _, err := v5sourcesnapshot.Build(result.Artifact, "/w", "utf-16"); reject(t, err) })
	t.Run("snapshot-v3-direct", func(t *testing.T) {
		_, err := v3.Capture(v3.CaptureInput{GraphV5Bytes: result.Artifact, Workspace: "/w", PositionEncoding: "utf-16", Limits: v3.Limits{MaxArtifactBytes: 1 << 20, MaxParentBytes: 1 << 20, MaxReceipts: 100, MaxSourceBytes: 1 << 20, MaxTotalSourceBytes: 1 << 20, MaxBindings: 1000, MaxWork: 1000}})
		reject(t, err)
	})
	t.Run("snapshot-v4-direct", func(t *testing.T) { _, err := v4.DeriveEndpointSet(result.Artifact, "test", 0, nil); reject(t, err) })
	t.Run("snapshot-v5-direct", func(t *testing.T) {
		_, err := v5.CaptureSelected(v5.CaptureInput{GraphV5Bytes: result.Artifact, Limits: v5.Limits{MaxArtifactBytes: 1 << 20, MaxGraphBytes: 1 << 20, MaxReceipts: 100, MaxSourceBytes: 1 << 20, MaxTotalSourceBytes: 1 << 20, MaxBindings: 1000, MaxOutcomes: 1000, MaxWork: 1000}})
		reject(t, err)
	})
	t.Run("snapshot-v6-direct", func(t *testing.T) {
		_, err := v6.CaptureSelected(context.Background(), v6.CaptureInput{GraphV5Bytes: result.Artifact, Limits: v6.Limits{MaxArtifactBytes: 1 << 20, MaxGraphBytes: 1 << 20, MaxReceipts: 100, MaxSourceBytes: 1 << 20, MaxTotalSourceBytes: 1 << 20, MaxBindings: 1000, MaxOutcomes: 1000, MaxWork: 1000}})
		reject(t, err)
	})
}
