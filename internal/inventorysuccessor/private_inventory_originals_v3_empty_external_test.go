//go:build darwin || linux

package inventorysuccessor_test

import (
	"bytes"
	"context"
	"encoding/json"
	app "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRetainedOriginalV3EmptyDispositionPure(t *testing.T) {
	item := `{"name":"Z","kind":12,"uri":"file:///external/z.go","range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}`
	for _, tc := range []struct {
		name, raw string
		empty     bool
	}{
		{"compact", "[]", true}, {"spaces", "[  ]", true}, {"multiline", "[\n \t\r\n]", true}, {"null", "null", true}, {"nonempty", "[{\"from\":" + item + ",\"fromRanges\":[{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":1}}]}]", false},
	} {
		t.Run(tc.name, func(t *testing.T) { retainedOriginalV3EmptyDisposition(t, tc.raw, tc.empty) })
	}
}
func retainedOriginalV3EmptyDisposition(t *testing.T, rawResult string, empty bool) {
	expectedRaw := func(method string) []byte {
		if method == "callHierarchy/outgoingCalls" {
			return []byte(strings.Replace(rawResult, "\"from\":", "\"to\":", 1))
		}
		return []byte(rawResult)
	}
	ctx := context.Background()
	directory := controlledRetainedChainDirectory(t, t.TempDir())
	root, err := publication.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"a.go", "b.go"}
	bodies := []string{"package fixture\nfunc A() { B() }\nfunc C() {}\n", "package fixture\nfunc B() {}\nfunc D() {}\n"}
	for i, n := range names {
		if err = os.WriteFile(filepath.Join(workspace, n), []byte(bodies[i]), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := controlledRetainedChainConfig(t, workspace)
	cfg.LinuxPolicy.OriginalRetention = is.InventoryOriginalRetentionPolicyV3
	store := app.DurableStore{Root: root, Directory: directory}
	status, err := store.Create(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	status, err = store.Enumerate(ctx, status.RunID, status.Head)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: workspace, Profile: "gopls", EnvironmentReference: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	var lastDeadline time.Time
	for operation := 0; operation < 2; operation++ {
		raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "inventory-run-"+status.RunID+".json", 16384)
		if err != nil {
			t.Fatal(err)
		}
		segment, member := 0, 0
		if status.Acquisition != nil {
			segment, member = status.Acquisition.Next.Segment, status.Acquisition.Next.Member
		}
		_, _, m, found, err := is.VerifyRetainedEnumerationMemberV1(ctx, root, status.RunID, raw, segment, member)
		if err != nil || !found {
			t.Fatal("member", err)
		}
		end := time.Now().Add(5 * time.Second)
		lastDeadline = end
		c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{m}, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "controlled-no-process", Dir: workspace, Env: []string{}}}}
		op, err := store.BeginLinuxPreparation(ctx, status.RunID, status.Head, end)
		if err != nil {
			t.Fatal(err)
		}
		c, err = op.Prepare(ctx, c, nil, func() []string { t.Fatal("ambient environment"); return nil })
		if err != nil {
			t.Fatal(err)
		}
		permit, c, err := op.ReserveNative(ctx)
		if err != nil {
			t.Fatal(err)
		}
		claim, err := store.JobStatus(ctx, status.RunID)
		if err != nil {
			t.Fatal(err)
		}

		result, facts := is.RetainedOriginalV3ControlledForTest(t, ctx, permit, c, "file:///external/z.go", rawResult)
		for _, v := range facts.Views {
			for _, request := range v.Requests[1:] {
				if !bytes.Equal(request.Result, expectedRaw(request.Method)) {
					t.Fatal("P2 RAW_READBACK_CHANGED", string(request.Result))
				}
			}
		}
		// Continue through commit and historical inspection even on incorrect
		// disposition, to expose the old writer/verifier agreeing on a wrong value.
		expected := "OBSERVED"
		if empty {
			expected = "OBSERVED_EMPTY"
		}
		for _, f := range facts.Families {
			if f.Family == "INCOMING" || f.Family == "OUTGOING" {
				if f.Disposition != expected {
					t.Errorf("P1 CLASSIFICATION raw=%q got=%s want=%s", rawResult, f.Disposition, expected)
				}
			}
		}
		status, err = store.CompleteRetainedAcquisition(ctx, status.RunID, claim.Head, result)
		if err != nil {
			t.Fatal("commit", err)
		}
	}
	expired, cancel := context.WithDeadline(ctx, lastDeadline)
	<-expired.Done()
	cancel()
	inspected, err := store.InspectRetainedAcquisition(ctx, status.RunID, status.Head, publication.StoredObject{})
	if err != nil {
		t.Fatal("post-expiry inspection", err)
	}
	expected := "OBSERVED"
	if empty {
		expected = "OBSERVED_EMPTY"
	}
	for _, f := range inspected.Evidence.Families {
		if f.Family != "INCOMING" && f.Family != "OUTGOING" {
			continue
		}
		if f.Disposition != expected {
			t.Errorf("P1 HISTORY_CLASSIFICATION raw=%q got=%s want=%s", rawResult, f.Disposition, expected)
		}
		b, err := publication.ReadObject(root, "inventory-retained-original-", f.Original)
		if err != nil {
			t.Fatal(err)
		}
		var envelope struct {
			Frames sessionruntime.PrivateDirectionalOriginalFramesV3
		}
		if json.Unmarshal(b, &envelope) != nil {
			t.Fatal("stored envelope")
		}
		v, ok := sessionruntime.DerivePrivateDirectionalOriginalV3(envelope.Frames)
		if !ok {
			t.Fatal("derive readback")
		}
		for _, request := range v.Requests[1:] {
			if !bytes.Equal(request.Result, expectedRaw(request.Method)) {
				t.Fatal("P2 POST_EXPIRY_RAW_CHANGED")
			}
		}
	}
	t.Logf("P1/P2 result=%q expected_disposition=%s post_expiry=true bytes_identical=true", rawResult, expected)
}
