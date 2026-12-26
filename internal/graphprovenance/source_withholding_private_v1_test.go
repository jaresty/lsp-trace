package graphprovenance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
	"lsp-trace/sessionruntime"
)

// Same retained Census fixture semantics as coordinatorV2Fixture, with native
// paths kept separate from canonical URI identities on every host.
func coordinatorSourceFixturePrivate(t *testing.T, configure func(*acquisition.Request, string)) (acquisition.Result, string) {
	t.Helper()
	root := sourceReaderWorkspacePrivateV1(t)
	uri := fileuri.FromPath(filepath.Join(root, "a.go"))
	sourceReaderWritePrivateV1(t, filepath.Join(root, "a.go"), []byte("package p\n"))
	line, char := uint32(0), uint32(0)
	target := acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: uri, Line: &line, Character: &char}, DownDepth: 1, UpDepth: 1}
	r := acquisition.Request{RootTraversalPolicy: acquisition.CensusFrontiersV1, CompletionPolicy: acquisition.CensusEvidenceV1, Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "context", SessionID: "session", Generation: 1, PositionEncoding: "utf-16"}, Root: target, Limits: acquisition.Limits{MaxNodes: 10000, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
	alias := target
	alias.ID = "alias"
	r.RequiredTargets = []acquisition.Target{alias}
	if configure != nil {
		configure(&r, root)
	}
	client := acquisition.NewWireClient(func(_ context.Context, request acquisition.WireRequest) (json.RawMessage, error) {
		if request.Method == "textDocument/prepareCallHierarchy" {
			return json.Marshal([]lsp.CallHierarchyItem{{Name: "A", Kind: 12, URI: uri, Range: lsp.Range{End: lsp.Position{Character: 10}}, SelectionRange: lsp.Range{End: lsp.Position{Character: 1}}, Data: json.RawMessage(`{"large":9007199254740993,"uri":"file:///opaque-not-a-source.go"}`)}})
		}
		return json.RawMessage(`[]`), nil
	})
	result, err := acquisition.Acquire(context.Background(), client, r)
	if err != nil {
		t.Fatal(err)
	}
	return result, root
}

func withholdingFixturePrivateV1(t *testing.T) (acquisition.Result, SourcePolicyPrivateV1, map[string][]byte, string) {
	t.Helper()
	r, root := coordinatorSourceFixturePrivate(t, func(req *acquisition.Request, root string) {
		for _, name := range []string{"b.go", "c.go", "d.go", "e.go", "f.go", "z.go"} {
			target := req.Root
			target.ID = "extra" + name
			target.Locator.URI = fileuri.FromPath(filepath.Join(root, name))
			req.RequiredTargets = append(req.RequiredTargets, target)
		}
		target := req.Root
		target.ID = "outside"
		target.Locator.URI = "file:///outside-frozen-private.go"
		req.RequiredTargets = append(req.RequiredTargets, target)
	})
	p := SourcePolicyPrivateV1{SchemaVersion: VersionSourcePolicyPrivateV1, WorkspaceURI: fileuri.FromPath(root), SessionID: r.Request.Context.SessionID, Generation: r.Request.Context.Generation, Members: []SourceMemberPrivateV1{}}
	expected := map[string][]byte{}
	for i, name := range []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go"} {
		uri := fileuri.FromPath(filepath.Join(root, name))
		b := []byte("package p\n")
		if err := os.WriteFile(filepath.Join(root, name), b, 0600); err != nil {
			t.Fatal(err)
		}
		role := "CONTEXT_ONLY"
		if i < 4 {
			role = "NOMINATION"
		}
		p.Members = append(p.Members, SourceMemberPrivateV1{uri, sourceHashPrivateV1(b), role})
		expected[uri] = b
	}
	if err := os.WriteFile(filepath.Join(root, "z.go"), []byte("must not read"), 0600); err != nil {
		t.Fatal(err)
	}
	return r, p, expected, root
}
func TestSourceWithholdingPrivateWorkspaceURI(t *testing.T) {
	// Lexical policy admission must have the same result on all hosts, without IO.
	for _, workspace := range []string{"file:///workspace", "file:///C:/Workspace", "file:///c:/"} {
		p := SourcePolicyPrivateV1{SchemaVersion: VersionSourcePolicyPrivateV1, WorkspaceURI: workspace, SessionID: "lexical", Generation: 1}
		q := SourcePolicyPrivateV2{SchemaVersion: VersionSourcePolicyPrivateV2, WorkspaceURI: workspace, SessionID: "lexical", Generation: 1}
		for i, name := range []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go"} {
			uri := strings.TrimSuffix(workspace, "/") + "/" + name
			role := "CONTEXT_ONLY"
			if i < 4 {
				role = "NOMINATION"
			}
			hash := sourceHashPrivateV1([]byte("expected"))
			p.Members = append(p.Members, SourceMemberPrivateV1{uri, hash, role})
			q.Members = append(q.Members, SourceMemberPrivateV2{uri, hash, role})
		}
		beforeP, _ := json.Marshal(p)
		beforeQ, _ := json.Marshal(q)
		if err := p.validate(); err != nil {
			t.Fatal("V1 lexical workspace", workspace, err)
		}
		if err := q.validate(); err != nil {
			t.Fatal("V2 lexical workspace", workspace, err)
		}
		afterP, _ := json.Marshal(p)
		afterQ, _ := json.Marshal(q)
		if !bytes.Equal(beforeP, afterP) || !bytes.Equal(beforeQ, afterQ) {
			t.Fatal("policy validation rewrote identity")
		}
		for _, invalid := range []string{"file://host/workspace", "file://localhost/workspace", "file:workspace", "file:////server/share", "file:///workspace?x", "file:///workspace?", "file:///workspace#x", "file:///workspace/../other", "file:///workspace/", "file:///C:relative", "file:///a%2Fb", "file:///a%00b", "file:///a%5Cb", "relative"} {
			p.WorkspaceURI, q.WorkspaceURI = invalid, invalid
			if err := p.validate(); err == nil || err.Error() != "private six-source policy identity" {
				t.Fatal("V1 workspace grammar", invalid, err)
			}
			if err := q.validate(); err == nil || err.Error() != "private V2 source policy identity" {
				t.Fatal("V2 workspace grammar", invalid, err)
			}
		}
	}
}

func TestSourceWithholdingPrivateV1CanonicalKeyPreflight(t *testing.T) {
	r, p, expected, _ := withholdingFixturePrivateV1(t)
	raw, err := captureSourceWithholdingPrivateV1(context.Background(), r, p, expected, readSourcePrivateV1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSourceWithholdingPrivateV1(raw); err != nil {
		t.Fatal("ASSERT_PRIVATE_CANONICAL_SIX_VALID", err)
	}
	for _, tc := range []struct{ name, from, to string }{
		{"members-case", `"members":`, `"Members":`},
		{"policy-unknown", `"source_policy":{`, `"source_policy":{"unknown":[],`},
		{"member-unknown", `"members":[{`, `"members":[{"unknown":[],`},
		{"member-uri-case", `"uri":`, `"URI":`},
		{"captures-case", `"captures":`, `"Captures":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := bytes.Replace(raw, []byte(tc.from), []byte(tc.to), 1)
			if bytes.Equal(raw, bad) {
				t.Fatal("mutation did not change bytes")
			}
			if _, err := ParseSourceWithholdingPrivateV1(bad); err == nil {
				t.Fatal("ASSERT_PRIVATE_CANONICAL_KEY_REFUSAL")
			}
		})
	}
}

func TestSourceWithholdingPrivateV1Capture(t *testing.T) {
	r, p, expected, root := withholdingFixturePrivateV1(t)
	reads := map[string]int{}
	raw, err := captureSourceWithholdingPrivateV1(context.Background(), r, p, expected, func(ctx context.Context, root *sourceRootPrivateV1, name string, n int64) ([]byte, error) {
		reads[name]++
		return readSourcePrivateV1(ctx, root, name, n)
	})
	if err != nil {
		t.Fatal(err)
	}
	e, err := ParseSourceWithholdingPrivateV1(raw)
	if err != nil {
		t.Fatal(err)
	}
	if reads["z.go"] != 0 || len(reads) != 6 || e.WithheldCount != 1 || len(e.Evidence.Captures) != 9 || e.Evidence.CaptureBudget.Attempts != 6 || e.Evidence.CaptureBudget.ChargedBytes != 60 {
		t.Fatalf("ASSERT_PRIVATE_WITHHOLD_ACCOUNTING: reads=%v budget=%+v rows=%d withheld=%d", reads, e.Evidence.CaptureBudget, len(e.Evidence.Captures), e.WithheldCount)
	}
	for _, row := range e.Evidence.Captures {
		t.Logf("source row %s: %s", row.URI, row.Status)
		if row.URI == p.WorkspaceURI+"/z.go" && (row.Status != PolicyWithheldPrivateV1 || row.Content != nil || row.CanonicalReceipt != nil) {
			t.Fatal("ASSERT_PRIVATE_NO_SOURCE_CLAIM")
		}
		if row.URI == "file:///outside-frozen-private.go" {
			if row.Status != "OUTSIDE_SCOPE" || row.Path != "" || len(row.Content) != 0 || row.Supply != nil {
				t.Fatal("ASSERT_PRIVATE_WORKSPACE_DISTINCTION")
			}
			if reads["outside-frozen-private.go"] != 0 || reads[""] != 0 || e.Evidence.CaptureBudget.Attempts != 6 {
				t.Fatal("ASSERT_PRIVATE_OUTSIDE_ZERO_READS")
			}
		}
	}
	if !e.Partial || e.Accepted || e.Authority != 0 || e.ReplayAdmitted || e.SourceCompleteness != "UNKNOWN" {
		t.Fatal("ASSERT_PRIVATE_CEILINGS")
	}
	if _, err = ValidateFor(raw, Family, "v2"); err == nil {
		t.Fatal("ASSERT_OLD_V2_REJECTS_PRIVATE")
	}
	if err = ValidateV2(e.Evidence); err == nil {
		t.Fatal("ASSERT_OLD_TYPED_V2_REJECTS_PRIVATE")
	}
	if err = os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if _, err = ParseSourceWithholdingPrivateV1(raw); err != nil {
		t.Fatal("offline:", err)
	}
	e.Policy.Members[0].URI = "changed"
	e.Evidence.Captures[1].Content[0] = 'X'
	again, err := ParseSourceWithholdingPrivateV1(raw)
	if err != nil || again.Policy.Members[0].URI == "changed" || bytes.HasPrefix(again.Evidence.Captures[1].Content, []byte("X")) {
		t.Fatal("ASSERT_PRIVATE_DETACHED_OUTPUT")
	}
	t.Log("ASSERT_PRIVATE_WITHHOLD_ACCOUNTING: PASS")
}
func TestSourceWithholdingPrivateV1ClosedContract(t *testing.T) {
	r, p, expected, _ := withholdingFixturePrivateV1(t)
	raw, err := captureSourceWithholdingPrivateV1(context.Background(), r, p, expected, readSourcePrivateV1)
	if err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(*SourceWithholdingPrivateV1){
		"missing-policy":   func(e *SourceWithholdingPrivateV1) { e.Policy = SourcePolicyPrivateV1{} },
		"scope-version":    func(e *SourceWithholdingPrivateV1) { e.Policy.SchemaVersion = "v0" },
		"noncanonical-uri": func(e *SourceWithholdingPrivateV1) { e.Policy.Members[0].URI += "?x=1" },
		"reorder": func(e *SourceWithholdingPrivateV1) {
			e.Policy.Members[0], e.Policy.Members[1] = e.Policy.Members[1], e.Policy.Members[0]
		},
		"duplicate":  func(e *SourceWithholdingPrivateV1) { e.Policy.Members[1] = e.Policy.Members[0] },
		"mixed-hash": func(e *SourceWithholdingPrivateV1) { e.Policy.Members[0].SHA256 = sourceHashPrivateV1([]byte("other")) },
		"hash-case": func(e *SourceWithholdingPrivateV1) {
			e.Policy.Members[0].SHA256 = strings.ToUpper(e.Policy.Members[0].SHA256)
		},
		"outside-workspace-withheld": func(e *SourceWithholdingPrivateV1) {
			for i, r := range e.Evidence.Captures {
				if r.Status == "OUTSIDE_SCOPE" {
					e.Evidence.Captures[i] = withheldPrivateV1(e.Evidence.WorkspaceURI, r.URI)
				}
			}
		},
		"withheld-source-hash-claim": func(e *SourceWithholdingPrivateV1) {
			for i := range e.Evidence.Captures {
				if e.Evidence.Captures[i].Status == PolicyWithheldPrivateV1 {
					e.Evidence.Captures[i].CanonicalReceipt = []byte(`{"sha256":"invented"}`)
				}
			}
		},
		"policy-context": func(e *SourceWithholdingPrivateV1) { e.Policy.Generation++ },
		"missing-row": func(e *SourceWithholdingPrivateV1) {
			e.Evidence.Captures = e.Evidence.Captures[:len(e.Evidence.Captures)-1]
		},
		"charge": func(e *SourceWithholdingPrivateV1) { e.Evidence.CaptureBudget.Attempts++ },
		"count":  func(e *SourceWithholdingPrivateV1) { e.WithheldCount++ },
		"content-for-withheld": func(e *SourceWithholdingPrivateV1) {
			for i := range e.Evidence.Captures {
				if e.Evidence.Captures[i].Status == PolicyWithheldPrivateV1 {
					e.Evidence.Captures[i].Content = []byte{}
				}
			}
		},
		"unmotivated-status": func(e *SourceWithholdingPrivateV1) {
			for i := range e.Evidence.Captures {
				r := &e.Evidence.Captures[i]
				if r.Status == "READABLE" {
					*r = receiptV2(r.URI, r.Path, r.Classification, PolicyWithheldPrivateV1, nil, nil)
					break
				}
			}
		},
		"accepted":        func(e *SourceWithholdingPrivateV1) { e.Accepted = true },
		"replay":          func(e *SourceWithholdingPrivateV1) { e.ReplayAdmitted = true },
		"source-complete": func(e *SourceWithholdingPrivateV1) { e.SourceCompleteness = "COMPLETE" },
		"authority":       func(e *SourceWithholdingPrivateV1) { e.Authority = 1 },
		"partial":         func(e *SourceWithholdingPrivateV1) { e.Partial = false },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			e, err := ParseSourceWithholdingPrivateV1(raw)
			if err != nil {
				t.Fatal(err)
			}
			mutate(&e)
			bad, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = ParseSourceWithholdingPrivateV1(bad); err == nil {
				t.Fatal("ASSERT_PRIVATE_REJECT_CORRUPTION:", name)
			}
		})
	}
	for name, bad := range map[string][]byte{"duplicate-key": bytes.Replace(raw, []byte(`"accepted":false`), []byte(`"accepted":false,"accepted":false`), 1), "unknown": bytes.Replace(raw, []byte(`"accepted":false`), []byte(`"accepted":false,"unknown":0`), 1), "missing": bytes.Replace(raw, []byte(`"accepted":false,`), nil, 1), "depth": []byte(strings.Repeat("[", MaxDepthV2+1) + strings.Repeat("]", MaxDepthV2+1)), "bytes": bytes.Repeat([]byte(" "), MaxSourceWithholdingPrivateV1+1)} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseSourceWithholdingPrivateV1(bad); err == nil {
				t.Fatal("ASSERT_PRIVATE_PARSE_BOUND:", name)
			}
		})
	}
}
func TestSourceWithholdingPrivateV1ActualReadAccounting(t *testing.T) {
	r, p, expected, _ := withholdingFixturePrivateV1(t)
	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "failed-attempt-budget", true: "cancel-order"}[cancelled], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			if cancelled {
				cancel()
			}
			raw, err := captureSourceWithholdingPrivateV1(ctx, r, p, expected, func(context.Context, *sourceRootPrivateV1, string, int64) ([]byte, error) {
				calls++
				return nil, errors.New("denied")
			})
			if err != nil {
				t.Fatal(err)
			}
			e, err := ParseSourceWithholdingPrivateV1(raw)
			if err != nil {
				t.Fatal(err)
			}
			wantCalls, wantBytes := 4, MaxTotalBytes
			if cancelled {
				wantCalls, wantBytes = 0, 0
			}
			if calls != wantCalls || e.Evidence.CaptureBudget.Attempts != wantCalls || e.Evidence.CaptureBudget.ChargedBytes != wantBytes || e.WithheldCount != 1 {
				t.Fatalf("ASSERT_PRIVATE_ACTUAL_READ_CHARGE: %d %+v", calls, e.Evidence.CaptureBudget)
			}
			if !cancelled {
				count := 0
				for _, row := range e.Evidence.Captures {
					if row.Status == "BUDGET_EXCEEDED" {
						count++
					}
				}
				if count != 2 {
					t.Fatal("ASSERT_PRIVATE_BYTE_BUDGET_ORDER")
				}
			}
		})
	}
}
func TestSourceWithholdingPrivateV1PreallocationBounds(t *testing.T) {
	for _, raw := range [][]byte{
		[]byte(`{"source_policy":{"members":[null,null,null,null,null,null,null]}}`),
		[]byte(`{"evidence":{"captures":[` + strings.Repeat(`null,`, MaxRecordsV2) + `null]}}`),
	} {
		if _, err := ParseSourceWithholdingPrivateV1(raw); err == nil || err.Error() != "private source array allocation bound" {
			t.Fatalf("ASSERT_PRIVATE_PREALLOCATION_BOUND: %v", err)
		}
	}
}

// Synthetic identity fixture only: this does not mint a Manager guard/lease or
// authorize any source read. Successful original capture uses the real Manager
// fixture in censuslineagepilot. Keep self minting explicit and nonproduction.
func syntheticBoundSourceIdentityPrivateV1() *BoundSourcePrivateV1 {
	b := &BoundSourcePrivateV1{manager: &sessionruntime.Manager{}, guard: &sessionruntime.RetainedScopeGuardPrivate{}, policy: SourcePolicyPrivateV1{SessionID: "identity-fixture", Generation: 1}}
	b.self = b
	return b
}

func TestSourceWithholdingPrivateV1ExactCapabilityIdentity(t *testing.T) {
	original := syntheticBoundSourceIdentityPrivateV1()
	copied := *original
	forged := &BoundSourcePrivateV1{manager: original.manager, guard: original.guard, policy: original.policy}
	for name, b := range map[string]*BoundSourcePrivateV1{"nil": nil, "zero": {}, "forged": forged, "copied": &copied} {
		t.Run(name, func(t *testing.T) {
			reads := 0
			raw, err := captureBoundSourceWithholdingPrivateV1(context.Background(), acquisition.Result{}, b, func(context.Context, *sourceRootPrivateV1, string, int64) ([]byte, error) {
				reads++
				return nil, errors.New("identity read spy reached")
			})
			if err == nil || err.Error() != "private source bound capability required" || raw != nil || reads != 0 {
				t.Fatalf("ASSERT_PRIVATE_EXACT_IDENTITY_ZERO_READS: raw=%d err=%v reads=%d", len(raw), err, reads)
			}
		})
	}
	// Exact identity is necessary, not sufficient: the existing Manager lease
	// gate still rejects this explicitly synthetic original without any reads.
	reads := 0
	raw, err := captureBoundSourceWithholdingPrivateV1(context.Background(), acquisition.Result{}, original, func(context.Context, *sourceRootPrivateV1, string, int64) ([]byte, error) { reads++; return nil, nil })
	if err == nil || err.Error() == "private source bound capability required" || raw != nil || reads != 0 {
		t.Fatalf("ASSERT_PRIVATE_IDENTITY_RETAINS_MANAGER_GATE: %v reads=%d", err, reads)
	}
}

func TestSourceWithholdingPrivateV1CapabilityAndV2Isolation(t *testing.T) {
	r, root := coordinatorSourceFixturePrivate(t, nil)
	first, err := CaptureV2(context.Background(), r, root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CaptureV2(context.Background(), r, root)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("ASSERT_OLD_V2_BYTES")
	}
	var old EvidenceV2
	if err = json.Unmarshal(first, &old); err != nil {
		t.Fatal(err)
	}
	roundtrip, err := json.Marshal(old)
	if err != nil || !bytes.Equal(bytes.TrimSpace(first), roundtrip) {
		t.Fatal("ASSERT_OLD_V2_ROUNDTRIP_BYTES")
	}
	row := old.Captures[0]
	old.Captures[0] = receiptV2(row.URI, row.Path, row.Classification, PolicyWithheldPrivateV1, nil, nil)
	if err = ValidateV2(old); err == nil {
		t.Fatal("ASSERT_OLD_V2_UNKNOWN_STATUS")
	}
	for _, bound := range []*BoundSourcePrivateV1{nil, {}, {guard: &sessionruntime.RetainedScopeGuardPrivate{}}} {
		if _, err = CaptureSourceWithholdingPrivateV1(context.Background(), r, bound); err == nil {
			t.Fatal("ASSERT_PRIVATE_CAPABILITY_REQUIRED")
		}
	}
	if _, err = BindSourcePrivateV1(context.Background(), nil, &sessionruntime.RetainedScopeGuardPrivate{}, "session", 1, root); err == nil {
		t.Fatal("ASSERT_PRIVATE_CANNOT_FORGE_BINDING")
	}
}
