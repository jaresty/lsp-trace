package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/sourceobject"
)

type controlledNativeSupply struct {
	*fakeClient
	versions []int64
	calls    int
	body     string
}

func (f *controlledNativeSupply) PrepareDocument(_ context.Context, _ AcquisitionContext, l Locator) (Supply, error) {
	v := f.versions[f.calls%len(f.versions)]
	f.calls++
	raw, _ := json.Marshal(struct {
		Version int64
		Body    string
	}{v, f.body})
	return Supply{URI: l.URI, Observation: raw}, nil
}
func controlledMetadata(rec RequestRecord, s Supply) (SupplyMetadata, error) {
	var original struct {
		Version int64
		Body    string
	}
	if err := json.Unmarshal(s.Observation, &original); err != nil {
		return SupplyMetadata{}, err
	}
	sum := sha256.Sum256([]byte(original.Body))
	return SupplyMetadata{OperationID: rec.ID, URI: s.URI, LanguageID: s.LanguageID, SessionID: rec.Context.SessionID, Generation: rec.Context.Generation, Version: original.Version, VersionKnown: true, ObservationPresent: true, Status: "CONTROLLED_OBSERVATION", Content: &sourceobject.Identity{Digest: fmt.Sprintf("sha256:%x", sum), ByteLength: uint64(len(original.Body))}, EvidenceBytes: rec.EvidenceBytes}, nil
}
func nativeEquivalent(t *testing.T, legacy Result, n NativeReplayInput) {
	t.Helper()
	out, err := ReplayNative(n)
	if err != nil {
		t.Fatal(err)
	}
	// Requests and Supplies intentionally change representations. All semantic
	// views and the original accounting remain equal, including declarations.
	want, got := legacy, out.Result
	want.Requests = nil
	got.Requests = nil
	want.Supplies = nil
	got.Supplies = nil
	if !sameJSON(want, got) || !reflect.DeepEqual(legacy.Graph.SiblingCandidates, out.Siblings) {
		t.Fatal("native semantic views or charges differ")
	}
	for _, rec := range out.Result.Requests {
		if rec.Method == "source/prepareDocument" && rec.Outcome == "SUCCESS" && len(rec.Response) != 0 {
			t.Fatal("native replay reconstructed source response")
		}
	}
	for _, s := range out.Result.Supplies {
		if len(s.Observation) != 0 || s.metadata == nil {
			t.Fatal("body retained or fabricated receipt")
		}
	}
}
func TestNativeReplaySupplyOccurrencesAndIsolation(t *testing.T) {
	a, b, c := item("a", 0), item("b", 1), item("c", 2)
	d := item("d", 3)
	c.URI = "file:///other.go"
	for _, body := range []string{"", "SOURCE_BODY_SENTINEL"} {
		t.Run(fmt.Sprint(len(body)), func(t *testing.T) {
			f := fixtureForEdge(a, b)
			f.add(c)
			f.add(d)
			client := &controlledNativeSupply{fakeClient: f, versions: []int64{1, 2, 2, 2}, body: body}
			admissions := 0
			sealed, sourceGets := false, 0
			// The only body-access owner in this fixture is revoked after admission.
			// A replay fallback into that owner would invoke this failing resolver.
			getSource := func() (SupplyMetadata, error) {
				sourceGets++
				return SupplyMetadata{}, errors.New("source body lookup forbidden during semantic replay")
			}
			admit := func(rec RequestRecord, s Supply) (SupplyMetadata, error) {
				admissions++
				if sealed {
					return getSource()
				}
				return controlledMetadata(rec, s)
			}
			legacy, n, err := AcquireNativeReplay(context.Background(), client, request(a, b, c, d), nil, admit)
			if err != nil {
				t.Fatal(err)
			}
			rows := n.NativeSupplyObservations()
			if len(rows) != 4 || rows[0].Version != 1 || rows[1].Version != 2 || rows[2].URI == rows[1].URI || *rows[0].Content != *rows[1].Content || *rows[1].Content != *rows[2].Content || rows[3].URI != rows[1].URI || rows[3].Version != rows[1].Version || rows[3].OperationID == rows[1].OperationID {
				t.Fatal("equal bytes collapsed identity/version/URI occurrences", rows)
			}
			raw, _ := json.Marshal(n.input)
			if body != "" && strings.Contains(string(raw), body) {
				t.Fatal("sealed input retains source body")
			}
			for _, rec := range n.input.Records {
				if rec.Method == "source/prepareDocument" && len(rec.Response) != 0 {
					t.Fatal("source response retained")
				}
			}
			sealed = true
			nativeEquivalent(t, legacy, n)
			// Neither admission callback nor a source resolver is present in the replay
			// API. Destroy original observations; replay cannot retrieve their bodies.
			for i := range legacy.Requests {
				legacy.Requests[i].Response = nil
			}
			for i := range legacy.Supplies {
				legacy.Supplies[i].Observation = nil
			}
			first, err := ReplayNative(n)
			if err != nil {
				t.Fatal(err)
			}
			first.Result.Request.Root.ID = "mutated-output"
			*first.Result.Request.Root.Locator.Line = 99
			*first.Result.Request.Limits.MaxRequests = 0
			first.Result.Requests[0].Params[0] = '!'
			rows[0].Content.Digest = "mutated-output"
			if _, err = ReplayNative(n); err != nil {
				t.Fatalf("output alias mutated sealed inputs: %v", err)
			}
			if admissions != 4 || sourceGets != 0 {
				t.Fatal("semantic replay re-entered original-body admission")
			}
		})
	}
}
func TestNativeReplayDirectCacheRecording(t *testing.T) {
	a := item("a", 0)
	f := fixture()
	f.add(a)
	q := request(a)
	q.Mode = Incoming
	q.RequiredTargets = []Target{target("alias", a)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.hook = func(_ context.Context, key string) error {
		if key == "in:a" {
			cancel()
		}
		return nil
	}
	legacy, n, err := AcquireNativeReplay(ctx, f, q, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cache, path := n.Interruptions()
	old := legacyReplayInput(legacy)
	if !reflect.DeepEqual(cache, old.CacheStops) || path != nil || len(cache) != 1 {
		t.Fatal("direct cache coordinates differ", cache)
	}
	nativeEquivalent(t, legacy, n)
	changed := n
	changed.input = n.input
	changed.input.CacheStops = nil
	out, err := ReplayNative(changed)
	if err == nil && sameJSON(out.Result.Targets, legacy.Targets) {
		t.Fatal("missing actual cache stop invisible")
	}
}

type prefixCancelContext struct {
	context.Context
	calls, stop int
}

func (c *prefixCancelContext) Err() error {
	c.calls++
	if c.calls >= c.stop {
		return context.Canceled
	}
	return nil
}
func TestNativeReplayDirectPathRecording(t *testing.T) {
	a, b := item("a", 0), item("b", 1)
	for _, stop := range []int{1, 3} {
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			q := request(a, b)
			q.RequiredTargets = append(q.RequiredTargets, target("alias", a))
			r := newRunner(context.Background(), fixtureForEdge(a, b), q)
			r.recording = &interruptionRecording{visits: map[string]int{}}
			if err := r.acquireEvidence(); err != nil {
				t.Fatal(err)
			}
			r.ctx = &prefixCancelContext{Context: context.Background(), stop: stop}
			if err := r.connect(); err != nil {
				t.Fatal(err)
			}
			if r.recording.path == nil || r.recording.path.Work != r.result.Targets[1].Connection.Work {
				t.Fatal("actual path interruption not recorded")
			}
			if err := ValidateResult(r.result); err != nil {
				t.Fatal(err)
			}
			in := ReplayInput{Request: q, Policy: r.result.Policy, Records: r.result.Requests, PathStop: r.recording.path, CacheStops: r.recording.cache}
			n, err := AdmitNativeReplay(in, nil)
			if err != nil {
				t.Fatal(err)
			}
			old := legacyReplayInput(r.result)
			if !reflect.DeepEqual(old.PathStop, r.recording.path) {
				t.Fatal("direct prefix differs from transitional extraction")
			}
			nativeEquivalent(t, r.result, n)
		})
	}
}
func TestNativeReplayMetadataAdmissionGuards(t *testing.T) {
	a := item("a", 0)
	f := fixture()
	f.add(a)
	legacy, err := Acquire(context.Background(), &controlledNativeSupply{fakeClient: f, versions: []int64{1}, body: "x"}, request(a))
	if err != nil {
		t.Fatal(err)
	}
	in := replayInputOf(legacy)
	for _, name := range []string{"operation", "uri", "session", "generation", "charge", "presence", "unknown-version"} {
		t.Run(name, func(t *testing.T) {
			admit := func(rec RequestRecord, s Supply) (SupplyMetadata, error) {
				m, e := controlledMetadata(rec, s)
				switch name {
				case "operation":
					m.OperationID = "foreign"
				case "uri":
					m.URI = "foreign"
				case "session":
					m.SessionID = "foreign"
				case "generation":
					m.Generation++
				case "charge":
					m.EvidenceBytes++
				case "presence":
					m.ObservationPresent = false
				case "unknown-version":
					m.VersionKnown = false
				}
				return m, e
			}
			if _, err := AdmitNativeReplay(in, admit); err == nil {
				t.Fatal("foreign/inconsistent metadata accepted")
			}
		})
	}
	bad := in
	bad.Records = append([]RequestRecord(nil), in.Records...)
	bad.Records[0].EvidenceBytes++
	if _, err := AdmitNativeReplay(bad, controlledMetadata); err == nil {
		t.Fatal("compaction bypassed original charge guard")
	}
	if _, err := ReplayNative(NativeReplayInput{}); err == nil {
		t.Fatal("unadmitted input accepted")
	}
}
