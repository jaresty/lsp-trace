//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// Validate artifact bindings independently of the command's status projection.
func checkPartitionGroupEvidence(t *testing.T, store, run, logDir string, receipt, observation []byte) {
	t.Helper()
	hash := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	read := func(p string) []byte {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	object := func(prefix string, ref publication.StoredObject) []byte {
		if !ref.Valid() {
			t.Fatal("invalid object", ref)
		}
		b := read(filepath.Join(store, "durable", prefix+ref.ID+".json"))
		if len(b) != ref.Bytes || hash(b) != ref.ID {
			t.Fatal("bad object", ref)
		}
		return b
	}
	var rec struct {
		Observation string
		Receipt     publication.StoredObject
	}
	if json.Unmarshal(receipt, &rec) != nil || rec.Observation != "sha256:"+hash(observation) {
		t.Fatal("unbound observation")
	}
	var manifest struct {
		Run, Observation string
		Slots            []struct {
			Lead, Unavailable string
			Source            publication.StoredObject
		}
	}
	if json.Unmarshal(object("folder-range-receipt-", rec.Receipt), &manifest) != nil || manifest.Run != run || manifest.Observation != rec.Observation || len(manifest.Slots) != 2 {
		t.Fatal("bad partition receipt manifest", manifest)
	}
	ids := map[string]bool{}
	for i, s := range manifest.Slots {
		var original struct {
			Run, Lead, RequestID string
			Trace                json.RawMessage
			Unit                 struct{ ID, Body string }
		}
		if json.Unmarshal(object("inventory-preparation-source-", s.Source), &original) != nil || s.Unavailable != "" || original.Run != run || original.Lead != s.Lead || original.RequestID == "" || ids[original.RequestID] || original.Unit.ID != "sha256:"+hash(original.Trace) || original.Unit.Body != []string{"func LocalRun() int { return 1234567 }", "func B17() {}"}[i] {
			t.Fatal("unbound original", i, s, original.Unit)
		}
		// The fixture's definitions point outside the admitted range. The
		// existing mixed trace records that gap rather than inventing incoming calls.
		var tr struct {
			DownDepth, UpDepth             int
			IncomingStatus, OutgoingStatus string
			DefinitionGaps                 []struct{ Reason string }
			Outgoing                       []struct {
				Methods []struct{ Method, Status string }
			}
		}
		if json.Unmarshal(original.Trace, &tr) != nil || tr.UpDepth != 2 || tr.DownDepth != 2 || tr.IncomingStatus != "NOT_APPLICABLE" || tr.OutgoingStatus != "SUCCESS_NONEMPTY" || len(tr.DefinitionGaps) != 2 || len(tr.Outgoing) != 1 {
			t.Fatal("original hierarchy disposition", tr)
		}
		for _, gap := range tr.DefinitionGaps {
			if gap.Reason != "TARGET_URI_NOT_ADMITTED" {
				t.Fatal(gap)
			}
		}
		methods := tr.Outgoing[0].Methods
		if len(methods) != 2 || methods[0].Method != "textDocument/definition" || methods[0].Status != "SUCCESS_NONEMPTY" || methods[1].Method != "callHierarchy/outgoingCalls" || methods[1].Status != "SUCCESS_EMPTY" {
			t.Fatal(methods)
		}
		ids[original.RequestID] = true
	}
	grants := 0
	err := filepath.WalkDir(filepath.Join(store, "partition-"+run+"-000000"), func(p string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		b := read(p)
		var g struct {
			Schema        string
			RuntimeShares json.RawMessage
			Authorization []byte
			Binding       struct {
				Deadline time.Time
				Limits   sessionruntime.PrivateDiscoveryLimits
			}
			Tranche json.RawMessage
		}
		if json.Unmarshal(b, &g) != nil || g.Schema != "lsp-trace.partition-original-grant.v1" {
			return nil
		}
		grants++
		var a struct {
			Windows uint64          `json:"max_windows"`
			Expires int64           `json:"expires_unix_nano"`
			Ceiling json.RawMessage `json:"currency_ceiling"`
		}
		if json.Unmarshal(g.Authorization, &a) != nil || a.Windows != 1 || a.Expires <= 0 || a.Expires != g.Binding.Deadline.UnixNano() || len(g.RuntimeShares) != 0 || g.Binding.Limits != is.NewInventoryNativeProfileV1().Limits || !bytes.Equal(a.Ceiling, g.Tranche) {
			t.Fatal("invalid partition window or split tranche")
		}
		return nil
	})
	if err != nil || grants != 1 {
		t.Fatalf("original grants=%d err=%v", grants, err)
	}
	entries, e := os.ReadDir(logDir)
	if e != nil || len(entries) != 1 {
		t.Fatal("peer journals", entries, e)
	}
	var requests []peerRequest
	if json.Unmarshal(read(filepath.Join(logDir, entries[0].Name())), &requests) != nil {
		t.Fatal("invalid provider journal")
	}
	counts := map[string]int{}
	directions := map[string]map[string]bool{}
	for _, q := range requests {
		counts[q.Method]++
		if q.Method == "callHierarchy/incomingCalls" || q.Method == "callHierarchy/outgoingCalls" {
			var p struct{ Item struct{ Name string } }
			if json.Unmarshal(q.Params, &p) != nil {
				t.Fatal(q)
			}
			if directions[q.Method] == nil {
				directions[q.Method] = map[string]bool{}
			}
			directions[q.Method][p.Item.Name] = true
		}
	}
	if counts["initialize"] != 1 || counts["shutdown"] != 1 || counts["textDocument/prepareCallHierarchy"] != 35 {
		t.Fatal("provider lifecycle", counts)
	}
	m := "callHierarchy/outgoingCalls"
	if counts["textDocument/definition"] != 2 || counts[m] != 2 || !directions[m]["B17"] || !directions[m]["LocalRun"] || counts["callHierarchy/incomingCalls"] != 0 {
		t.Fatal("wrong hierarchy work for restricted definitions", directions, counts)
	}
}
