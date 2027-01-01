package capturegit

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"unsafe"
)

var ErrReadScopeClosed = errors.New("capturegit: inventory read scope closed or copied")
var errReadAccountingOverflow = errors.New("capturegit: read accounting integer overflow")

func checkedAdd(a, b uint64) (uint64, bool) {
	if b > math.MaxUint64-a {
		return 0, false
	}
	return a + b, true
}

// ReadStats is measurement, never an admission quota. Binding/payload/key/entry
// totals describe successfully retained entries over this lifetime; they remain
// readable after Close. Retained alone describes current logical retention:
// payload slice capacities + cloned key string lengths + inline entry sizes.
// EntryBytes counts inline map key/value sizes, NOT buckets, allocator slack,
// transient verification/cloning, the rest of the view, or total process memory.
// Unique payload identity is digest+length for measurement only: different full
// bindings still verify separately and retain separate payload allocations.
type ReadStats struct {
	Requests, Hits, Misses                                                       uint64
	Bindings, UniquePayloads                                                     uint64
	PayloadBytes, PayloadCapacityBytes, UniquePayloadBytes, KeyBytes, EntryBytes uint64
	Retained, PeakRetained                                                       uint64
}
type sourceKey struct {
	Repository Repository
	Source     Source
}
type payloadKey struct {
	Digest     string
	ByteLength uint64
}

const logicalBindingEntryBytes = uint64(unsafe.Sizeof(sourceKey{}) + unsafe.Sizeof([]byte{}))
const logicalPayloadEntryBytes = uint64(unsafe.Sizeof(payloadKey{}))
const logicalCommitFactEntryBytes = uint64(unsafe.Sizeof(Repository{}))

// ReadScope is an internal-package capability passed by explicit inventory
// bridges. It retains successfully verified Git bytes and historical commit-type
// observations, never authority or mutable safety verdicts. Each new binding
// checks current locator/config/alternates, mapping, and actual blob identity.
// There is no resource policy, eviction, reload, spill, or persistent cache.
// Calls serialize; Close cancels in-flight resolution before waiting for it.
type ReadScope struct {
	mu          sync.Mutex
	self        *ReadScope
	origin      context.Context
	cancel      context.CancelFunc
	stop        func() bool
	entries     map[sourceKey][]byte
	payloads    map[payloadKey]struct{}
	commitFacts map[Repository]struct{}
	stats       ReadStats
	closed      bool
}

func NewReadScope(ctx context.Context) *ReadScope {
	if ctx == nil {
		return &ReadScope{closed: true}
	}
	origin, cancel := context.WithCancel(ctx)
	s := &ReadScope{origin: origin, cancel: cancel, entries: make(map[sourceKey][]byte), payloads: make(map[payloadKey]struct{}), commitFacts: make(map[Repository]struct{})}
	s.self = s
	// An uncanceled operation abandoned by its caller must explicitly Close.
	s.mu.Lock()
	s.stop = context.AfterFunc(ctx, s.Close)
	s.mu.Unlock()
	return s
}
func (s *ReadScope) Close() {
	if s == nil || s.self != s {
		return
	}
	s.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		s.stop()
	}
	s.closed = true
	s.entries = nil
	s.payloads = nil
	s.commitFacts = nil
	s.stats.Retained = 0
}
func (s *ReadScope) check(ctx context.Context) error {
	if ctx == nil {
		return errors.New("capturegit: context required")
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	if e := s.origin.Err(); e != nil {
		return e
	}
	if s.closed {
		return ErrReadScopeClosed
	}
	return nil
}
func (s *ReadScope) Err() error {
	if s == nil {
		return nil
	}
	if s.self != s {
		return ErrReadScopeClosed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.check(context.Background())
}
func (s *ReadScope) Stats() ReadStats {
	if s == nil || s.self != s {
		return ReadStats{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}
func addReadCount(value *uint64, n uint64) error {
	next, ok := checkedAdd(*value, n)
	if !ok {
		return errReadAccountingOverflow
	}
	*value = next
	return nil
}
func keyBytes(k sourceKey) (uint64, error) {
	var n uint64
	for _, v := range []string{k.Repository.Version, k.Repository.Root, k.Repository.GitDir, k.Repository.CommonDir, k.Repository.Workspace, k.Repository.RequestedWorkspace, k.Repository.Prefix, k.Repository.ObjectFormat, k.Repository.Commit, k.Source.Path, k.Source.Mode, k.Source.Blob, k.Source.Digest} {
		if e := addReadCount(&n, uint64(len(v))); e != nil {
			return 0, e
		}
	}
	return n, nil
}
func cloneKey(k sourceKey) sourceKey {
	for _, v := range []*string{&k.Repository.Version, &k.Repository.Root, &k.Repository.GitDir, &k.Repository.CommonDir, &k.Repository.Workspace, &k.Repository.RequestedWorkspace, &k.Repository.Prefix, &k.Repository.ObjectFormat, &k.Repository.Commit, &k.Source.Path, &k.Source.Mode, &k.Source.Blob, &k.Source.Digest} {
		*v = strings.Clone(*v)
	}
	return k
}
func (s *ReadScope) Resolve(ctx context.Context, r Repository, source Source) ([]byte, error) {
	if s == nil {
		return Resolve(ctx, r, source)
	}
	if s.self != s {
		return nil, ErrReadScopeClosed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.check(ctx); e != nil {
		return nil, e
	}
	if e := addReadCount(&s.stats.Requests, 1); e != nil {
		return nil, e
	}
	key := sourceKey{r, source}
	if raw, ok := s.entries[key]; ok {
		if e := addReadCount(&s.stats.Hits, 1); e != nil {
			return nil, e
		}
		out := bytes.Clone(raw)
		if e := s.check(ctx); e != nil {
			return nil, e
		}
		return out, nil
	}
	if e := addReadCount(&s.stats.Misses, 1); e != nil {
		return nil, e
	}
	active, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.origin, cancel)
	defer func() { stop(); cancel() }()
	// Reuse only a successful historical commit-type observation for this exact
	// repository key. No source-size, request-count, output or work cap is added.
	_, commitObserved := s.commitFacts[r]
	raw, e := resolve(active, r, source, commitObserved)
	if e != nil {
		return nil, e
	}
	if e = s.check(ctx); e != nil {
		return nil, e
	}
	n, e := keyBytes(key)
	if e != nil {
		return nil, e
	}
	payload := payloadKey{source.Digest, source.ByteLength}
	_, seen := s.payloads[payload]
	next := s.stats
	charges := []struct {
		target *uint64
		amount uint64
	}{{&next.Bindings, 1}, {&next.PayloadBytes, uint64(len(raw))}, {&next.PayloadCapacityBytes, uint64(cap(raw))}, {&next.KeyBytes, n}, {&next.EntryBytes, logicalBindingEntryBytes}, {&next.Retained, uint64(cap(raw))}, {&next.Retained, n}, {&next.Retained, logicalBindingEntryBytes}}
	if !seen {
		charges = append(charges, struct {
			target *uint64
			amount uint64
		}{&next.UniquePayloads, 1}, struct {
			target *uint64
			amount uint64
		}{&next.UniquePayloadBytes, uint64(len(raw))}, struct {
			target *uint64
			amount uint64
		}{&next.EntryBytes, logicalPayloadEntryBytes}, struct {
			target *uint64
			amount uint64
		}{&next.Retained, logicalPayloadEntryBytes})
	}
	if !commitObserved {
		// Strings alias the cloned binding key below; only the inline repository
		// entry is additional retention, not a second copy of its strings.
		charges = append(charges, struct {
			target *uint64
			amount uint64
		}{&next.EntryBytes, logicalCommitFactEntryBytes}, struct {
			target *uint64
			amount uint64
		}{&next.Retained, logicalCommitFactEntryBytes})
	}
	for _, c := range charges {
		if e := addReadCount(c.target, c.amount); e != nil {
			return nil, e
		}
	}
	ownedKey, out := cloneKey(key), bytes.Clone(raw)
	if e = s.check(ctx); e != nil {
		return nil, e
	}
	// Commit only after the final cancellation check. A failed attempt never
	// seeds an entry; no previously successful entry is evicted or reloaded.
	s.entries[ownedKey] = raw
	if !commitObserved {
		s.commitFacts[ownedKey.Repository] = struct{}{}
	}
	if !seen {
		s.payloads[payloadKey{ownedKey.Source.Digest, ownedKey.Source.ByteLength}] = struct{}{}
	}
	if next.Retained > next.PeakRetained {
		next.PeakRetained = next.Retained
	}
	s.stats = next
	return out, nil
}
