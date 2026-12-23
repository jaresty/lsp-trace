package managedprocess

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

var ErrPrivateProviderWindow = errors.New("managedprocess: private provider window unavailable")

// Fixed maxima are prepaid before constructing a backend. Profiles below quote
// the actual owner; these constants confer no process or funding authority.
const PrivateProviderStderrReadLimit = 64 << 10
const PrivateProviderStderrScratch = 4096
const PrivateProviderCensusReadLimit = 4096

// PrivateProviderWindowProfile is a read-only quote of this exact backend. It
// grants no process, containment, funding, or production authority.
type PrivateProviderWindowProfile struct {
	owner                                           *Manager
	Available, Foreground                           bool
	OrdinaryLinux                                   bool
	LinuxOwnedGroupCandidate                        bool // comparable quote only; not admission
	StderrRetention                                 int
	StderrReadLimit, StderrScratch, CensusReadLimit int
	GracePeriod                                     time.Duration
}

func (m *Manager) PrivateProviderWindowProfile() PrivateProviderWindowProfile {
	if m == nil {
		return PrivateProviderWindowProfile{}
	}
	return PrivateProviderWindowProfile{owner: m, Available: m.available, Foreground: m.foreground, OrdinaryLinux: m.ordinaryLinux, LinuxOwnedGroupCandidate: m.linuxCandidate, StderrRetention: m.options.StderrLimit, StderrReadLimit: PrivateProviderStderrReadLimit, StderrScratch: PrivateProviderStderrScratch, CensusReadLimit: PrivateProviderCensusReadLimit, GracePeriod: m.options.GracePeriod}
}

// DarwinHelperEvidence describes the latest invocation to enter this bound window,
// not whether the cleanup join evaluated its child predicate.
type DarwinHelperEvidence struct {
	Disposition       string `json:"disposition,omitempty"`
	DeadlineAvailable bool   `json:"deadline_available"`
	RemainingNS       int64  `json:"remaining_ns,omitempty"`
}

func DarwinHelperSnapshot(ctx context.Context) DarwinHelperEvidence {
	b := privateProviderWindowFrom(ctx)
	if b == nil {
		return DarwinHelperEvidence{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.helper == nil {
		if b.profile.Foreground {
			return DarwinHelperEvidence{Disposition: "not_entered_at_snapshot"}
		}
		return DarwinHelperEvidence{}
	}
	return *b.helper
}

func (b *privateProviderWindow) helperState(h *DarwinHelperEvidence, state string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	h.Disposition = state
}

type privateProviderWindowKey struct{}
type privateProviderWindow struct {
	ctx                                                                context.Context
	manager                                                            *Manager
	profile                                                            PrivateProviderWindowProfile
	deadline                                                           time.Time
	mu                                                                 sync.Mutex
	stderr, censusBytes, censusLines, censusMembers, censusInvocations int
	// Candidate engine only: no launch admission or census dispatch uses it yet.
	linuxCensus *linuxCensusEngine
	helper      *DarwinHelperEvidence
	// Closed V1 export coordinates share this owner's mutex and lifetime.
	// They are not a replacement or reinterpretation of census/resource costs.
	exports              linuxExportAllowanceV1
	ordinaryQuote        OrdinaryLinuxQuoteV1
	ordinaryCleanup      ReapExportGrantV1
	ordinaryCleanupTaken bool
}

// PrivateProviderWindowContext binds the actual backend before command creation.
// Cleanup never renews this allowance. Unavailable or mismatched owners refuse pre-effect.
func (m *Manager) PrivateProviderWindowContext(ctx context.Context, p PrivateProviderWindowProfile, deadline time.Time) (context.Context, error) {
	if ctx == nil || ctx.Err() != nil || p != m.PrivateProviderWindowProfile() || !p.Available || !p.Foreground || !deadline.IsZero() && !time.Now().Before(deadline) {
		return nil, ErrPrivateProviderWindow
	}
	if b := privateProviderWindowFrom(ctx); b != nil {
		if b.manager != m || b.profile != p || !b.deadline.Equal(deadline) {
			return nil, ErrPrivateProviderWindow
		}
		return ctx, nil
	}
	return context.WithValue(ctx, privateProviderWindowKey{}, &privateProviderWindow{ctx: ctx, manager: m, profile: p, deadline: deadline, stderr: PrivateProviderStderrReadLimit, censusBytes: PrivateProviderCensusReadLimit, censusLines: 128, censusMembers: 64, censusInvocations: 2}), nil
}
func privateProviderWindowFrom(ctx context.Context) *privateProviderWindow {
	if ctx == nil {
		return nil
	}
	b, _ := ctx.Value(privateProviderWindowKey{}).(*privateProviderWindow)
	return b
}
func (b *privateProviderWindow) valid(m *Manager) bool {
	return b != nil && b.manager == m && b.profile == m.PrivateProviderWindowProfile() && b.ctx.Err() == nil && (b.deadline.IsZero() || time.Now().Before(b.deadline))
}

// PrivateProviderWindowReadStderr exposes the same pre-read admission used by
// the production drainer. It reads only the caller-owned reader/buffer; it starts
// no process and exposes no retained process content, reset, or window authority.
func (m *Manager) PrivateProviderWindowReadStderr(ctx context.Context, p PrivateProviderWindowProfile, deadline time.Time, src io.Reader, dst []byte) (int, error) {
	if ctx == nil || ctx.Err() != nil || src == nil || p != m.PrivateProviderWindowProfile() {
		return 0, ErrPrivateProviderWindow
	}
	b := privateProviderWindowFrom(ctx)
	if !b.valid(m) || b.profile != p || !b.deadline.Equal(deadline) {
		return 0, ErrPrivateProviderWindow
	}
	return b.readStderr(src, dst)
}
func (b *privateProviderWindow) readStderr(src io.Reader, dst []byte) (int, error) {
	var cause string
	return b.readStderrObserved(src, dst, &cause)
}

func (b *privateProviderWindow) readStderrObserved(src io.Reader, dst []byte, cause *string) (int, error) {
	b.mu.Lock()
	n := len(dst)
	if n > PrivateProviderStderrScratch {
		n = PrivateProviderStderrScratch
	}
	if n > b.stderr {
		n = b.stderr
	}
	if !b.deadline.IsZero() && !time.Now().Before(b.deadline) || b.ctx.Err() != nil {
		n = 0
		*cause = "unknown"
	} else if n == 0 && len(dst) > 0 {
		*cause = "reader_admission_denied"
	}
	b.stderr -= n
	b.mu.Unlock()
	if n == 0 {
		return 0, ErrPrivateProviderWindow
	}
	got, e := src.Read(dst[:n])
	if got < 0 || got > n {
		*cause = "unknown"
		return 0, ErrPrivateProviderWindow
	}
	if e != nil {
		if errors.Is(e, io.EOF) {
			return got, io.EOF
		}
		*cause = "unknown"
		if errors.Is(e, os.ErrClosed) || errors.Is(e, io.ErrClosedPipe) {
			*cause = "reader_closed"
		}
		return got, ErrPrivateProviderWindow
	}
	return got, nil
}

// copyStderr clips before every pipe read, reserves before delivery, and never
// refunds ambiguous/short reads. Its sole join belongs to Process.reap.
func (b *privateProviderWindow) copyStderr(src io.ReadCloser, dst io.Writer) error {
	var cause string
	return b.copyStderrObserved(src, dst, &cause)
}

func (b *privateProviderWindow) copyStderrObserved(src io.ReadCloser, dst io.Writer, cause *string) (result error) {
	defer func() {
		if closeErr := src.Close(); closeErr != nil {
			result = errors.Join(result, closeErr)
		}
	}()
	var storage [PrivateProviderStderrScratch]byte
	for {
		got, err := b.readStderrObserved(src, storage[:], cause)
		if got > 0 {
			written, e := dst.Write(storage[:got])
			if e != nil {
				*cause = "unknown" // Sink failure wins even when Read also returned an error.
				return e
			}
			if written != got {
				*cause = "unknown"
				return io.ErrShortWrite
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

// Retained budget/parser contract. Darwin runtime supervision does not start
// a census helper or spend these allowances.
func (b *privateProviderWindow) beginCensus() (context.Context, context.CancelFunc, bool) {
	return b.beginCensusObserved(nil)
}
func (b *privateProviderWindow) beginCensusObserved(h *DarwinHelperEvidence) (context.Context, context.CancelFunc, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if h != nil {
		b.helper = h
		h.DeadlineAvailable = !b.deadline.IsZero()
		if h.DeadlineAvailable {
			h.RemainingNS = int64(b.deadline.Sub(now))
		}
		h.Disposition = "admitted"
	}
	if b.censusInvocations == 0 {
		if h != nil {
			h.Disposition = "admission_refused"
		}
		return nil, nil, false
	}
	if !now.Before(b.deadline) {
		if h != nil {
			h.Disposition = "deadline_refused"
		}
		return nil, nil, false
	}
	b.censusInvocations--
	d := time.Now().Add(100 * time.Millisecond)
	if b.deadline.Before(d) {
		d = b.deadline
	}
	ctx, cancel := context.WithDeadline(context.Background(), d)
	return ctx, cancel, true
}
func (b *privateProviderWindow) censusRead(p []byte, src io.Reader) (int, error) {
	b.mu.Lock()
	n := len(p)
	if n > b.censusBytes {
		n = b.censusBytes
	}
	// One byte cannot contain more than one new line or member boundary.
	// Scanner read-ahead therefore cannot deliver an unpriced extra line.
	if n > 1 {
		n = 1
	}
	if !time.Now().Before(b.deadline) || b.censusLines == 0 || b.censusMembers == 0 {
		n = 0
	}
	b.censusBytes -= n
	b.mu.Unlock()
	if n == 0 {
		return 0, ErrPrivateProviderWindow
	}
	got, err := src.Read(p[:n])
	if got < 0 || got > n {
		return 0, ErrPrivateProviderWindow
	}
	return got, err
}
func (b *privateProviderWindow) censusLine(member bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.censusLines == 0 || member && b.censusMembers == 0 {
		return false
	}
	b.censusLines--
	if member {
		b.censusMembers--
	}
	return true
}

// Historical census parsing is retained for inert data tests only. The
// foreground owner never calls it or infers an empty group from it.
func parsePrivateCensus(src io.Reader, b *privateProviderWindow) GroupCensusObservation {
	result := GroupCensusObservation{Limit: 64, Bounded: true, Evidence: LocalDarwinSupervisionOnly}
	scanner := bufio.NewScanner(privateCensusReader{b, src})
	scanner.Buffer(make([]byte, 256), 4096)
	for scanner.Scan() {
		member := strings.TrimSpace(scanner.Text()) != ""
		if !b.censusLine(member) {
			result.Truncated = true
			result.Err = ErrPrivateProviderWindow
			return result
		}
		if member {
			result.Members++
		}
	}
	result.Err = scanner.Err()
	if result.Err != nil {
		result.Truncated = true
	}
	return result
}

// bindLinuxCensus installs one original residual/profile on this owner. It is
// package-private preparation, not funding or Linux runtime authority. Future
// lifecycle integration must retain this engine, not bind a replacement.
func (b *privateProviderWindow) bindLinuxCensus(pgid int32, adapter linuxCensusAdapter) (*linuxCensusEngine, error) {
	if b == nil {
		return nil, ErrPrivateProviderWindow
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.linuxCensus != nil || b.manager == nil || b.ctx == nil || b.ctx.Err() != nil ||
		b.profile != b.manager.PrivateProviderWindowProfile() || b.deadline.IsZero() || pgid <= 0 || adapter == nil {
		return nil, ErrPrivateProviderWindow
	}
	b.linuxCensus = newLinuxCensusEngine(b, pgid, adapter)
	return b.linuxCensus, nil
}

type privateCensusReader struct {
	b *privateProviderWindow
	r io.Reader
}

func (r privateCensusReader) Read(p []byte) (int, error) { return r.b.censusRead(p, r.r) }
