package managedprocess

import (
	"context"
	"errors"
	"os"
	"os/exec"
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
			m, _ := NewForegroundSupervisor(Options{})
			m.pipe = pipe
			var cmd *exec.Cmd
			m.factory = func(ctx context.Context, s Spec) (*exec.Cmd, error) {
				cmd = exec.CommandContext(ctx, os.Args[0])
				return cmd, nil
			}
			p, obs := m.Start(context.Background(), Spec{})
			if p != nil || !errors.Is(obs.Err, sentinel) || cmd.Process != nil || cmd.ProcessState != nil {
				t.Fatalf("rollback or pre-start Wait: %+v", obs)
			}
			if calls != failAt || len(ends) != 2*(failAt-1) {
				t.Fatal("allocation ordering")
			}
			for _, f := range ends {
				if _, e := f.Stat(); !errors.Is(e, os.ErrClosed) {
					_ = f.Close()
					t.Fatalf("endpoint escaped rollback: %v", e)
				}
			}
		})
	}
}
