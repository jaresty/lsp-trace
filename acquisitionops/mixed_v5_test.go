package acquisitionops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
)

type omittedSiblingRuntime struct{ *v3ParityRuntime }

func (r *omittedSiblingRuntime) RoundTrip(ctx context.Context, q sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult {
	if q.Method == "textDocument/prepareCallHierarchy" && bytes.Contains(q.Params, []byte(`"line":2`)) {
		return sessionruntime.RoundTripResult{Result: json.RawMessage(`[]`)}
	}
	return r.v3ParityRuntime.RoundTrip(ctx, q)
}

func TestManagedMixedV5RetainsOmissionsAndSiblingDeclarations(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	selector, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "mixed", Workspace: root, Profile: "fake", EnvironmentReference: "hermetic"})
	if err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(root, "a.go")}).String()
	manifest := Manifest{SchemaVersion: ManifestVersion, CoordinateConvention: "zero-based-session", Root: Target{ID: "root", Locator: lspLocator(uri)}, RequiredTargets: []Target{}, Expansion: Expansion{TopmostSiblings: true}}
	input, _ := json.Marshal(Input{SessionID: "fixture", Generation: 9007199254740993, SeedManifest: manifest, OutputVersion: graphprovenance.VersionV5})
	for _, omitted := range []bool{false, true} {
		t.Run(map[bool]string{false: "declaration", true: "omission"}[omitted], func(t *testing.T) {
			base := &v3ParityRuntime{profile: runtimeprofile.Resolve(selector), uri: uri}
			var rt Runtime = base
			if omitted {
				rt = &omittedSiblingRuntime{base}
			}
			got, failure := executeTrustedV5(context.Background(), rt, operation.Request{Name: SliceV3, Input: input})
			if failure != nil {
				t.Fatal(failure)
			}
			var e graphprovenance.EvidenceV5
			if err := json.Unmarshal(got.Artifact, &e); err != nil || e.SchemaVersion != graphprovenance.VersionV5 || e.MixedAcquisition == nil {
				t.Fatalf("explicit V5 downgraded or lost carrier: %v", err)
			}
			if _, err := graphprovenance.ValidateFor(got.Artifact, graphprovenance.Family, "v5"); err != nil {
				t.Fatal(err)
			}
			var carrier graphprovenance.EvidenceV2
			if err := json.Unmarshal(e.MixedAcquisition.Bytes, &carrier); err != nil {
				t.Fatal(err)
			}
			native, err := base64.StdEncoding.DecodeString(e.GraphV5)
			if err != nil {
				t.Fatal(err)
			}
			g, err := graph.DecodeNativeV3(native)
			if err != nil {
				t.Fatal(err)
			}
			if omitted {
				if len(carrier.Acquisition.Omissions) != 1 || carrier.Acquisition.Omissions[0].Reason != acquisition.OmissionNoMatch {
					t.Fatalf("omission lost: %+v", carrier.Acquisition.Omissions)
				}
			} else {
				if len(g.SiblingCandidates) == 0 || g.SiblingCandidates[0].Declaration == nil || g.SiblingCandidates[0].Declaration.ID == g.SiblingCandidates[0].Candidate.ID {
					t.Fatal("distinct declaration lost in carrier projection")
				}
			}
		})
	}
}
