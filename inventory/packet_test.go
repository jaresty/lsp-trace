package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	dr "lsp-trace/internal/describerequest"
	reading "lsp-trace/internal/inventoryreading"
)

// Supplemental mechanics fixture. The controlled CLI test uses actual native
// capture/selection output, not this hand-authored packet.
func packetSample(t *testing.T) Batch {
	b := sample(t)
	e := &b.Evidence[0]
	e.Trace = []byte(`{"Target":"selection","Node":"root","observation":"mechanics only"}`)
	e.Unit.ID = digest(e.Trace)
	e.Ref = EvidenceRef(e.Unit.ID)
	packet := []byte(`{"Target":"selection","Root":"root","Members":[{"ID":"root","Body":"func f() {}","Gap":"","Digest":"original"},{"ID":"helper","Body":"α\nβ\n","Gap":"","Digest":"helper-original"},{"ID":"missing","Body":"","Gap":"no matching observed document supply"},{"ID":"empty","Body":"","Gap":""}],"Outgoing":[],"Incoming":null,"OutgoingStatus":"COMPLETE","IncomingStatus":"UNKNOWN"}`)
	q, err := dr.FormatMixedFolderRequest(e.Unit, packet, 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	e.Request = q
	return b
}
func packetOwner(t *testing.T) (*Owner, RunID, string) {
	b := packetSample(t)
	path := filepath.Join(t.TempDir(), "run.json")
	o, err := New(path, func(context.Context, Scope) (Batch, error) { return b, nil })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if err != nil {
		t.Fatal(err)
	}
	ready(t, o, run)
	return o, run, path
}
func readPacket(t *testing.T, o *Owner, run RunID, task Task) Packet {
	t.Helper()
	var out Packet
	after := ""
	for {
		v, err := o.Read(run, Selection{Packet: &PacketRequest{Task: task, Page: PageRequest{Size: 1, After: after}}})
		if err != nil {
			t.Fatal(err)
		}
		if v.Packet == nil || len(v.Items) != 0 || len(v.Index) != 0 || len(v.CoverageDetails) != 0 {
			t.Fatal("P4 packet mode leaked run content")
		}
		if after == "" {
			out = *v.Packet
			out.Parts = nil
		}
		out.Parts = append(out.Parts, v.Packet.Parts...)
		after = v.Page.Next
		if after == "" {
			break
		}
	}
	return out
}
func packetSections(p Packet) map[string][]byte {
	out := map[string][]byte{}
	for _, part := range p.Parts {
		key := part.Section + ":" + part.MemberID
		out[key] = append(out[key], part.Content...)
	}
	return out
}
func TestPacketNativeAssignment(t *testing.T) {
	o, run, path := packetOwner(t)
	v, _ := firstItemRead(o, run)
	task := v.Items[0].Task
	p := readPacket(t, o, run, task)
	s := packetSections(p)
	if p.Task != task || p.RequestID != v.Items[0].Evidence.Request.RecordID || p.Evidence != v.Items[0].Evidence.Ref || !reflect.DeepEqual(p.Members, []string{"root", "helper", "missing", "empty"}) {
		t.Fatal("P1 native binding/order changed")
	}
	if string(s["root:root"]) != "func f() {}" || string(s["member:helper"]) != "α\nβ\n" || !strings.Contains(string(s["instructions:"]), dr.VariantEPromptPrefix) {
		t.Fatal("P1 source/instructions changed")
	}
	statuses := map[string]string{}
	for _, part := range p.Parts {
		if part.Section == "member" {
			statuses[part.MemberID] = part.Status
		}
	}
	if statuses["missing"] != "UNAVAILABLE" || statuses["empty"] != "EMPTY" || !strings.Contains(p.Coverage, "unread") {
		t.Fatal("P4 unavailable/empty/unread distinction lost")
	}
	original, err := o.Read(run, p.AdditionalReading)
	if err != nil || !reflect.DeepEqual(original.Items[0].Evidence, v.Items[0].Evidence) {
		t.Fatal("P1 additional reading lost original evidence")
	}
	a := description("first")
	a.Description = append([]byte(" \n"), a.Description...)
	if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, a); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Read(run, Selection{Packet: &PacketRequest{Task: task}}); !errors.Is(err, ErrStale) {
		t.Fatal("P3 stale author packet", err)
	}
	v, _ = firstItemRead(o, run)
	review := v.Items[0].Task
	rp := readPacket(t, o, run, review)
	rs := packetSections(rp)
	if rp.Candidate == nil || !bytes.Equal(rs["candidate:"], a.Description) || len(rs["instructions:"]) != 0 || !bytes.HasPrefix(rs["review-instructions:"], []byte(reading.ExactCandidateReviewInstructions)) || !bytes.Equal(rs["member:helper"], s["member:helper"]) {
		t.Fatal("P2 candidate/evidence/role separation")
	}
	decision := Answer{Actor: "separate-reviewer", Review: &Decision{Candidate: rp.Candidate.ID, Approve: true, Reason: "mechanical protocol fixture"}}
	if _, err := o.Submit(t.Context(), run, review.ID, review.Revision, decision); err != nil {
		t.Fatal(err)
	}
	v, _ = firstItemRead(o, run)
	correction := v.Items[0].Task
	cp := readPacket(t, o, run, correction)
	if cp.Task.Revision != 2 || !bytes.Equal(v.Items[0].Reviewed.Description, a.Description) {
		t.Fatal("P3 correction lost predecessor")
	}
	reopened, err := Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cp, readPacket(t, reopened, run, correction)) {
		t.Fatal("P3 reopen changed packet")
	}
	if err := reopened.Cancel(run); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Read(run, Selection{Packet: &PacketRequest{Task: correction}}); !errors.Is(err, ErrCanceled) {
		t.Fatal("P3 canceled packet", err)
	}
}
func TestPacketLongContent(t *testing.T) {
	b := packetSample(t)
	e := &b.Evidence[0]
	raw, err := dr.MixedFolderPacket(e.Request)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err = json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("αβ\n", 30000)
	object["Members"].([]any)[1].(map[string]any)["Body"] = body
	raw, err = json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	e.Request, err = dr.FormatMixedFolderRequest(e.Unit, raw, 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	o, err := New(filepath.Join(t.TempDir(), "run.json"), func(context.Context, Scope) (Batch, error) { return b, nil })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if err != nil {
		t.Fatal(err)
	}
	v := ready(t, o, run)
	p := readPacket(t, o, run, v.Items[0].Task)
	got := packetSections(p)["member:helper"]
	if string(got) != body {
		t.Fatal("P4 large selected body silently shortened")
	}
	off := 0
	count := 0
	for _, part := range p.Parts {
		if part.Section == "member" && part.MemberID == "helper" {
			if part.Offset != off || part.Total != len(body) || part.SHA256 != digest([]byte(body)) || len(part.Content) > 16384 {
				t.Fatal("P1 part reference identity")
			}
			off += len(part.Content)
			count++
		}
	}
	if count < 2 {
		t.Fatal("P4 missing navigation")
	}
	p.Parts[0].Content[0] = '!'
	again := readPacket(t, o, run, v.Items[0].Task)
	if again.Parts[0].Content[0] == '!' {
		t.Fatal("P1 packet aliases owner")
	}
}

func TestPacketMalformedNativeSelection(t *testing.T) {
	b := packetSample(t)
	for _, packet := range []string{
		`{"Target":"selection","Root":"root","Members":[{"ID":"root","Body":"func f() {}"},{"ID":"root","Body":"func f() {}"}]}`,
		`{"Target":"selection","Root":"root","Members":[{"ID":"root","Body":"different"}]}`,
		`{"Target":"selection","Root":"root","Members":null}`,
		`{"Target":"selection","Root":"root","Root":"other","Members":[]}`,
		`{"Target":"wrong","Root":"root","Members":[{"ID":"root","Body":"func f() {}"}]}`,
	} {
		e := b.Evidence[0]
		q, err := dr.FormatMixedFolderRequest(e.Unit, []byte(packet), 0, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		e.Request = q
		if _, _, _, err = mixedSections(e, PacketRequest{}); !errors.Is(err, ErrInvalid) {
			t.Fatal("P1 ambiguous/inconsistent native selection accepted", err)
		}
	}
	// Unsupported native contracts remain explicit errors, never silently mapped
	// to files or reinterpreted as a mixed-folder assignment.
	e := b.Evidence[0]
	q, err := dr.FormatPrivateSourceRequestCandidate(e.Unit, 1000, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	e.Request = q
	if _, _, _, err = mixedSections(e, PacketRequest{}); !errors.Is(err, ErrInvalid) {
		t.Fatal("unsupported request mapped into assignment")
	}
}

func TestPacketSelectionGuards(t *testing.T) {
	o, run, _ := packetOwner(t)
	v, _ := firstItemRead(o, run)
	task := v.Items[0].Task
	wrong := task
	wrong.Revision++
	if _, err := o.Read(run, Selection{Packet: &PacketRequest{Task: wrong}}); !errors.Is(err, ErrStale) {
		t.Fatal("P3 wrong revision accepted", err)
	}
	for _, s := range []Selection{
		{Packet: &PacketRequest{}},
		{Packet: &PacketRequest{Task: task}, Index: &PageRequest{}},
		{Packet: &PacketRequest{Task: task, Page: PageRequest{Size: -1}}},
	} {
		if _, err := o.Read(run, s); err == nil {
			t.Fatal("P3 invalid packet selection accepted")
		}
	}
	first, err := o.Read(run, Selection{Packet: &PacketRequest{Task: task}})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Packet.Parts) != 1 || first.Page.Next == "" {
		t.Fatal("P4 default is not a small navigable part")
	}
	if _, err := o.Read(run, Selection{Index: &PageRequest{After: first.Page.Next}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("P3 cross-mode cursor", err)
	}
	if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, description("next")); err != nil {
		t.Fatal(err)
	}
	v, _ = firstItemRead(o, run)
	if _, err := o.Read(run, Selection{Packet: &PacketRequest{Task: v.Items[0].Task, Page: PageRequest{After: first.Page.Next}}}); !errors.Is(err, ErrStale) {
		t.Fatal("P3 stale continuation", err)
	}
}
