package managedprocess

import (
	"math"
	"strings"
	"sync"
)

// OrdinaryLinuxPolicyV1 is a NEW logical-reservation policy. Its units are not
// measured heap bytes, CPU time, syscall counts, or a containment guarantee.
// It does not reinterpret the closed export protocol or grant launch authority.
const OrdinaryLinuxPolicyV1 = "lsp-trace.ordinary-linux-logical-policy.v1"
const OrdinaryLinuxBackendV1 = "owned-linux-direct-stdout.v1"
const OrdinaryLinuxQualifiedTargetV1 = "linux/amd64"

// OrdinaryLinuxInputV1 contains validated input dimensions, not allowances.
// IdentityPasses must be supplied by the enclosing versioned construction path;
// this quote cannot establish that path's multiplicity or authorize its effects.
// Executable identification is funded by the existing identifier, not here.
type OrdinaryLinuxInputV1 struct {
	ArgumentEntries, EnvironmentEntries         uint64
	MemberEntries, ProviderEntries              uint64
	InputBytes, SerializedBytes, IdentityPasses uint64
	StderrRetention                             uint64
}

// OrdinaryLinuxPolicyRequestV1 freezes the backend, target, version and finite
// caller-selected number of export attempts. Each attempt can reserve the most
// expensive existing export kind. Unused attempts are never replenished.
type OrdinaryLinuxPolicyRequestV1 struct {
	Version, Backend, Target string
	ExportAttempts           uint64
	Input                    OrdinaryLinuxInputV1
}

// OrdinaryLinuxOperationsV1 enumerates logical lifecycle invocations/references.
// Count maxima are per owner, not a guessed aggregate and not physical sizing.
type OrdinaryLinuxOperationsV1 struct {
	Owners, Channels, PipeAttempts, PipeWrappers, DeliveryWrappers      uint64
	Starts, Goroutines, Timers, TimerResets, TimerStops                 uint64
	Signals, Observers, Waits, CompletionRetirements                    uint64
	StartupFailureJoins, StartupFailureOperands                         uint64
	InvalidPIDFaults, CensusBindingFaults, ObserverFaults, SignalFaults uint64
	DrainerJoins, DrainerOperands                                       uint64
}

func ordinaryLinuxOperationsV1() OrdinaryLinuxOperationsV1 {
	return OrdinaryLinuxOperationsV1{
		Owners: 2, Channels: 8, PipeAttempts: 3, PipeWrappers: 6, DeliveryWrappers: 1,
		Starts: 1, Goroutines: 3, Timers: 1, TimerResets: 2, TimerStops: 3,
		Signals: 2, Observers: 1, Waits: 1, CompletionRetirements: 3,
		// Pipe or Start failure: at most six pipeFailures joins + outer join.
		StartupFailureJoins: 7, StartupFailureOperands: 14,
		// addFault sites in startOwnedLinux, recordObservation, signalLocked.
		// Each signal slot takes either invalid-PID or signal-result branch.
		InvalidPIDFaults: 1, CensusBindingFaults: 1, ObserverFaults: 1, SignalFaults: 2,
		// Direct stdout has no writer/drainer; only copyOutput(stderr) joins.
		DrainerJoins: 1, DrainerOperands: 2,
	}
}

// OrdinaryLinuxQuoteV1 separates logical H/32H from the census's existing work
// formula. Cell storage uses the existing checked sizeof-cell calculation.
// Context/controller bookkeeping remains in the enclosing discovery quote.
// Stderr body steps are logical sites, not CPU instructions: read admission
// lock/length/two clamps/deadline/context/debit/unlock/zero check (9), read-result
// two bounds/error/EOF/normalization (5), delivery delegated-write, error and
// short-write tests/assignment, lock, stored-error test/assignment, unlock (9),
// retention lock/bounds/append/truncation/unlock/return sites (11).
// The bounded drainer makes <=16 reads/writes and <=17 admissions. Byte pools
// are separate from these operation sites; short reads are never refunded.
type OrdinaryLinuxStderrOperationsV1 struct {
	Admissions, Reads, Writes, Closes                                     uint64
	AdmissionSteps, ReadChecks, DeliverySteps, RetentionSteps, LoopChecks uint64
}

type OrdinaryLinuxQuoteV1 struct {
	// Four runner gates, backend match, four context/owner gates, lock/unlock,
	// and one-use preissued-grant handoff. Logical guard sites, not instructions.
	ConnectionEntries                                                                                       uint64
	Stderr                                                                                                  OrdinaryLinuxStderrOperationsV1
	DescriptorCopies, DescriptorEntries                                                                     uint64
	Request                                                                                                 OrdinaryLinuxPolicyRequestV1
	Operations                                                                                              OrdinaryLinuxOperationsV1
	Entries, BytePasses, H, Work                                                                            uint64
	CellStorage, CensusResponse, CensusWire, CensusRetained, CensusWork                                     uint64
	ExportCaptures, ExportJoins, ExportOperands, ExportStderrCopies, ExportPhaseCopies, ExportCoordinations uint64
}

func ordinaryLinuxAddV1(a, b uint64) (uint64, bool) {
	if b > math.MaxUint64-a {
		return 0, false
	}
	return a + b, true
}
func ordinaryLinuxMulV1(a, b uint64) (uint64, bool) {
	if a != 0 && b > math.MaxUint64/a {
		return 0, false
	}
	return a * b, true
}

// QuoteOrdinaryLinuxV1 is pure. Invalid dimensions and arithmetic overflow fail
// closed. In particular arm64 is compile-supported but not qualified by V1.
func QuoteOrdinaryLinuxV1(r OrdinaryLinuxPolicyRequestV1) (OrdinaryLinuxQuoteV1, bool) {
	bad := func() (OrdinaryLinuxQuoteV1, bool) { return OrdinaryLinuxQuoteV1{}, false }
	i := r.Input
	if r.Version != OrdinaryLinuxPolicyV1 || r.Backend != OrdinaryLinuxBackendV1 || r.Target != OrdinaryLinuxQualifiedTargetV1 || r.ExportAttempts == 0 || i.ArgumentEntries > 128 || i.EnvironmentEntries > 256 || i.MemberEntries > 16 || i.ProviderEntries > 16 || i.SerializedBytes > 4<<20 || i.IdentityPasses == 0 || i.StderrRetention > PrivateProviderStderrReadLimit {
		return bad()
	}
	storage, ok := linuxExportStorageV1(r.ExportAttempts)
	if !ok {
		return bad()
	}
	q := OrdinaryLinuxQuoteV1{Request: r, Operations: ordinaryLinuxOperationsV1(), CellStorage: storage}
	o := q.Operations
	// One entry per enumerated invocation/reference. addFault has one join and
	// two opaque operands; no Error method is called to size or copy a cause.
	for _, n := range []uint64{o.Owners, o.Channels, o.PipeAttempts, o.PipeWrappers, o.DeliveryWrappers, o.Starts, o.Goroutines, o.Timers, o.TimerResets, o.TimerStops, o.Signals, o.Observers, o.Waits, o.CompletionRetirements, o.StartupFailureJoins, o.StartupFailureOperands, o.DrainerJoins, o.DrainerOperands} {
		q.Entries, ok = ordinaryLinuxAddV1(q.Entries, n)
		if !ok {
			return bad()
		}
	}
	// Execute clones args/env/members/providers; commandFromSpec constructs argv
	// (including executable) and copies env. Strings are immutable references.
	q.ConnectionEntries = 12
	q.DescriptorCopies = 6
	q.DescriptorEntries = 2*i.ArgumentEntries + 2*i.EnvironmentEntries + 3*i.MemberEntries + i.ProviderEntries + 1
	q.Stderr = OrdinaryLinuxStderrOperationsV1{Admissions: 17, Reads: 16, Writes: 16, Closes: 1, AdmissionSteps: 17 * 9, ReadChecks: 16 * 5, DeliverySteps: 16 * 9, RetentionSteps: 16 * 11, LoopChecks: 17*3 + 16*2}
	for _, n := range []uint64{q.ConnectionEntries, q.DescriptorCopies, q.DescriptorEntries, q.Stderr.Reads, q.Stderr.Writes, q.Stderr.Closes, q.Stderr.AdmissionSteps, q.Stderr.ReadChecks, q.Stderr.DeliverySteps, q.Stderr.RetentionSteps, q.Stderr.LoopChecks} {
		q.Entries, ok = ordinaryLinuxAddV1(q.Entries, n)
		if !ok {
			return bad()
		}
	}
	faults := o.InvalidPIDFaults + o.CensusBindingFaults + o.ObserverFaults + o.SignalFaults
	q.Entries, ok = ordinaryLinuxAddV1(q.Entries, 3*faults)
	if !ok {
		return bad()
	}
	history, export := linuxExportHistoryQuoteV1().values(), linuxExportQuoteV1(linuxExportCoordinatedV1).values()
	var totals [6]uint64
	for n := range totals {
		x, valid := ordinaryLinuxMulV1(export[n], r.ExportAttempts)
		if !valid {
			return bad()
		}
		totals[n], valid = ordinaryLinuxAddV1(x, history[n])
		if !valid {
			return bad()
		}
		q.Entries, valid = ordinaryLinuxAddV1(q.Entries, totals[n])
		if !valid {
			return bad()
		}
	}
	q.ExportCaptures, q.ExportJoins, q.ExportOperands, q.ExportStderrCopies, q.ExportPhaseCopies, q.ExportCoordinations = totals[0], totals[1], totals[2], totals[3], totals[4], totals[5]
	// Input pass dimensions are explicit: a construction identity pass scans
	// inputs, serializes, converts bytes to string and string back to bytes, then
	// hashes them. Charge both conversions even if the compiler elides a copy.
	serialized, ok := ordinaryLinuxMulV1(i.SerializedBytes, 4)
	if !ok {
		return bad()
	}
	pass, ok := ordinaryLinuxAddV1(i.InputBytes, serialized)
	if !ok {
		return bad()
	}
	q.BytePasses, ok = ordinaryLinuxMulV1(pass, i.IdentityPasses)
	if !ok {
		return bad()
	}
	copies, ok := ordinaryLinuxMulV1(i.StderrRetention, q.ExportStderrCopies)
	if !ok {
		return bad()
	}
	for _, n := range []uint64{copies, i.StderrRetention, PrivateProviderStderrScratch, storage} {
		q.BytePasses, ok = ordinaryLinuxAddV1(q.BytePasses, n)
		if !ok {
			return bad()
		}
	}
	// A phase copy retains at most four opaque phase references in addition to
	// its single copy invocation. This is not errors.Join allocation sizing.
	phases, ok := ordinaryLinuxMulV1(q.ExportPhaseCopies, 4)
	if !ok {
		return bad()
	}
	q.Entries, ok = ordinaryLinuxAddV1(q.Entries, phases)
	if !ok {
		return bad()
	}
	q.H, ok = ordinaryLinuxAddV1(q.Entries, q.BytePasses)
	if !ok {
		return bad()
	}
	q.Work, ok = ordinaryLinuxMulV1(q.H, 32)
	if !ok {
		return bad()
	}
	c := fixedLinuxCensusQuote()
	q.CensusResponse, q.CensusWire, q.CensusRetained, q.CensusWork = uint64(c.raw), uint64(c.raw), uint64(c.retained), uint64(c.work)
	return q, true
}

// OrdinaryLinuxPreparationV1 is a single-use, finite preparation subaccount.
// Its issuer must debit the enclosing creation allowance before constructing it.
// It is not a process grant. Copies of its pointer share consumption; denial does
// not replenish it. The quote itself is checked without scanning input strings.
type OrdinaryLinuxPreparationV1 struct {
	mu        sync.Mutex
	remaining uint64
	used      bool
}

// NewOrdinaryLinuxPreparationV1 creates only a preparation subaccount. It performs
// no environment acquisition, copying, command construction, or process effect.
func NewOrdinaryLinuxPreparationV1(prepaidH uint64) *OrdinaryLinuxPreparationV1 {
	return &OrdinaryLinuxPreparationV1{remaining: prepaidH}
}

// ReserveH spends preparation-only work from the same nonrenewable subaccount.
// It permits the issuer to prepay identity passes as well as FreezeSpec's copy.
func (p *OrdinaryLinuxPreparationV1) ReserveH(n uint64) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if n > p.remaining {
		return false
	}
	p.remaining -= n
	return true
}

// ReserveProfileReadV1 spends at most half the remaining preparation H on two
// bounded profile files. Eight logical input passes per file cover reading,
// retention/string conversion, TOML parsing, undecoded-key and declaration scans.
// 32 scalar open/stat/close/admission sites are separate. limit+1 is prepaid;
// short reads/missing files never refund. The other half remains for resolution,
// freezing and identities. This is not a physical parser allocation guarantee.
func (p *OrdinaryLinuxPreparationV1) ReserveProfileReadV1() (uint64, bool) {
	if p == nil {
		return 0, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	budget := p.remaining / 2
	if p.used || budget < 64 {
		return 0, false
	}
	limit := (budget-32)/16 - 1
	if limit == 0 {
		return 0, false
	}
	p.remaining -= 32 + 16*(limit+1)
	return limit, true
}

// OrdinaryLinuxPreparationQuoteV1 funds length validation, input-byte validation
// and one defensive copy. Counts and byte totals come from the caller's already
// available input metadata; each string is limited separately before copying.
func OrdinaryLinuxPreparationQuoteV1(entries, bytes uint64) (uint64, bool) {
	b, ok := ordinaryLinuxMulV1(bytes, 2)
	if !ok {
		return 0, false
	}
	e, ok := ordinaryLinuxMulV1(entries, 2)
	if !ok {
		return 0, false
	}
	return ordinaryLinuxAddV1(b, e)
}

// FreezeSpec freezes an already acquired environment snapshot. A nil spec Env
// selects ambient; a nonnil empty Env stays empty. Ambient and profile lists are
// checked separately before allocating the combined slice. The caller must not
// mutate inputs concurrently. No ambient callback or arbitrary error is invoked.
// declaredBytes is an upper bound prepaid BEFORE scanning; it is never refunded.
func (p *OrdinaryLinuxPreparationV1) FreezeSpec(spec Spec, ambient, profile []string, declaredBytes uint64) (Spec, bool) {
	if p == nil {
		return Spec{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.used {
		return Spec{}, false
	}
	p.used = true
	env := spec.Env
	if env == nil {
		env = ambient
	}
	if len(spec.Args) > 128 || len(env) > 256 || len(profile) > 256 || len(profile) > 256-len(env) {
		return Spec{}, false
	}
	entries := uint64(2 + len(spec.Args) + len(env) + len(profile))
	charge, ok := OrdinaryLinuxPreparationQuoteV1(entries, declaredBytes)
	if !ok || charge > p.remaining {
		return Spec{}, false
	}
	p.remaining -= charge // precedes scans and all copies, including rejecting scans
	total := uint64(0)
	take := func(s string, limit int) bool {
		if len(s) > limit || uint64(len(s)) > declaredBytes-total {
			return false
		}
		total += uint64(len(s))
		return strings.IndexByte(s, 0) < 0
	}
	if !take(spec.Path, 4096) || !take(spec.Dir, 4096) {
		return Spec{}, false
	}
	for _, s := range spec.Args {
		if !take(s, 4096) {
			return Spec{}, false
		}
	}
	for _, s := range env {
		if !take(s, 8192) {
			return Spec{}, false
		}
	}
	for _, s := range profile {
		if !take(s, 8192) {
			return Spec{}, false
		}
	}
	// Clone string data as well as descriptors: retained values do not borrow a
	// producer's storage. Explicit make preserves nonnil-empty environment.
	out := Spec{Path: strings.Clone(spec.Path), Dir: strings.Clone(spec.Dir)}
	if spec.Args != nil {
		out.Args = make([]string, len(spec.Args))
		for n, s := range spec.Args {
			out.Args[n] = strings.Clone(s)
		}
	}
	out.Env = make([]string, len(env)+len(profile))
	for n, s := range env {
		out.Env[n] = strings.Clone(s)
	}
	for n, s := range profile {
		out.Env[len(env)+n] = strings.Clone(s)
	}
	return out, true
}

// Fits requires every separately denominated pool. It never refunds, renews or
// converts a quote into authority; the owning operation must commit consumption.
func (q OrdinaryLinuxQuoteV1) Fits(h, work, cells, response, wire, retained, censusWork uint64) bool {
	want, ok := QuoteOrdinaryLinuxV1(q.Request)
	return ok && q == want && h >= q.H && work >= q.Work && cells >= q.CellStorage && response >= q.CensusResponse && wire >= q.CensusWire && retained >= q.CensusRetained && censusWork >= q.CensusWork
}
