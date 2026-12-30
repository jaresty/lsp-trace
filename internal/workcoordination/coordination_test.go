package workcoordination

import "testing"

func TestCoordination(t *testing.T) {
	target := "one"
	claims := []Claim[string]{{ID: "a", Worker: "worker", Request: "request", Task: "one", Target: &target, Disposition: "active"}}
	if i, e := Replay(claims, "worker", "request", &target); e != nil || i != 0 {
		t.Fatal("exact request did not replay", i, e)
	}
	if _, e := Replay(claims, "other", "request", &target); e == nil {
		t.Fatal("changed worker accepted")
	}
	if _, e := Replay(claims, "worker", "request", nil); e == nil {
		t.Fatal("changed target accepted")
	}
	if !Claimed(claims, "one") || Claimed(claims, "two") {
		t.Fatal("active task exclusion")
	}
	if _, e := Fence(claims, "a", "other", "one"); e == nil {
		t.Fatal("wrong actor fenced")
	}
	if i, e := Release(claims, "a", "worker"); e != nil || i != 0 {
		t.Fatal("release", i, e)
	}
	claims[0].Disposition = "completed"
	if i, e := Replay(claims, "worker", "request", &target); e != nil || i != 0 {
		t.Fatal("completed request reallocated")
	}
	if _, e := Fence(claims, "a", "worker", "one"); e == nil {
		t.Fatal("completed claim reused")
	}
	if _, e := Release(claims, "a", "worker"); e == nil {
		t.Fatal("completed claim released")
	}
	type response struct{ Task, Actor, Value string }
	a := response{"one", "worker", "answer"}
	same := func(a, b response) bool { return a.Task == b.Task }
	if yes, e := Retry([]response{a}, a, same); !yes || e != nil {
		t.Fatal("accepted response retry", yes, e)
	}
	changed := a
	changed.Actor = "other"
	if _, e := Retry([]response{a}, changed, same); e == nil {
		t.Fatal("changed response accepted")
	}
}
