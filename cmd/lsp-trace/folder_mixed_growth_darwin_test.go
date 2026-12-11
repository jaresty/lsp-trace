//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	is "lsp-trace/internal/inventorysuccessor"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/managedprocess"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
)

// One workspace keeps URIs and the session key comparable. Each discovery uses
// new pipes and a new one-shot owner; no acquisition is replayed.
func growthOwner(t *testing.T, w string, end time.Time) (sessionruntime.PrivateDiscoveryOwnedMethods, string) {
	t.Helper()
	wire := newFolderInventoryWire(t, w)
	defer wire.Close()
	o, e := parseCensusCLIOptions([]string{"census", w, "--up-depth", "1", "--down-depth", "1"})
	if e != nil {
		t.Fatal(e)
	}
	rp, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: w, Profile: "gopls", EnvironmentReference: "cli"})
	if e != nil {
		t.Fatal(e)
	}
	c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, FolderDepths: sessionruntime.FolderMixedDepths{Enabled: true, Down: o.DownDepth, Up: o.UpDepth}, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(rp), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/never-executed/provider", Dir: w}}, NewStarter: func() (sessionruntime.Starter, error) { return terminalStarter{child: wire}, nil }}
	var files []censusacquisition.SourceFile
	for i, name := range []string{"checkout.go", "price.go"} {
		uri := []string{wire.checkout, wire.price}[i]
		files = append(files, censusacquisition.SourceFile{Path: name, URI: uri, LanguageID: "go"})
		c.Members = append(c.Members, sessionruntime.PrivateDiscoveryMember{Path: name, URI: uri, LanguageID: "go"})
	}
	obs, e := sessionruntime.RunPrivateDiscovery(context.Background(), c, censusMixedFolderDiscovery(o, files))
	if e != nil || obs.Failed {
		t.Fatalf("discovery: %v failed=%v", e, obs.Failed)
	}
	return obs.OwnedMethods, wire.checkout
}

func TestMixedFolderSelectionGrowth(t *testing.T) {
	w := provenanceSource(t)
	end := time.Now().Add(2 * time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), end)
	defer cancel()
	read := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join(w, name))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	originals := map[string][]byte{"checkout.go": read("checkout.go"), "price.go": read("price.go")}
	growth := []byte("//" + strings.Repeat("s", 1024) + "\n")
	var baseline []byte
	var baseWork int
	for _, file := range []string{"", "price.go", "checkout.go"} {
		for name, b := range originals {
			if name == file {
				b = append(bytes.Clone(b), growth...)
			}
			if e := os.WriteFile(filepath.Join(w, name), b, 0600); e != nil {
				t.Fatal(e)
			}
		}
		// Measure the same retained original on a separate owner: consumption is one-shot.
		var work int
		var staged []byte
		for _, measure := range []bool{true, false} {
			// Discovery has its own short enclosure; the separate staging context
			// above saturates the formatter's deadline field at 30 seconds.
			owner, uri := growthOwner(t, w, time.Now().Add(5*time.Second).Truncate(time.Second))
			ids, n, ok := owner.FolderSelections()
			if !ok || len(ids) != 2 {
				t.Fatal("missing two frozen selections")
			}
			b, e := cat.NewReservedCompletionStep(end, n*32, 0, 0)
			if e != nil {
				t.Fatal(e)
			}
			batch, e := sc.OpenMixedFolderBatch(ctx, owner, b)
			if e != nil {
				t.Fatal(e)
			}
			open, _ := b.Usage()
			if measure {
				matches := 0
				for i := 0; i < owner.GroupingQueryCount(); i++ {
					q, _ := owner.GroupingQuery(i)
					if q.URI != uri || q.Method != "textDocument/documentSymbol" {
						continue
					}
					matches++
					e = owner.ConsumeRetainedMethodV1(ctx, i, func(raw []byte, p sessionruntime.OwnedMethodPair) error {
						var v struct{ Supply sessionruntime.DocumentSupply }
						if e := json.Unmarshal(raw, &v); e != nil {
							return e
						}
						if !bytes.Equal(v.Supply.Content, read("checkout.go")) {
							return fmt.Errorf("selected supply differs from checkout")
						}
						work = len(raw) + len(v.Supply.Content) + len(p.Params) + len(p.Result)
						return nil
					})
					if e != nil {
						t.Fatal(e)
					}
				}
				if matches != 1 {
					t.Fatalf("matched %d selected originals", matches)
				}
				continue
			}
			root, e := publication.OpenRoot(folderInventoryTemp(t))
			if e != nil {
				t.Fatal(e)
			}
			defer root.Close()
			ref, e := sc.StageMixedFolderInput(ctx, root, strings.Repeat("a", 64), is.PartitionLeadID(0, ids[0]), ids[0], batch, b)
			if e != nil {
				t.Fatal(e)
			}
			staged, e = publication.ReadObject(root, "inventory-preparation-source-", ref)
			if e != nil {
				t.Fatal(e)
			}
			var record struct {
				Unit                 struct{ SourceDigest, URI string }
				Run, Lead, RequestID string
				Packet               json.RawMessage
			}
			if e = json.Unmarshal(staged, &record); e != nil || record.Unit.URI != uri || record.Unit.SourceDigest != fmt.Sprintf("sha256:%x", sha256.Sum256(read("checkout.go"))) {
				t.Fatal("stage did not bind selected source", e)
			}
			step, e := cat.NewReservedCompletionStep(end, 8<<20, 0, 0)
			if e != nil {
				t.Fatal(e)
			}
			ev, _, e := sc.PrepareStagedFolderInput(ctx, root, ref, record.Run, record.Lead, "interpreter", dw.HostPinsV2{}, dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 1024}, step)
			if e != nil {
				t.Fatal(e)
			}
			data, e := publication.ReadObject(root, "inventory-evidence-", ev)
			var input struct{ Request dr.Record }
			if e != nil || json.Unmarshal(data, &input) != nil || dr.ValidateRecord(input.Request) != nil || input.Request.RecordID != record.RequestID || !strings.HasSuffix(input.Request.Envelope.Prompt, string(record.Packet)) || !strings.Contains(string(record.Packet), "func price() int { return 7") || bytes.Contains(data, growth[:128]) {
				t.Fatal("staged request differs from initial identity or includes unrelated source", e)
			}
			total, _ := b.Usage()
			t.Logf("growth=%q open_charge=%d stage_including_take_charge=%d selected_work=%d staged_bytes=%d", file, open, total-open, work, len(staged))
		}
		switch file {
		case "":
			baseline, baseWork = staged, work
		case "price.go":
			// A reached member's document digest must change even when its excerpt does not.
			if work != baseWork || bytes.Equal(baseline, staged) || len(baseline) != len(staged) {
				t.Fatal("reached source revision not reflected at constant excerpt size")
			}
		case "checkout.go":
			delta := work - baseWork
			// Incremental allowance only: the callback envelope contains both
			// base64 Content and the didOpen text (one escaped newline).
			// One further traversal hashes the source; the method pair is fixed.
			g := len(growth)
			allowance := 4*((g+2)/3) + (g + 1) + g
			if delta <= 0 || delta > allowance || bytes.Equal(baseline, staged) {
				t.Fatalf("target growth: delta=%d allowance=%d identical=%v", delta, allowance, bytes.Equal(baseline, staged))
			}
			t.Logf("selected delta=%d incremental allowance=%d", delta, allowance)
		}
	}
}
