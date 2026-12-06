package inventorysuccessor

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"testing"
	"time"
)

func TestCursorProviderConstructorFailureSpendsWithoutEvidence(t *testing.T) {
	ws := t.TempDir()
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	f := censusacquisition.SourceFile{Path: "a.go", URI: "file://" + ws + "/a.go", LanguageID: "go"}
	plan, e := firstFolderPartitions(ws, []censusacquisition.SourceFile{f}, censusacquisition.Filters{})
	if e != nil {
		t.Fatal(e)
	}
	profile := NewInventoryNativeProfileV1()
	c, s, e := newFolderCursorV2(r, hashLabelV2("provider test")[7:], hashLabelV2("frozen denominator"), plan, 1, profile.Allocation)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	q, e := c.reserve(ctx, s)
	if e != nil {
		t.Fatal(e)
	}
	sel, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "test", Workspace: ws, Profile: "go", EnvironmentReference: "offline"})
	if e != nil {
		t.Fatal(e)
	}
	end := time.Now().Add(time.Second * 10)
	starts := 0
	checkSpent := func() {
		raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, c.key, 8192)
		var stored folderCursorState
		if e != nil || json.Unmarshal(raw, &stored) != nil || stored.Phase != "CLAIMED" || stored.Next != 0 || stored.Charged != profile.Allocation {
			t.Fatal("lost durable charge", e)
		}
	}
	construction := sessionruntime.PrivateDiscoveryConstruction{Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(sel), Deadline: end}, Deadline: end, Limits: profile.Limits, CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{{Path: f.Path, URI: f.URI, LanguageID: f.LanguageID}}, NewStarter: func() (sessionruntime.Starter, error) {
		starts++
		checkSpent()
		return nil, errors.New("synthetic start refusal")
	}}
	consume := func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
		t.Fatal("provider unavailable")
		return nil
	}
	for i := 0; i < 2; i++ {
		_, op, e := q.consumeDiscovery(ctx, construction, consume)
		if e == nil || op.CompletionEvidence().record != nil || starts != 1 {
			t.Fatal("unexpected execution or evidence", starts, e)
		}
	}
	checkSpent()
}
