package inventory

import (
	"bytes"
	"strings"
	"testing"
)

func TestLargeDescriptionSubmissionReopen(t *testing.T) {
	o, run, path := startSample(t)
	v, err := firstItemRead(o, run)
	if err != nil {
		t.Fatal(err)
	}
	a := description(strings.Repeat("x", 65537))
	a.Description = bytes.Replace(a.Description, []byte(`["runtime use unknown"]`), []byte(`["a","b","c","d","e","f","g","h","i"]`), 1)
	task := *v.Next
	if _, err = o.Submit(t.Context(), run, task.ID, task.Revision, a); err != nil {
		t.Fatal(err)
	}
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	v, err = firstItemRead(o, run)
	if err != nil {
		t.Fatal(err)
	}
	c := v.Items[0].Candidate
	if c == nil || !bytes.Equal(c.Description, a.Description) {
		t.Fatal("large candidate bytes lost")
	}
	task = *v.Next
	if _, err = o.Submit(t.Context(), run, task.ID, task.Revision, Answer{Actor: "independent-reviewer", Review: &Decision{Candidate: c.ID, Approve: true, Reason: "mechanics fixture"}}); err != nil {
		t.Fatal(err)
	}
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	v, err = firstItemRead(o, run)
	if err != nil {
		t.Fatal(err)
	}
	if v.Items[0].Reviewed == nil || !bytes.Equal(v.Items[0].Reviewed.Description, a.Description) {
		t.Fatal("large reviewed bytes lost")
	}
}
