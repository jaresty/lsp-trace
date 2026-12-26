package retainedoperation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	gp "lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	rp "lsp-trace/internal/retainedprojection"
	nativefixture "lsp-trace/internal/retainedprojectiontestfixture"
	rr "lsp-trace/internal/retainedresolver"
	"lsp-trace/internal/sourceobject"
)

type countingLookup struct {
	calls  int
	object sourceobject.Object
	err    error
}

func (l *countingLookup) Get(sourceobject.Identity) (sourceobject.Object, error) {
	l.calls++
	return l.object, l.err
}

func nativeProjectionRequest(t *testing.T) (ri.MixedRequest, *publication.Root, sourceobject.Object) {
	t.Helper()
	parent, root := nativefixture.NativeFixture(t, nativefixture.MixedReferenceOptions{Notification: true})
	ref, err := publication.StoreObjectContext(t.Context(), root, gp.NativeRecordPrefix, parent)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ExportNativeReference(t.Context(), root, ref, MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := rm.CheckMetadataV2(raw)
	if err != nil {
		t.Fatal(err)
	}
	request := ri.MixedRequest{Mode: ri.MixedMode, Manifest: string(raw), Validation: "SEMANTIC", Body: "INCLUDE", Selections: []ri.MixedSelection{}}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range m.Observations {
		if o.Source == nil {
			continue
		}
		for _, b := range m.Bindings {
			if b.Range == nil {
				continue
			}
			for _, id := range b.Candidates {
				if id == o.ID {
					request.Selections = append(request.Selections, ri.MixedSelection{BindingID: b.ID, ObservationID: id})
				}
			}
		}
		if len(request.Selections) < 2 {
			request.Selections = nil
			continue
		}
		object, err := store.Get(*o.Source)
		if err != nil {
			t.Fatal(err)
		}
		return request, root, object
	}
	t.Fatal("shared native fixture lacks two selections of one source")
	return request, root, sourceobject.Object{}
}

func executeNative(t *testing.T, request ri.MixedRequest, root *publication.Root, lookup rp.Lookup) (operation.Result, *operation.Failure) {
	t.Helper()
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return NewInspectHydratedHandler(lookup)(t.Context(), operation.Request{Input: raw, ArtifactStore: root})
}

func assertNativeFailure(t *testing.T, result operation.Result, failure *operation.Failure, phase, state string) {
	t.Helper()
	var owned *Failure
	if failure == nil || failure.Code != state || !reflect.DeepEqual(result, operation.Result{}) || !errors.As(failure, &owned) || owned.Phase != phase || owned.State != state {
		t.Fatalf("non-atomic or wrongly classified failure: result=%+v failure=%v owned=%+v", result, failure, owned)
	}
	for _, d := range failure.Diagnostics {
		if len(d) > 1024 || strings.Contains(d, "/private/") || strings.Contains(d, "SQLCMDPASSWORD") || strings.Contains(d, "func A") {
			t.Fatalf("source-bearing diagnostic: %q", d)
		}
	}
}

func TestNativeProjectionBodiesDedupAndMetadata(t *testing.T) {
	request, root, object := nativeProjectionRequest(t)
	for _, tc := range []struct {
		validation, body string
		gets             int
	}{{"METADATA", "OMIT", 0}, {"SEMANTIC", "OMIT", 0}, {"SEMANTIC", "INCLUDE", 1}} {
		t.Run(tc.validation+"/"+tc.body, func(t *testing.T) {
			request.Validation, request.Body = tc.validation, tc.body
			lookup := &countingLookup{object: object}
			host := root
			if tc.validation == "METADATA" {
				host = nil
			}
			result, failure := executeNative(t, request, host, lookup)
			if failure != nil {
				t.Fatal(failure)
			}
			if result.ArtifactSchemaID != ri.MixedProjectionSchemaID || lookup.calls != tc.gets {
				t.Fatal("schema or exact-once source reads", result.ArtifactSchemaID, lookup.calls)
			}
			var wire rp.MixedResult
			if err := json.Unmarshal(result.Artifact, &wire); err != nil {
				t.Fatal(err)
			}
			if len(wire.Rows) != len(request.Selections) {
				t.Fatal("selection lost")
			}
			for _, row := range wire.Rows {
				if tc.body == "OMIT" {
					if row.Projection != nil {
						t.Fatal("OMIT returned a source projection")
					}
					continue
				}
				if row.Projection == nil || len(row.Projection.Units) == 0 {
					t.Fatal("INCLUDE did not disclose selected body")
				}
				for _, unit := range row.Projection.Units {
					if unit.Body == "" || unit.BodyDisposition != "RETURNED" || !bytes.Contains(object.Bytes, []byte(unit.Body)) {
						t.Fatal("source body differs from retained bytes")
					}
				}
			}
			if tc.body == "OMIT" && bytes.Contains(result.Artifact, []byte("func A")) {
				t.Fatal("OMIT disclosed source bytes")
			}
		})
	}
}

func TestNativeProjectionAdmissionAndSelectionBeforeSourceReads(t *testing.T) {
	base, root, object := nativeProjectionRequest(t)
	for _, tc := range []struct {
		name, code string
		mutate     func(*ri.MixedRequest)
	}{
		{"invalid-manifest", "PROJECTION_FAILED", func(r *ri.MixedRequest) { r.Manifest = `{}` }},
		{"missing-binding", string(rr.CodeEntryMissing), func(r *ri.MixedRequest) {
			r.Selections = append(append([]ri.MixedSelection(nil), r.Selections...), ri.MixedSelection{BindingID: "missing"})
		}},
		{"foreign-observation", string(rr.CodeCustodyMismatch), func(r *ri.MixedRequest) {
			r.Selections = []ri.MixedSelection{{BindingID: r.Selections[0].BindingID, ObservationID: "foreign"}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := base
			tc.mutate(&request)
			lookup := &countingLookup{object: object}
			result, failure := executeNative(t, request, root, lookup)
			assertNativeFailure(t, result, failure, "RESOLVE", tc.code)
			if lookup.calls != 0 {
				t.Fatal("source read preceded admission/selection")
			}
		})
	}
}

func TestNativeProjectionIdentityLimitsAndSafeFailures(t *testing.T) {
	base, root, object := nativeProjectionRequest(t)
	for _, name := range []string{"identity", "length", "digest", "private-error"} {
		t.Run(name, func(t *testing.T) {
			lookup := &countingLookup{object: sourceobject.Object{Identity: object.Identity, Bytes: bytes.Clone(object.Bytes)}}
			code := string(rr.CodeIdentityMismatch)
			switch name {
			case "identity":
				lookup.object.Identity.ByteLength++
			case "length":
				lookup.object.Bytes = lookup.object.Bytes[:len(lookup.object.Bytes)-1]
			case "digest":
				lookup.object.Bytes[0] ^= 1
			case "private-error":
				lookup.err = errors.New("permission denied: /private/source SQLCMDPASSWORD")
				code = string(rr.CodeResolutionFailed)
			}
			result, failure := executeNative(t, base, root, lookup)
			assertNativeFailure(t, result, failure, "RESOLVE", code)
		})
	}
	full, failure := executeNative(t, base, root, &countingLookup{object: object})
	if failure != nil {
		t.Fatal(failure)
	}
	exact := uint64(len(full.Artifact))
	request := base
	request.Limits = &ri.MixedLimits{MaxOutputBytes: &exact}
	got, failure := executeNative(t, request, root, &countingLookup{object: object})
	if failure != nil || !bytes.Equal(full.Artifact, got.Artifact) {
		t.Fatal("exact output boundary changed bytes", failure)
	}
	exact--
	got, failure = executeNative(t, request, root, &countingLookup{object: object})
	assertNativeFailure(t, got, failure, "RESOLVE", string(rr.CodeLimit))
	one := uint64(1)
	for _, limits := range []*ri.MixedLimits{{MaxSourceBytes: &one}, {MaxParentBytes: &one}} {
		request := base
		request.Limits = limits
		lookup := &countingLookup{object: object}
		got, failure := executeNative(t, request, root, lookup)
		assertNativeFailure(t, got, failure, "RESOLVE", string(rr.CodeLimit))
		if lookup.calls != 0 {
			t.Fatal("source lookup after caller limit")
		}
	}
}

func TestNativeProjectionRequiresExactHostRootAndCancellation(t *testing.T) {
	request, root, object := nativeProjectionRequest(t)
	other, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	lookup := &countingLookup{object: object}
	result, failure := executeNative(t, request, other, lookup)
	assertNativeFailure(t, result, failure, "RESOLVE", string(rr.CodeParentMissing))
	if lookup.calls != 0 {
		t.Fatal("foreign root reached source lookup")
	}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result, failure = NewInspectHydratedHandler(lookup)(ctx, operation.Request{Input: raw, ArtifactStore: root})
	assertNativeFailure(t, result, failure, "RESOLVE", "CANCELLED")
	if lookup.calls != 0 {
		t.Fatal("cancelled request reached source lookup")
	}
	if err := root.ValidatePrivate(); err != nil {
		t.Fatal("borrowed host root closed", err)
	}
}

func TestNativeInspectionRejectsAbsentUnknownAndLegacyPolicies(t *testing.T) {
	request, root, object := nativeProjectionRequest(t)
	for _, tc := range []struct {
		name   string
		change func(*ri.MixedRequest)
	}{
		{"missing-mode", func(r *ri.MixedRequest) { r.Mode = "" }},
		{"unknown-mode", func(r *ri.MixedRequest) { r.Mode = "unknown" }},
		{"missing-validation", func(r *ri.MixedRequest) { r.Validation = "" }},
		{"unknown-validation", func(r *ri.MixedRequest) { r.Validation = "unknown" }},
		{"missing-body", func(r *ri.MixedRequest) { r.Body = "" }},
		{"unknown-body", func(r *ri.MixedRequest) { r.Body = "unknown" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := request
			tc.change(&r)
			lookup := &countingLookup{object: object}
			result, failure := executeNative(t, r, root, lookup)
			assertNativeFailure(t, result, failure, "DECODE", "INVALID_REQUEST")
			if lookup.calls != 0 {
				t.Fatal("invalid intent caused source reads")
			}
		})
	}
	for _, raw := range []string{`{"input":"{\"schema_version\":\"lsp-trace.graph.v1\",\"nodes\":[],\"relations\":[]}","node_ids":[]}`, `{"mode":"RETAINED_SOURCE_PROJECTION"}`} {
		lookup := &countingLookup{object: object}
		result, failure := NewInspectHydratedHandler(lookup)(t.Context(), operation.Request{Input: []byte(raw), ArtifactStore: root})
		assertNativeFailure(t, result, failure, "DECODE", "INVALID_REQUEST")
		if lookup.calls != 0 {
			t.Fatal("legacy request caused source reads")
		}
	}
}
