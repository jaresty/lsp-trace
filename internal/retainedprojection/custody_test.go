package retainedprojection

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	gp "lsp-trace/internal/graphprovenance"
	rm "lsp-trace/internal/retainedmanifest"
	rr "lsp-trace/internal/retainedresolver"
)

func TestCustodyBindingExactPreimagesAndGraphMapping(t *testing.T) {
	a := fixture()
	a.raw = []byte("exact admitted v2 source snapshot bytes")
	a.parent.GraphV5Bytes = []byte("exact embedded graph v5 bytes")
	graphSum := sha256.Sum256(a.parent.GraphV5Bytes)
	a.parent.GraphV5Digest = "sha256:" + hex.EncodeToString(graphSum[:])
	plan, err := Select(a, Request{Target: Key{"target", "file:///target.go"}, Selections: []Key{{"a", "file:///a.go"}, {"target", "file:///target.go"}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.CustodyBinding(plan)
	if err != nil {
		t.Fatal(err)
	}
	planBytes, _ := plan.Bytes()
	captureSum, manifestSum := sha256.Sum256(a.raw), sha256.Sum256(planBytes)
	if got.Custody != RetainedCustody || got.ResolverKind != ImmutableSourceObjectIdentityV1 ||
		got.CaptureID != "sha256:"+hex.EncodeToString(captureSum[:]) || got.ManifestID != "sha256:"+hex.EncodeToString(manifestSum[:]) ||
		got.GraphDigest != a.parent.GraphV5Digest || got.GraphByteLength != uint64(len(a.parent.GraphV5Bytes)) {
		t.Fatalf("ASSERT_RETAINED_CUSTODY_EXACT_IDENTITIES: %+v", got)
	}
	again, err := a.CustodyBinding(plan)
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatalf("ASSERT_RETAINED_CUSTODY_DETERMINISTIC: %+v %v", again, err)
	}
	a2 := a
	a2.raw = append([]byte(" "), a.raw...)
	other, err := a2.CustodyBinding(plan)
	if err == nil || other != (RetainedCustodyBinding{}) {
		t.Fatalf("ASSERT_RETAINED_CUSTODY_RAW_V2_SUBSTITUTION_REJECTED: %+v %v", other, err)
	}
}

func TestNativeCustodyBindsExactManifestPreimages(t *testing.T) {
	request, root, manifest := nativeCustodyFixture(t)
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, []byte(request.Manifest), "", "  "); err != nil {
		t.Fatal(err)
	}
	originals := []string{request.Manifest, pretty.String()}
	var previous MixedResult
	for i, raw := range originals {
		request.Manifest = raw
		out, err := ProjectMixed(t.Context(), request, root, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got MixedResult
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		if got.ManifestDigest != custodyDigest([]byte(raw)) || got.Parent != manifest.Parent {
			t.Fatal("native projection lost exact manifest/parent custody")
		}
		if i > 0 && (got.ManifestDigest == previous.ManifestDigest || !reflect.DeepEqual(got.Rows, previous.Rows)) {
			t.Fatal("equivalent visible selections must retain distinct exact manifest identities")
		}
		previous = got
	}
	// A different parent reference cannot reuse the original namespace binding.
	substituted := manifest
	substituted.Parent.Object.ID = strings.Repeat("f", 64)
	raw, err := json.Marshal(substituted)
	if err != nil {
		t.Fatal(err)
	}
	request.Manifest = string(raw)
	if out, err := ProjectMixed(t.Context(), request, root, nil); err == nil || out != nil {
		t.Fatal("cross-parent manifest substitution admitted")
	}
}

func TestNativeAdmissionOwnsRawBytesAndSelectionCapability(t *testing.T) {
	request, root, _ := nativeCustodyFixture(t)
	raw := []byte(request.Manifest)
	manifest, opened, err := rm.AdmitNativeReference(t.Context(), root, raw, gp.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	resolve, err := rr.NewNativeResolution(t.Context(), root, raw, nil, rr.Dependencies{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	selected := request.Selections[0]
	first, err := resolve(selected.BindingID, selected.ObservationID)
	if err != nil {
		t.Fatal(err)
	}
	original := append([]byte(nil), first.Object.Bytes...)
	raw[0] ^= 0xff
	manifest.Bindings = nil
	opened.Record.Operations = nil
	if !gp.NativeSourceMember(opened, first.Object.Identity) {
		t.Fatal("caller mutation changed private admitted membership")
	}
	if gp.NativeSourceMember(gp.NativeOpened{Record: opened.Record, Views: opened.Views}, first.Object.Identity) {
		t.Fatal("presentation snapshots reconstructed a selection capability")
	}
	first.Object.Bytes[0] ^= 0xff
	second, err := resolve(selected.BindingID, selected.ObservationID)
	if err != nil || !bytes.Equal(second.Object.Bytes, original) {
		t.Fatal("raw/result mutation changed admitted resolution", err)
	}
}

func TestCustodyBindingRejectsForgedMutatedAndZeroInputs(t *testing.T) {
	a := fixture()
	a.raw = []byte("raw")
	a.parent.GraphV5Bytes = []byte("graph")
	sum := sha256.Sum256(a.parent.GraphV5Bytes)
	a.parent.GraphV5Digest = "sha256:" + hex.EncodeToString(sum[:])
	plan, err := Select(a, Request{Target: Key{"target", "file:///target.go"}, Selections: []Key{{"target", "file:///target.go"}, {"a", "file:///a.go"}}})
	if err != nil {
		t.Fatal(err)
	}
	for name, candidate := range map[string]Plan{
		"forged": {Ordering: plan.Ordering, Target: plan.Target, Selections: append([]Selection(nil), plan.Selections...)},
		"mutated": func() Plan {
			p := plan
			p.Selections = append([]Selection(nil), p.Selections...)
			p.Selections[0].Role = "ADDITIONAL"
			return p
		}(),
		"reordered": func() Plan {
			p := plan
			p.Selections = append([]Selection(nil), p.Selections...)
			p.Selections[0], p.Selections[1] = p.Selections[1], p.Selections[0]
			return p
		}(),
	} {
		if got, err := a.CustodyBinding(candidate); err == nil || !reflect.DeepEqual(got, RetainedCustodyBinding{}) {
			t.Fatalf("ASSERT_RETAINED_CUSTODY_REJECTS_%s: %+v %v", name, got, err)
		}
	}
	if got, err := (Admitted{}).CustodyBinding(plan); err == nil || got != (RetainedCustodyBinding{}) {
		t.Fatalf("ASSERT_RETAINED_CUSTODY_ZERO_ADMITTED: %+v %v", got, err)
	}
	if got, err := a.CustodyBinding(Plan{}); err == nil || got != (RetainedCustodyBinding{}) {
		t.Fatalf("ASSERT_RETAINED_CUSTODY_ZERO_PLAN: %+v %v", got, err)
	}
}
