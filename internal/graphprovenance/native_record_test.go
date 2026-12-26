package graphprovenance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/sessionruntime"
)

func nativeFixture(t *testing.T) (NativeCaptureInput, acquisition.Result) {
	t.Helper()
	r, workspace := mixedAcquisitionFixture(t)
	captures, err := CaptureNativePostTraversal(context.Background(), r, workspace)
	if err != nil {
		t.Fatal(err)
	}
	return NativeCaptureInput{Replay: acquisition.ReplayInput{Request: r.Request, Policy: r.Policy, Records: r.Requests, CacheStops: []acquisition.CacheQueryStop{}}, WorkspaceURI: (&url.URL{Scheme: "file", Path: workspace}).String(), Enrichment: V5Enrichment{ServerCommand: "fixture"}, Diagnostics: unavailableDiagnostics(), PostTraversal: captures}, r
}
func nativeRoot(t *testing.T) (string, *publication.Root) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = r.Close() })
	return dir, r
}
func sameNativeViews(t *testing.T, r acquisition.Result, v acquisition.SemanticViews) {
	t.Helper()
	a := struct {
		Graph                           any
		Targets                         any
		References                      any
		Definitions                     any
		Gaps                            any
		Calls                           any
		Omissions                       any
		Complete                        bool
		Nodes, Attempts, Prepares, Path int
	}{r.Graph, r.Targets, r.References, r.Definitions, r.DefinitionGaps, r.EdgeObservations, r.Omissions, r.AcquisitionComplete, r.Usage.Nodes, r.Usage.Requests, r.Usage.PrepareProbes, r.Usage.PathWork}
	b := struct {
		Graph                           any
		Targets                         any
		References                      any
		Definitions                     any
		Gaps                            any
		Calls                           any
		Omissions                       any
		Complete                        bool
		Nodes, Attempts, Prepares, Path int
	}{v.Graph, v.Targets, v.References, v.Definitions, v.DefinitionGaps, v.EdgeObservations, v.Omissions, v.AcquisitionComplete, v.Nodes, v.Attempts, v.PrepareProbes, v.PathWork}
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	if !bytes.Equal(left, right) || !reflect.DeepEqual(r.Graph.SiblingCandidates, v.Graph.SiblingCandidates) {
		t.Fatal("native semantic view mismatch", string(left), string(right))
	}
}
func TestNativeRecordRoundtrip(t *testing.T) {
	in, want := nativeFixture(t)
	_, root := nativeRoot(t)
	in.SeedSpec = []byte(`{"schema_version":"lsp-trace.seeds.v2","coordinate_convention":"one-based","seeds":[{"type":"position","label":"seed","path":"a.go","line":1,"column":1}]}`)
	parent, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := publication.ReadObjectExactContext(context.Background(), root, nativeRecordPrefix, parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{`"before"`, `"evidence_bytes"`, `"graph_v5"`, `"canonical_receipt"`, `"acquisition"`, `graph-provenance.v2`} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatal("legacy/report/charge in native parent", forbidden)
		}
	}
	gets := map[string]int{}
	opened, err := OpenNativeRecord(context.Background(), root, parent, NativeRetentionLimits{}, func(role NativeObjectRole, id sourceobject.Identity) {
		if role == NativeSourceBody {
			t.Fatal("semantic source-body Get")
		}
		gets[string(role)+id.Digest]++
	})
	if err != nil {
		t.Fatal(err)
	}
	sameNativeViews(t, want, opened.Views)
	if !bytes.Equal(opened.SeedSpec, in.SeedSpec) {
		t.Fatal("exact seed bytes lost")
	}
	expected := map[string]bool{}
	for _, o := range opened.Record.Operations {
		if o.Protocol != nil {
			expected[string(NativeProtocol)+o.Protocol.Identity.Digest] = true
		}
	}
	expected[string(NativeSeed)+opened.Record.Seed.Identity.Digest] = true
	if len(gets) != len(expected) {
		t.Fatal("protocol Get set differs", gets, expected)
	}
	for k := range expected {
		if gets[k] != 1 {
			t.Fatal("protocol Get not deduplicated", k, gets[k])
		}
	}
	for _, o := range opened.Record.Operations {
		if s := o.Observation.Source; s != nil && s.Content != nil {
			object, e := ResolveNativeSource(context.Background(), root, opened, *s.Content, NativeRetentionLimits{})
			if e != nil || object.Identity != *s.Content {
				t.Fatal("selected source integrity", e)
			}
			break
		}
	}
}

func TestNativeRecordFreshProcess(t *testing.T) {
	if dir := os.Getenv("LSP_NATIVE_RECORD_TEST_ROOT"); dir != "" {
		root, err := publication.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		var ref publication.StoredObject
		if err = json.Unmarshal([]byte(os.Getenv("LSP_NATIVE_RECORD_TEST_REF")), &ref); err != nil {
			t.Fatal(err)
		}
		got, err := OpenNativeRecord(context.Background(), root, ref, NativeRetentionLimits{}, func(role NativeObjectRole, _ sourceobject.Identity) {
			if role == NativeSourceBody {
				t.Fatal("source Get in fresh process")
			}
		})
		if err != nil || len(got.Views.Definitions) == 0 || len(got.Views.References) == 0 || len(got.Views.DefinitionGaps) == 0 || len(got.Views.Graph.SiblingCandidates) == 0 {
			t.Fatal("fresh semantic reopen", err)
		}
		return
	}
	in, _ := nativeFixture(t)
	dir, root := nativeRoot(t)
	ref, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	encodedRecord, err := publication.ReadObjectExactContext(context.Background(), root, nativeRecordPrefix, ref)
	if err != nil {
		t.Fatal(err)
	}
	var record NativeRecord
	if err = json.Unmarshal(encodedRecord, &record); err != nil {
		t.Fatal(err)
	}
	sources := map[sourceobject.Identity]bool{}
	protocols := map[sourceobject.Identity]bool{}
	for _, o := range record.Operations {
		if o.Protocol != nil {
			protocols[o.Protocol.Identity] = true
		}
		if s := o.Observation.Source; s != nil && s.Content != nil {
			sources[*s.Content] = true
		}
	}
	for _, p := range record.PostTraversal {
		if p.Content != nil {
			sources[p.Content.Identity] = true
		}
	}
	for id := range sources {
		if !protocols[id] {
			if err = os.Remove(filepath.Join(dir, strings.TrimPrefix(id.Digest, "sha256:"))); err != nil {
				t.Fatal(err)
			}
		}
	}
	workspace, err := mixedWorkspaceV5(in.WorkspaceURI)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(workspace, "a.go")); err != nil {
		t.Fatal(err)
	}
	if err = root.Close(); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ref)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestNativeRecordFreshProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "LSP_NATIVE_RECORD_TEST_ROOT="+dir, "LSP_NATIVE_RECORD_TEST_REF="+string(raw))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fresh process: %v\n%s", err, output)
	}
}

func TestNativeRecordMalformed(t *testing.T) {
	in, _ := nativeFixture(t)
	_, root := nativeRoot(t)
	ref, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := publication.ReadObjectExactContext(context.Background(), root, nativeRecordPrefix, ref)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"missing", "duplicate", "unknown", "case", "number", "role", "method", "id", "source-version", "source-length", "source-context", "charges"} {
		t.Run(name, func(t *testing.T) {
			changed := bytes.Clone(raw)
			switch name {
			case "missing":
				changed = bytes.Replace(changed, []byte(`"format":"`+NativeRecordFormat+`",`), nil, 1)
			case "duplicate":
				changed = append([]byte(`{"format":"`+NativeRecordFormat+`",`), changed[1:]...)
			case "unknown":
				changed = append([]byte(`{"unexpected":0,`), changed[1:]...)
			case "case":
				changed = bytes.Replace(changed, []byte(`"format"`), []byte(`"FORMAT"`), 1)
			case "number":
				changed = bytes.Replace(changed, []byte(`"generation":1`), []byte(`"generation":1.5`), 1)
			case "charges":
				changed = append([]byte(`{"evidence_bytes":5,`), changed[1:]...)
			default:
				var r NativeRecord
				if err := json.Unmarshal(raw, &r); err != nil {
					t.Fatal(err)
				}
				switch name {
				case "role":
					for i := range r.Operations {
						if r.Operations[i].Protocol != nil {
							r.Operations[i].Protocol.Role = NativeSourceBody
							break
						}
					}
				case "method":
					r.Operations[0].Observation.Method = "unknown"
				case "id":
					r.Operations[0].Observation.ID = "request-999999"
				case "source-version":
					for i := range r.Operations {
						if s := r.Operations[i].Observation.Source; s != nil {
							s.Version = nil
							break
						}
					}
				case "source-length":
					for i := range r.Operations {
						if s := r.Operations[i].Observation.Source; s != nil && s.Content != nil {
							s.Content.ByteLength = ^uint64(0)
							break
						}
					}
				case "source-context":
					for i := range r.Operations {
						if s := r.Operations[i].Observation.Source; s != nil {
							s.Generation++
							break
						}
					}
				}
				changed, _ = json.Marshal(r)
			}
			invalid, err := publication.StoreObjectContext(context.Background(), root, nativeRecordPrefix, changed)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = OpenNativeRecord(context.Background(), root, invalid, NativeRetentionLimits{}, nil); err == nil {
				t.Fatal("invalid native record accepted")
			}
		})
	}
}

func TestNativeRecordMissingObjectsAndAliasRoles(t *testing.T) {
	for _, mode := range []string{"source", "protocol-missing", "protocol-corrupt", "alias"} {
		t.Run(mode, func(t *testing.T) {
			in, _ := nativeFixture(t)
			if mode == "alias" {
				rewriteNativeSupplyBodies(t, &in, []byte(`[]`))
			}
			dir, root := nativeRoot(t)
			ref, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
			if err != nil {
				t.Fatal(err)
			}
			opened, err := OpenNativeRecord(context.Background(), root, ref, NativeRetentionLimits{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var sourceID, protocolID sourceobject.Identity
			for _, o := range opened.Record.Operations {
				if o.Observation.Source != nil && o.Observation.Source.Content != nil {
					sourceID = *o.Observation.Source.Content
				}
				if o.Protocol != nil {
					protocolID = o.Protocol.Identity
				}
			}
			if mode == "alias" {
				found := false
				for _, o := range opened.Record.Operations {
					found = found || o.Protocol != nil && o.Protocol.Identity == sourceID
				}
				if !found {
					t.Fatal("fixture lacks shared source/protocol identity")
				}
			}
			id := protocolID
			if mode == "source" {
				id = sourceID
			}
			if mode != "alias" {
				path := filepath.Join(dir, strings.TrimPrefix(id.Digest, "sha256:"))
				if mode == "protocol-corrupt" {
					err = os.WriteFile(path, []byte("corrupt"), 0600)
				} else {
					err = os.Remove(path)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			got, err := OpenNativeRecord(context.Background(), root, ref, NativeRetentionLimits{}, func(role NativeObjectRole, _ sourceobject.Identity) {
				if role == NativeSourceBody {
					t.Fatal("source role fetched")
				}
			})
			if strings.HasPrefix(mode, "protocol-") {
				if err == nil {
					t.Fatal("missing/corrupt protocol accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode == "source" {
				if _, err = ResolveNativeSource(context.Background(), root, got, sourceID, NativeRetentionLimits{}); err == nil {
					t.Fatal("missing selected source accepted")
				}
			}
		})
	}
}

func rewriteNativeSupplyBodies(t *testing.T, in *NativeCaptureInput, body []byte) {
	t.Helper()
	in.Replay.Records = append([]acquisition.RequestRecord(nil), in.Replay.Records...)
	delta := 0
	for i := range in.Replay.Records {
		r := &in.Replay.Records[i]
		r.Before.EvidenceBytes += delta
		if r.Method != "source/prepareDocument" || r.Outcome != "SUCCESS" {
			continue
		}
		var s acquisition.Supply
		var d sessionruntime.DocumentSupply
		if err := json.Unmarshal(r.Response, &s); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(s.Observation, &d); err != nil {
			t.Fatal(err)
		}
		d.Content = bytes.Clone(body)
		if d.Method != "textDocument/didOpen" {
			t.Fatal("fixture needs didOpen")
		}
		d.Params, _ = json.Marshal(map[string]any{"textDocument": map[string]any{"uri": s.URI, "languageId": "go", "version": d.DocumentVersion, "text": string(body)}})
		s.Observation, _ = json.Marshal(d)
		raw, _ := json.Marshal(s)
		change := len(raw) - len(r.Response)
		r.Response = raw
		r.EvidenceBytes += change
		delta += change
	}
	// These are independently admitted prior post-traversal observations; they
	// need not equal supplied content and are not silently reclassified.
}

func TestNativeRecordPublicationCancellationAndOptions(t *testing.T) {
	for _, mode := range []string{"zero-policy", "parent-limit", "protocol-limit", "source-limit", "pre-cancel", "after-source", "after-protocol", "after-parent"} {
		t.Run(mode, func(t *testing.T) {
			in, _ := nativeFixture(t)
			dir, root := nativeRoot(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			limits := NativeRetentionLimits{}
			if mode == "zero-policy" {
				v := uint64(0)
				limits.MaxParentBytes = &v
			}
			one := uint64(1)
			switch mode {
			case "parent-limit":
				limits.MaxParentBytes = &one
			case "protocol-limit":
				limits.MaxProtocolBytes = &one
			case "source-limit":
				limits.MaxSourceBytes = &one
			}
			if mode == "pre-cancel" {
				cancel()
			}
			hook := func(role NativeObjectRole) {
				if mode == "after-source" && role == NativeSourceBody || mode == "after-protocol" && role == NativeProtocol || mode == "after-parent" && role == "NATIVE_PARENT" {
					cancel()
				}
			}
			ref, err := captureNativeRecord(ctx, root, in, limits, hook)
			if err == nil || ref.Valid() {
				t.Fatal("invalid/cancelled publication succeeded", ref, err)
			}
			entries, e := os.ReadDir(dir)
			if e != nil {
				t.Fatal(e)
			}
			if mode == "zero-policy" || mode == "pre-cancel" || strings.HasSuffix(mode, "-limit") {
				if len(entries) != 0 {
					t.Fatal("preflight published objects")
				}
			} else if len(entries) == 0 {
				t.Fatal("controlled post-write cancellation did not leave immutable evidence")
			}
			if err = root.ValidatePrivate(); err != nil {
				t.Fatal("borrowed host root closed", err)
			}
		})
	}
}

func TestNativeRecordEncodingChargesNotAuthority(t *testing.T) {
	in, _ := nativeFixture(t)
	_, root := nativeRoot(t)
	first, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	in.Replay.Records = append([]acquisition.RequestRecord(nil), in.Replay.Records...)
	changed := false
	for i, r := range in.Replay.Records {
		if r.Method != "source/prepareDocument" || r.Outcome != "SUCCESS" {
			continue
		}
		var s acquisition.Supply
		var d sessionruntime.DocumentSupply
		_ = json.Unmarshal(r.Response, &s)
		_ = json.Unmarshal(s.Observation, &d)
		d.Params = bytes.Replace(d.Params, []byte("func A"), []byte(`\u0066unc A`), 1)
		s.Observation, _ = json.Marshal(d)
		raw, _ := json.Marshal(s)
		delta := len(raw) - len(r.Response)
		if delta == 0 {
			t.Fatal("missing encoding counterfactual")
		}
		in.Replay.Records[i].Response = raw
		in.Replay.Records[i].EvidenceBytes += delta
		for j := i + 1; j < len(in.Replay.Records); j++ {
			in.Replay.Records[j].Before.EvidenceBytes += delta
		}
		changed = true
		break
	}
	second, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if !changed || first != second {
		t.Fatal("historical source encoding affected native identity", fmt.Sprint(first, second))
	}
}
