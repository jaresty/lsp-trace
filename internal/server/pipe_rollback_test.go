package server

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestPipeAllocationRollback(t *testing.T) {
	for _, failAt := range []int{2, 3} {
		t.Run(string(rune('0'+failAt)), func(t *testing.T) {
			sentinel := errors.New("pipe allocation sentinel")
			calls := 0
			var ends []*os.File
			pipe := func() (*os.File, *os.File, error) {
				calls++
				if calls == failAt {
					return nil, nil, sentinel
				}
				r, w, e := os.Pipe()
				if e != nil {
					t.Fatal(e)
				}
				ends = append(ends, r, w)
				return r, w, nil
			}
			p, err := startWithPipeFactory(context.Background(), os.Args[0], nil, nil, pipe)
			if p != nil || !errors.Is(err, sentinel) {
				t.Fatalf("rollback error: %v", err)
			}
			if calls != failAt || len(ends) != 2*(failAt-1) {
				t.Fatal("allocation ordering")
			}
			for _, f := range ends {
				// Repeated Close checks the File's closed state directly; Stat
				// can instead return a platform-specific invalid-handle error.
				if e := f.Close(); !errors.Is(e, os.ErrClosed) {
					t.Fatalf("endpoint escaped rollback: %v", e)
				}
			}
		})
	}
}
