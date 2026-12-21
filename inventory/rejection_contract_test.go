package inventory

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestInvalidUTF8DoesNotSpendAttempt(t *testing.T) {
	o, run, path := startSample(t)
	before, err := o.Read(run, Selection{})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	task := before.Index[0].Task
	invalid := description("invalid-byte")
	invalid.Description = bytes.Replace(invalid.Description, []byte("invalid-byte"), []byte{0xff}, 1)
	if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, invalid); !errors.Is(err, ErrInvalid) {
		t.Fatal("invalid UTF8 description accepted", err)
	}
	after, err := o.Read(run, Selection{})
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("invalid UTF8 spent task or read revision", err)
	}
	now, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(stored, now) {
		t.Fatal("invalid UTF8 mutated persisted attempts", err)
	}
	item, err := firstItemRead(o, run)
	if err != nil || item.Items[0].Candidate != nil || len(o.state.Submissions) != 0 {
		t.Fatal("invalid UTF8 created candidate or submission", err)
	}
	valid := description("雪 — café 🧪")
	valid.Description = append(append([]byte(" \n\t"), valid.Description...), '\n', ' ')
	if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, valid); err != nil {
		t.Fatal(err)
	}
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	item, err = firstItemRead(o, run)
	if err != nil || !bytes.Equal(item.Items[0].Candidate.Description, valid.Description) || item.Items[0].Candidate.Revision != task.Revision {
		t.Fatal("valid Unicode bytes or unspent revision changed", err)
	}
}

func TestRejectionReadIsolationAndCancellation(t *testing.T) {
	o, run, path := startSample(t)
	first, _ := firstItemRead(o, run)
	ref := first.Items[0].Evidence.Ref
	empty, err := o.Read(run, Selection{Rejection: &ref})
	if err != nil || empty.Rejection != nil {
		t.Fatal("unrejected record", err)
	}
	unknown := EvidenceRef("unknown")
	if _, err := o.Read(run, Selection{Rejection: &unknown}); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown rejection", err)
	}
	for _, q := range []Selection{{Rejection: &ref, Index: &PageRequest{}}, {Rejection: &ref, Evidence: []EvidenceRef{ref}}, {Rejection: &ref, Coverage: &PageRequest{}}, {Rejection: &ref, Packet: &PacketRequest{Task: first.Items[0].Task}}} {
		if _, err := o.Read(run, q); !errors.Is(err, ErrInvalid) {
			t.Fatal("mixed rejection mode", err)
		}
	}
	submit := func(a Answer) Item {
		t.Helper()
		v, err := firstItemRead(o, run)
		if err != nil {
			t.Fatal(err)
		}
		task := v.Items[0].Task
		if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, a); err != nil {
			t.Fatal(err)
		}
		v, err = firstItemRead(o, run)
		if err != nil {
			t.Fatal(err)
		}
		return v.Items[0]
	}
	approved := description("approved predecessor")
	pending := submit(approved)
	submit(Answer{Actor: "reviewer", Review: &Decision{Candidate: pending.Candidate.ID, Approve: true, Reason: "approved exact predecessor"}})
	correction := description("rejected correction")
	correction.Description = append([]byte(" \n"), correction.Description...)
	pending = submit(correction)
	decision := Decision{Candidate: pending.Candidate.ID, Reason: " \ncorrect this exact attempt\t"}
	submit(Answer{Actor: "reviewer", Review: &decision})
	want := Rejection{Candidate: *pending.Candidate, Feedback: decision}
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	v, err := o.Read(run, Selection{Rejection: &ref})
	if err != nil || v.Status != "canceled" || v.Next != nil || !reflect.DeepEqual(v.Rejection, &want) {
		t.Fatal("cancel/reopen lost rejection", err)
	}
	v.Rejection.Candidate.Description[0] = '!'
	v.Rejection.Feedback.Reason = "caller mutation"
	v, err = o.Read(run, Selection{Rejection: &ref})
	if err != nil || !reflect.DeepEqual(v.Rejection, &want) {
		t.Fatal("rejection aliases owner", err)
	}
	original, err := o.Read(run, Selection{Evidence: []EvidenceRef{ref}})
	if err != nil || !bytes.Equal(original.Items[0].Reviewed.Description, approved.Description) || original.Items[0].Candidate != nil {
		t.Fatal("rejection replaced approved result", err)
	}
	if _, err := o.Read(run, Selection{Packet: &PacketRequest{Task: original.Items[0].Task}}); !errors.Is(err, ErrCanceled) {
		t.Fatal("canceled packet restriction lost", err)
	}
}
