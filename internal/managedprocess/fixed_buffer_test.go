package managedprocess

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"testing"
	"time"
)

// These tests use only memory and inert command values: no process, pipe or syscall.
func TestFixedBufferHistoricalPrefix(t *testing.T) {
	for _, limit := range []int{0, 1, 7, PrivateProviderStderrReadLimit} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			b := &boundedBuffer{limit: limit, bytes: make([]byte, 0, limit)}
			empty := b.capturePrefix()
			input := bytes.Repeat([]byte("a"), limit)
			_, _ = b.Write(input)
			full := b.capturePrefix()
			_, _ = b.Write([]byte("overflow"))
			truncated := b.capturePrefix()
			for _, sample := range []struct {
				prefix    boundedBufferPrefix
				want      []byte
				truncated bool
			}{{empty, nil, false}, {full, input, false}, {truncated, input, true}} {
				got := b.exportPrefix(sample.prefix)
				if !bytes.Equal(got.Bytes, sample.want) || got.Truncated != sample.truncated || (len(sample.want) == 0 && got.Bytes != nil) {
					t.Fatal("PREFIX_HISTORICAL: later writes changed captured prefix or truncation")
				}
				if len(got.Bytes) > 0 {
					got.Bytes[0] = 'z'
					if !bytes.Equal(b.exportPrefix(sample.prefix).Bytes, sample.want) {
						t.Fatal("PREFIX_DETACHED: caller mutation reached retained prefix")
					}
				}
			}
			if limit > 1 {
				c := &boundedBuffer{limit: limit, bytes: make([]byte, 0, limit)}
				_, _ = c.Write([]byte("a"))
				first := c.capturePrefix()
				_, _ = c.Write([]byte("b"))
				if string(c.exportPrefix(first).Bytes) != "a" {
					t.Fatal("PREFIX_LENGTH: later append entered historical export")
				}
			}
		})
	}
}

// Per-round barriers retain prefixes on both sides of the exact capacity edge.
// Between those barriers the writer, capturers and mutating exporters contend.
func TestFixedBufferConcurrentPrefix(t *testing.T) {
	const limit = 64
	b := &boundedBuffer{limit: limit, bytes: make([]byte, 0, limit)}
	start, done := make(chan struct{}), make(chan struct{})
	advance, written := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		<-start
		for i := 0; i <= limit; i++ {
			<-advance
			input := []byte{'a'}
			_, _ = b.Write(input)
			input[0] = 'z' // caller input is no longer owned by Write
			written <- struct{}{}
		}
	}()
	close(start)
	var readers sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				p := b.capturePrefix()
				x := b.exportPrefix(p)
				if len(x.Bytes) != p.length || x.Truncated != p.truncated || !bytes.Equal(x.Bytes, bytes.Repeat([]byte{'a'}, p.length)) {
					t.Error("CONCURRENT_PREFIX_COHERENT")
					return
				}
				for j := range x.Bytes {
					x.Bytes[j] = 'x'
				}
			}
		}()
	}
	for i := 0; i <= limit; i++ {
		p := b.capturePrefix() // writer is waiting for this round's permission
		advance <- struct{}{}
		<-written
		x := b.exportPrefix(p)
		if len(x.Bytes) != i || x.Truncated || !bytes.Equal(x.Bytes, bytes.Repeat([]byte{'a'}, i)) {
			t.Error("CONCURRENT_PREFIX_HISTORICAL")
		}
		for j := range x.Bytes {
			x.Bytes[j] = 'y'
		}
	}
	<-done
	close(stop)
	readers.Wait()
	p := b.capturePrefix()
	x := b.exportPrefix(p)
	if len(x.Bytes) != limit || !x.Truncated || !bytes.Equal(x.Bytes, bytes.Repeat([]byte{'a'}, limit)) {
		t.Fatal("CONCURRENT_PREFIX_RETAINED")
	}
}

func TestFixedBufferRetention(t *testing.T) {
	for _, configured := range []int{0, 1, 7, PrivateProviderStderrScratch, PrivateProviderStderrReadLimit, PrivateProviderStderrReadLimit + 1, int(^uint(0) >> 1)} {
		t.Run(fmt.Sprint(configured), func(t *testing.T) {
			// Unlimited artificial writes test the effective buffer contract, not
			// production reachability or the unchanged configured profile.
			limit := min(configured, PrivateProviderStderrReadLimit)
			b, err := newFixedBoundedBuffer(configured)
			if err != nil {
				t.Fatal(err)
			}
			if len(b.bytes) != 0 || cap(b.bytes) != limit {
				t.Errorf("FIXED_BACKING: initial len/cap = %d/%d, want 0/%d", len(b.bytes), cap(b.bytes), limit)
			}
			var backing *byte
			if cap(b.bytes) > 0 {
				backing = &b.bytes[:cap(b.bytes)][0]
			}
			var written []byte
			check := func(p []byte) {
				t.Helper()
				n, err := b.Write(p)
				if n != len(p) || err != nil {
					t.Fatalf("WRITE_CONTRACT: %d, %v", n, err)
				}
				written = append(written, p...)
				want := written
				if len(want) > limit {
					want = want[:limit]
				}
				s := b.snapshot()
				if !bytes.Equal(s.Bytes, want) || s.Truncated != (len(written) > limit) {
					t.Fatalf("RETENTION: got len=%d truncated=%v, want len=%d truncated=%v", len(s.Bytes), s.Truncated, len(want), len(written) > limit)
				}
				if len(want) == 0 && s.Bytes != nil {
					t.Fatal("SNAPSHOT_NIL: empty snapshot is nonnil")
				}
				if cap(b.bytes) != limit {
					t.Errorf("FIXED_BACKING: capacity changed to %d, want %d", cap(b.bytes), limit)
				}
				if backing != nil && &b.bytes[:cap(b.bytes)][0] != backing {
					t.Fatal("FIXED_BACKING: storage replaced")
				}
				if len(s.Bytes) > 0 {
					s.Bytes[0] ^= 0xff
					if !bytes.Equal(b.snapshot().Bytes, want) {
						t.Fatal("SNAPSHOT_ISOLATION: snapshot aliases retention")
					}
				}
			}
			check(nil)
			check([]byte{})
			// Repeated partial writes end exactly at the limit before overflowing.
			for remaining := limit; remaining > 0; {
				n := 113
				if n > remaining {
					n = remaining
				}
				p := bytes.Repeat([]byte{byte(remaining % 251)}, n)
				check(p)
				p[0] ^= 0xff
				if !bytes.Equal(b.snapshot().Bytes, written) {
					t.Fatal("INPUT_ISOLATION: retained input aliases caller")
				}
				remaining -= n
			}
			check(nil) // equality must not mark truncation
			check([]byte("overflow"))
			check([]byte("more dropped bytes"))
			check(nil)
		})
	}
}

func TestFixedBufferRejectsInvalidLimit(t *testing.T) {
	for _, limit := range []int{-1, -2} {
		b, err := newFixedBoundedBuffer(limit)
		if b != nil || err != ErrPrivateProviderWindow {
			t.Fatalf("RETENTION_VALIDATION: limit=%d buffer=%v error=%v", limit, b, err)
		}
	}
}

func TestFixedBufferCandidatePreparation(t *testing.T) {
	for _, configured := range []int{-1, 0, 1, 7, PrivateProviderStderrReadLimit, PrivateProviderStderrReadLimit + 1, int(^uint(0) >> 1)} {
		t.Run(fmt.Sprint(configured), func(t *testing.T) {
			m := &Manager{available: true, linuxCandidate: true, options: normalizedOptions(Options{StderrLimit: configured})}
			profile := m.PrivateProviderWindowProfile()
			b := &privateProviderWindow{ctx: context.Background(), manager: m, profile: profile, deadline: time.Now().Add(time.Hour), stderr: PrivateProviderStderrReadLimit}
			ctx := context.WithValue(b.ctx, privateProviderWindowKey{}, b)
			calls := 0
			inert := &exec.Cmd{}
			m.factory = func(context.Context, Spec) (*exec.Cmd, error) { calls++; return inert, nil }
			gotWindow, buffer, cmd, err := prepareOwnedLinuxStart(m, ctx, Spec{})
			if err != nil || calls != 1 || gotWindow != b || cmd != inert {
				t.Fatalf("PROFILE_ACCEPTANCE: configured=%d calls=%d error=%v", configured, calls, err)
			}
			if m.PrivateProviderWindowProfile() != profile || b.profile != profile || profile.StderrRetention != max(configured, 0) {
				t.Fatal("PROFILE_PRESERVATION: configured retention changed")
			}
			if buffer.limit != min(profile.StderrRetention, PrivateProviderStderrReadLimit) || cap(buffer.bytes) != buffer.limit {
				t.Fatal("EFFECTIVE_CAPACITY: not bounded by original read allowance")
			}
			// Exercise the actual bounded drainer with memory-only input. One byte
			// beyond the allowance must never reach either buffer, even at max-int.
			old := &boundedBuffer{limit: profile.StderrRetention}
			input := bytes.Repeat([]byte("x"), PrivateProviderStderrReadLimit+1)
			err = b.copyStderr(io.NopCloser(bytes.NewReader(input)), io.MultiWriter(old, buffer))
			if err != ErrPrivateProviderWindow {
				t.Fatalf("READ_ALLOWANCE: %v", err)
			}
			a, z := old.snapshot(), buffer.snapshot()
			if !bytes.Equal(a.Bytes, z.Bytes) || a.Truncated != z.Truncated || b.stderr != 0 {
				t.Fatal("REACHABLE_EQUIVALENCE: baseline and effective retention differ")
			}
		})
	}
}

func TestFixedBufferCandidatePreEffectGuards(t *testing.T) {
	for _, mode := range []string{"nil-context", "no-window", "cancelled", "expired", "owner", "profile", "not-candidate", "factory-error", "nil-command", "custom-stdio"} {
		t.Run(mode, func(t *testing.T) {
			m := &Manager{linuxCandidate: true, options: normalizedOptions(Options{StderrLimit: int(^uint(0) >> 1)})}
			b := &privateProviderWindow{ctx: context.Background(), manager: m, profile: m.PrivateProviderWindowProfile(), deadline: time.Now().Add(time.Hour), stderr: PrivateProviderStderrReadLimit}
			ctx := context.WithValue(b.ctx, privateProviderWindowKey{}, b)
			calls := 0
			sentinel := errors.New("inert factory refusal")
			m.factory = func(context.Context, Spec) (*exec.Cmd, error) {
				calls++
				switch mode {
				case "factory-error":
					return nil, sentinel
				case "nil-command":
					return nil, nil
				case "custom-stdio":
					return &exec.Cmd{Stderr: io.Discard}, nil
				}
				return &exec.Cmd{}, nil
			}
			wantCalls := 0
			wantErr := ErrPrivateProviderWindow
			switch mode {
			case "nil-context":
				ctx = nil
			case "no-window":
				ctx = context.Background()
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "expired":
				b.deadline = time.Now().Add(-time.Second)
			case "owner":
				b.manager = &Manager{}
			case "profile":
				b.profile.StderrRetention--
			case "not-candidate":
				m.linuxCandidate = false
				b.profile = m.PrivateProviderWindowProfile()
			case "factory-error":
				wantCalls = 1
				wantErr = sentinel
			default:
				wantCalls = 1
			}
			_, _, _, err := prepareOwnedLinuxStart(m, ctx, Spec{})
			if err != wantErr || calls != wantCalls {
				t.Fatalf("PRE_EFFECT_GUARD: calls=%d want=%d err=%v want=%v", calls, wantCalls, err, wantErr)
			}
		})
	}
}

type fixedBufferReader func([]byte) (int, error)

func (f fixedBufferReader) Read(p []byte) (int, error) { return f(p) }

func TestFixedBufferReadBudgetNoRefund(t *testing.T) {
	for _, mode := range []string{"full", "short", "zero", "eof", "error", "invalid-large", "invalid-negative", "cancel", "expired"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			b := &privateProviderWindow{ctx: ctx, deadline: time.Now().Add(time.Hour), stderr: PrivateProviderStderrReadLimit}
			if mode == "expired" {
				b.deadline = time.Now().Add(-time.Second)
			}
			calls, reserved, delivered := 0, 0, 0
			r := fixedBufferReader(func(p []byte) (int, error) {
				calls++
				reserved += len(p)
				switch mode {
				case "short":
					return 1, nil
				case "zero":
					return 0, nil
				case "eof":
					return 1, io.EOF
				case "error":
					return 1, errors.New("memory reader error")
				case "invalid-large":
					return len(p) + 1, nil
				case "invalid-negative":
					return -1, nil
				case "cancel":
					cancel()
				}
				return len(p), nil
			})
			var scratch [PrivateProviderStderrScratch]byte
			for {
				n, err := b.readStderr(r, scratch[:])
				delivered += n
				if err != nil {
					break
				}
			}
			wantCalls := 1
			if mode == "full" || mode == "short" || mode == "zero" {
				wantCalls = PrivateProviderStderrReadLimit / PrivateProviderStderrScratch
			}
			if mode == "expired" {
				wantCalls = 0
			}
			if calls != wantCalls || reserved != wantCalls*PrivateProviderStderrScratch || b.stderr != PrivateProviderStderrReadLimit-reserved || delivered > reserved {
				t.Fatalf("NO_REFUND: calls=%d reserved=%d residual=%d delivered=%d", calls, reserved, b.stderr, delivered)
			}
			if (mode == "invalid-large" || mode == "invalid-negative") && delivered != 0 {
				t.Fatal("INVALID_READ_COUNT: delivered unreserved bytes")
			}
		})
	}
}

func TestFixedBufferConcurrentReadBudget(t *testing.T) {
	b := &privateProviderWindow{ctx: context.Background(), deadline: time.Now().Add(time.Hour), stderr: PrivateProviderStderrReadLimit}
	var wg sync.WaitGroup
	var mu sync.Mutex
	delivered := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var scratch [PrivateProviderStderrScratch]byte
			r := fixedBufferReader(func(p []byte) (int, error) { return len(p), nil })
			for {
				n, err := b.readStderr(r, scratch[:])
				mu.Lock()
				delivered += n
				mu.Unlock()
				if err != nil {
					return
				}
			}
		}()
	}
	wg.Wait()
	if delivered != PrivateProviderStderrReadLimit || b.stderr != 0 {
		t.Fatalf("SHARED_READ_ALLOWANCE: delivered=%d residual=%d", delivered, b.stderr)
	}
}

func TestFixedBufferConcurrentSnapshot(t *testing.T) {
	b, err := newFixedBoundedBuffer(PrivateProviderStderrScratch)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				if n, err := b.Write([]byte("abcdefgh")); n != 8 || err != nil {
					t.Errorf("CONCURRENT_WRITE: %d %v", n, err)
					return
				}
				s := b.snapshot()
				for j, c := range s.Bytes {
					if c != "abcdefgh"[j%8] {
						t.Errorf("CONCURRENT_SNAPSHOT: incoherent byte at %d", j)
						return
					}
				}
				if len(s.Bytes) > 0 {
					s.Bytes[0] = 0
				}
			}
		}()
	}
	wg.Wait()
	s := b.snapshot()
	if len(s.Bytes) != PrivateProviderStderrScratch || !s.Truncated {
		t.Fatal("CONCURRENT_RESULT: wrong final retention")
	}
}
