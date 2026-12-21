//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	dr "lsp-trace/internal/describerequest"
	inv "lsp-trace/inventory"
)

func commonCollectPacket(t *testing.T, o *inv.Owner, run inv.RunID, task inv.Task) inv.Packet {
	t.Helper()
	var packet inv.Packet
	after := ""
	for {
		v, err := o.Read(run, inv.Selection{Packet: &inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: 1, After: after}}})
		if err != nil {
			t.Fatal(err)
		}
		if after == "" {
			packet = *v.Packet
			packet.Parts = nil
		}
		packet.Parts = append(packet.Parts, v.Packet.Parts...)
		after = v.Page.Next
		if after == "" {
			return packet
		}
	}
}

// The request is emitted by the native MixedFolderSelection producer in the
// existing three-file capture. Its member list, not files or the index, is the
// assignment oracle. Supplemental packet mechanics fixtures cannot replace it.
func commonCheckNativePacket(t *testing.T, o *inv.Owner, run inv.RunID, task inv.Task, want inv.Evidence) {
	t.Helper()
	raw, err := dr.MixedFolderPacket(want.Request)
	if err != nil {
		t.Fatal(err)
	}
	var native struct {
		Root    string
		Members []struct{ ID, Body string }
	}
	if err = json.Unmarshal(raw, &native); err != nil {
		t.Fatal(err)
	}
	var parts []inv.PacketPart
	var ids []string
	for _, m := range native.Members {
		ids = append(ids, m.ID)
	}
	after := ""
	for {
		v, e := o.Read(run, inv.Selection{Packet: &inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: 1, After: after}}})
		if e != nil {
			t.Fatal(e)
		}
		if v.Packet == nil || v.Packet.Task != task || v.Packet.RequestID != want.Request.RecordID || !reflect.DeepEqual(v.Packet.Members, ids) || len(v.Items) != 0 || len(v.Index) != 0 {
			t.Fatal("native packet binding/order/run isolation")
		}
		parts = append(parts, v.Packet.Parts...)
		after = v.Page.Next
		if after == "" {
			break
		}
	}
	sections := map[string][]byte{}
	for _, p := range parts {
		key := p.Section + ":" + p.MemberID
		sections[key] = append(sections[key], p.Content...)
	}
	if task.Kind == "describe" {
		if !bytes.Equal(sections["instructions:"], []byte(want.Request.Envelope.Prompt[:len(want.Request.Envelope.Prompt)-len(raw)])) {
			t.Fatal("native original instructions changed")
		}
	} else if len(sections["instructions:"]) != 0 || len(sections["review-instructions:"]) == 0 {
		t.Fatal("review instructions contaminated")
	}
	if string(sections["root:"+native.Root]) != want.Unit.Body {
		t.Fatal("native root body changed")
	}
	var original map[string]json.RawMessage
	if err = json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	var memberObjects []map[string]json.RawMessage
	if err = json.Unmarshal(original["Members"], &memberObjects); err != nil {
		t.Fatal(err)
	}
	delete(original, "Members")
	compareJSON := func(got []byte, want any) {
		t.Helper()
		rawWant, e := json.Marshal(want)
		if e != nil {
			t.Fatal(e)
		}
		var a, b any
		if json.Unmarshal(got, &a) != nil || json.Unmarshal(rawWant, &b) != nil || !reflect.DeepEqual(a, b) {
			t.Fatal("native structural context/member qualifiers changed")
		}
	}
	compareJSON(sections["manifest:"+native.Root], original)
	for i, m := range native.Members {
		delete(memberObjects[i], "Body")
		compareJSON(sections["member-info:"+m.ID], memberObjects[i])
		if string(sections["member:"+m.ID]) != m.Body {
			t.Fatalf("native selected member %s changed", m.ID)
		}
	}
	t.Logf("GREEN_NATIVE_PACKET_BRIDGE root=%s members=%d parts=%d request=%s", native.Root, len(ids), len(parts), want.Request.RecordID)
}
