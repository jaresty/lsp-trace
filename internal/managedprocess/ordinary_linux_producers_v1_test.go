package managedprocess

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"testing"
	"time"
)

func TestOrdinaryLinuxCommandFrozenEmpty(t *testing.T) {
	ctx := context.Background()
	p := NewOrdinaryLinuxPreparationV1(1024)
	frozen, ok := p.FreezeSpec(Spec{Path: "/not-executed/provider", Env: []string{}}, []string{"AMBIENT=must-not-inherit"}, nil, 22)
	if !ok {
		t.Fatal("freeze")
	}
	cmd, e := commandFromSpec(ctx, frozen)
	if e != nil || cmd.Env == nil || len(cmd.Env) != 0 {
		t.Fatal("empty restored ambient inheritance", cmd, e)
	}
	// Preserve the common/Darwin legacy nil-inherit distinction; no Cmd.Start.
	inherited, e := commandFromSpec(ctx, Spec{Path: "/not-executed/provider"})
	if e != nil || inherited.Env != nil {
		t.Fatal("nil environment changed", e)
	}
	env, args := []string{"EXPLICIT=yes"}, []string{"arg"}
	explicit, e := commandFromSpec(ctx, Spec{Path: "/not-executed/provider", Env: env, Args: args})
	if e != nil {
		t.Fatal(e)
	}
	env[0] = "changed"
	args[0] = "changed"
	if !reflect.DeepEqual(explicit.Env, []string{"EXPLICIT=yes"}) || explicit.Args[1] != "arg" {
		t.Fatal("borrowed command descriptors")
	}
}
func TestOrdinaryLinuxCommandFactoryEnvironmentGuard(t *testing.T) {
	for _, mode := range []string{"empty", "nil", "substituted"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			m := &Manager{available: true, linuxCandidate: true, ordinaryLinux: true, options: Options{StderrLimit: 4096}}
			m.factory = func(context.Context, Spec) (*exec.Cmd, error) {
				cmd := &exec.Cmd{Env: []string{}}
				if mode == "nil" {
					cmd.Env = nil
				}
				if mode == "substituted" {
					cmd.Env = []string{"EVIL=yes"}
				}
				return cmd, nil
			}
			end := time.Now().Add(time.Second)
			ctx, cancel := context.WithDeadline(ctx, end)
			defer cancel()
			q, _ := QuoteOrdinaryLinuxV1(ordinaryLinuxTestRequestV1())
			ctx, e := m.OrdinaryLinuxPrepaidContextV1(ctx, m.PrivateProviderWindowProfile(), end, q)
			if e != nil {
				t.Fatal(e)
			}
			_, _, cmd, e := prepareOwnedLinuxStart(m, ctx, Spec{Env: []string{}})
			if (e == nil) != (mode == "empty") {
				t.Fatal("environment guard", mode, cmd, e)
			}
		})
	}
}

type ordinaryShortReaderV1 struct {
	reads, closes int
	requests      []int
}

func (r *ordinaryShortReaderV1) Read(p []byte) (int, error) {
	r.reads++
	r.requests = append(r.requests, len(p))
	p[0] = 'x'
	return 1, nil
}
func (r *ordinaryShortReaderV1) Close() error { r.closes++; return nil }
func TestOrdinaryLinuxStderrProducerBound(t *testing.T) {
	ctx := context.Background()
	b := &privateProviderWindow{ctx: ctx, deadline: time.Now().Add(time.Second), stderr: 65536}
	source := &ordinaryShortReaderV1{}
	retained, e := newFixedBoundedBuffer(65536)
	if e != nil {
		t.Fatal(e)
	}
	writer := &deliveryWriter{writer: retained}
	e = b.copyStderr(source, writer)
	if !errors.Is(e, ErrPrivateProviderWindow) || source.reads != 16 || source.closes != 1 || b.stderr != 0 || len(retained.bytes) != 16 {
		t.Fatal("short-read refund or extra delivery", source.reads, source.closes, len(retained.bytes), e)
	}
	for _, n := range source.requests {
		if n != 4096 {
			t.Fatal("scratch request", n)
		}
	}
	q, ok := QuoteOrdinaryLinuxV1(ordinaryLinuxTestRequestV1())
	if !ok || q.Stderr.Admissions != 17 || q.Stderr.Reads != 16 || q.Stderr.Writes != 16 || q.Stderr.Closes != 1 {
		t.Fatal("producer bound omitted", q.Stderr)
	}
}
