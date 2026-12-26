package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	inv "lsp-trace/inventory"
)

func currentRetainedBatch(t *testing.T) (inv.Scope, inv.Batch) {
	t.Helper()
	raw, err := os.ReadFile("testdata/inventory-provider-record.json")
	if err != nil {
		t.Fatal(err)
	}
	scope, batch, err := inv.RetainedBatch(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return scope, batch
}

func TestCurrentRetainedProviderBridge(t *testing.T) {
	scope, batch := currentRetainedBatch(t)
	if batch.Source == nil {
		t.Fatal("missing original provider record")
	}
	direct, err := inv.SourceBatch(t.Context(), *batch.Source)
	if err != nil || !reflect.DeepEqual(batch, direct) {
		t.Fatal("retained startup diverged from shared source projection", err)
	}
	if _, err := os.Stat(batch.Source.Scope.Workspace); !os.IsNotExist(err) {
		t.Fatal("original workspace must be unavailable", err)
	}
	path := filepath.Join(t.TempDir(), "run.json")
	o, err := inv.NewRetained(path, func(context.Context, inv.Scope) (inv.Batch, error) { return batch, nil })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), scope)
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(5 * time.Second)
	var task inv.Task
	for {
		v, err := o.Read(run, inv.Selection{})
		if err != nil {
			t.Fatal(err)
		}
		if v.Status == "ready" {
			task = v.Index[0].Task
			break
		}
		if v.Status != "acquiring" || time.Now().After(until) {
			t.Fatal(v.Status, v.Failure)
		}
		runtime.Gosched()
	}
	var evidence inv.Evidence
	for _, e := range batch.Evidence {
		if e.Ref == task.Evidence {
			evidence = e
		}
	}
	if evidence.Ref == "" {
		t.Fatal("missing original task evidence")
	}
	read := func(owner *inv.Owner) map[string][]byte {
		t.Helper()
		q := inv.PacketRequest{Task: task, Members: []string{evidence.Unit.InputID}, Page: inv.PageRequest{Size: 1}}
		out := map[string][]byte{}
		for {
			v, err := owner.Read(run, inv.Selection{Packet: &q})
			if err != nil {
				t.Fatal(err)
			}
			if len(v.Packet.Parts) != 1 || len(v.Packet.Members) != 2 || v.Packet.SourceReading == nil {
				t.Fatal("selected packet lost full membership/source link")
			}
			for _, part := range v.Packet.Parts {
				if (part.Section == "member" || part.Section == "member-info") && part.MemberID != evidence.Unit.InputID {
					t.Fatal("unselected member delivered")
				}
				key := part.Section + ":" + part.MemberID
				out[key] = append(out[key], part.Content...)
			}
			q.Page.After = v.Page.Next
			if q.Page.After == "" {
				break
			}
		}
		if !bytes.Equal(out["root:"+evidence.Unit.InputID], []byte(evidence.Unit.Body)) || !bytes.Equal(out["member:"+evidence.Unit.InputID], []byte(evidence.Unit.Body)) {
			t.Fatal("selected source bytes changed")
		}
		return out
	}
	original := read(o)
	for _, q := range []inv.PacketRequest{
		{Task: task, Members: []string{"not-a-member"}},
		{Task: task, Sections: []inv.PacketSelection{{Section: "root", MemberID: "not-a-member"}}},
	} {
		if _, err := o.Read(run, inv.Selection{Packet: &q}); err == nil {
			t.Fatal("foreign selection accepted")
		}
	}
	o, err = inv.Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original, read(o)) {
		t.Fatal("offline reopen changed selected parts")
	}
	v, err := o.Read(run, inv.Selection{Structure: true})
	if err != nil || !reflect.DeepEqual(v.Source, batch.Source) || !bytes.Equal(v.Structure.Proposal, batch.Structure.Proposal) {
		t.Fatal("offline source/structural evidence drift", err)
	}
	originalEvidence, err := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{evidence.Ref}})
	if err != nil || len(originalEvidence.Items) != 1 || !reflect.DeepEqual(originalEvidence.Items[0].Evidence, evidence) {
		t.Fatal("original assignment drift", err)
	}
}
