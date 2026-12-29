package lsp

import "testing"

func captureCheck(t *testing.T, id string, predicate func() bool) {
	t.Helper()
	t.Run(id, func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("%s: FAIL missing observation (%v)", id, r)
			}
		}()
		if !predicate() {
			t.Fatalf("%s: FAIL", id)
		}
		t.Log(id + ": PASS")
	})
}
