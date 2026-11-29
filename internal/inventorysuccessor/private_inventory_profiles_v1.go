package inventorysuccessor

// Pure accounting profiles only. Construction and validation confer no native
// execution authority; platform-specific permits remain in their original files.
import (
	"lsp-trace/internal/managedprocess"
	"time"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
	rg "lsp-trace/internal/referencegrouping"
	"lsp-trace/sessionruntime"
)

const inventoryNativeProfileVersionV1 = "lsp-trace.inventory-native-boundary-profile.v1"

// Six logical passes of one <=4MiB immutable enumeration segment (parent
// inspection, batch extraction, independent permit validation: read/decode each);
// four <=16KiB head transactions at the existing 32-pass head model; four <=32KiB
// config inspections at the eight-pass model; 32KiB scalar/descriptor bookkeeping.
// Claim and completion are prepaid together. No selected/admission/Seal work.
const InventoryNativeControlBytesV1 uint64 = 6*(4<<20) + 4*32*16384 + 4*8*32768 + 32768

// A profile is a finite declaration, NOT a capability. Only the exact closed
// constructor result is accepted. Coordinates follow countersV2.vector order.
// Child is the unchanged discovery quote; Bootstrap covers additional bounded
// kernel verification and initial publication, not a second charge for Child.
type InventoryNativeProfileV1 struct {
	Linux                        managedprocess.OrdinaryLinuxQuoteV1 `json:",omitzero"`
	Schema                       string
	Limits                       sessionruntime.PrivateDiscoveryLimits
	Child, Bootstrap, Allocation [14]uint64
	ControlBytes                 uint64
}

func NewInventoryNativeProfileV1() InventoryNativeProfileV1 {
	l := sessionruntime.PrivateDiscoveryLimits{SourceBytes: 16 * (1<<20 + 1), RequestBytes: 32 << 20, ResponseBytes: 16 << 20, WireBytes: 48 << 20, RetainedBytes: 512 << 20, Work: 1 << 32, Messages: 256, Requests: 128, FrameBytes: 1 << 20, HeaderBytes: 8192}
	now := time.Unix(1, 0)
	h := hashLabelV2("inventory-native-quote-only")
	b := PrivateDiscoveryBindingV2{Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: h, DenominatorDigest: h, MemberDigest: h, Workspace: "/", RuntimeFingerprint: h, PolicyDigest: h, Deadline: now.Add(15 * time.Second), Limits: l}
	child, err := privateDiscoveryChargeV2(b, now)
	if err != nil {
		panic("closed inventory discovery quote invalid")
	}
	// Five additional verify calls: initialize readback, owner open, pending
	// readback, Complete readback, final outcome readback. reserve/observe's two
	// verifications are already inside Child. Each uses the enforced 4096-record,
	// 64MiB-byte, 16384-work verifier bounds. Initialization also probes two heads
	// and publishes authorization + initial + immutable + selected head.
	const meta = recordLimitV2 + 3*headLimitV2
	const verify = 5*(64<<20) + 2*headLimitV2
	bootstrap := countersV2{LogicalBytes: 32 * meta, ReadHashBytes: verify + 32*meta, WriteBytes: 8 * meta, Records: 5*4096 + 4, ParserBytes: verify + 32*meta, Work: 5*16384 + 32*meta, Calls: 5*16384 + 8, OutputBytes: meta}
	total, err := addCountersV2(child, bootstrap)
	if err != nil {
		panic("closed inventory profile overflow")
	}
	return InventoryNativeProfileV1{Schema: inventoryNativeProfileVersionV1, Limits: l, Child: child.vector(), Bootstrap: bootstrap.vector(), Allocation: total.vector(), ControlBytes: InventoryNativeControlBytesV1}
}
func (p InventoryNativeProfileV1) Valid() bool {
	if p.Schema == InventoryLinuxProfileVersionV1 {
		want, ok := NewInventoryNativeLinuxProfileV1(p.Linux)
		return ok && p == want
	}
	return p == NewInventoryNativeProfileV1()
}

type InventorySelectedProfileV1 struct {
	Schema                                    string
	Child, Bootstrap, Allocation              [14]uint64
	ControlBytes, AdmissionBytes, ParentLimit uint64
}

func NewInventorySelectedProfileV1() InventorySelectedProfileV1 {
	now := time.Unix(1, 0)
	end := now.Add(15 * time.Second)
	m, e := privateRetainedMixedQuoteV1(now, end)
	if e != nil {
		panic(e)
	}
	p, e := selectedPreparationChargeV2(rg.AllModeMetadataPrivate{Input: rg.CompositionCommitment{ByteLength: 1 << 20}, Contributions: 1024, Custody: 2048, Predecessors: 1024}, now, end)
	if e != nil {
		panic(e)
	}
	s, e := selectedSourceChargeV2(1024, 64<<20, 64<<20, now, end)
	if e != nil {
		panic(e)
	}
	total, e := addCountersV2(m, p)
	if e != nil {
		panic(e)
	}
	total, e = addCountersV2(total, s)
	if e != nil {
		panic(e)
	}
	// Three extra verifier waves: initialization readback, owner open, final
	// wrapper readback. M/P/S already include their reserve/execute/observe waves.
	// Two initial-head probes and four metadata publications, as in discovery.
	const meta = recordLimitV2 + 3*headLimitV2
	const verify = 3*(64<<20) + 2*headLimitV2
	bootstrap := countersV2{LogicalBytes: 32 * meta, ReadHashBytes: verify + 32*meta, WriteBytes: 8 * meta, Records: 3*4096 + 4, ParserBytes: verify + 32*meta, Work: 3*16384 + 32*meta, Calls: 3*16384 + 8, OutputBytes: meta}
	allocation, e := addCountersV2(total, bootstrap)
	if e != nil {
		panic(e)
	}
	return InventorySelectedProfileV1{"lsp-trace.inventory-selected-profile.v1", total.vector(), bootstrap.vector(), allocation.vector(), cat.InventorySelectedControlBytesV1, cat.InventoryAdmissionBytesV4, cat.InventoryAdmissionLimitV4}
}
func (p InventorySelectedProfileV1) Valid() bool { return p == NewInventorySelectedProfileV1() }
