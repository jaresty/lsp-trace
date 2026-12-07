package scopejob

// FolderBatchAllocation divides a single committed owner charge. Logical bytes,
// not physical disk blocks or a CPU counter. Fields may not lend to each other.
type FolderBatchAllocation struct {
	ClaimHead, ProgressHead                                     uint64
	Encode, StageWrite, StageRead, InstalledRead, IntegrityRead uint64
}

func FolderBatchObligations() FolderBatchAllocation {
	// Each durable head is <=16 KiB here; even 32 passes per replacement
	// (the bootstrap head model) is <=512 KiB. Preserve the balance for
	// bounded claim/progress control. Two bytes pay for the publisher's
	// length+1 probes on malformed or concurrently changed files.
	return FolderBatchAllocation{2*ClaimBytes - 1, 2*ClaimBytes - 1, SegmentBytes, SegmentBytes, SegmentBytes + 1, SegmentBytes + 1, ReadbackBytesPerClaim}
}

// OrderedPageControl partitions the progress-head control reservation at fresh
// claim time, not the integrity-read lane. Progress CAS (<=16 KiB x 32)
// retains over 2 MiB; the content and publication passes are unchanged.
const OrderedPageControl = uint64(2 << 20)

func ReserveOrderedFolderPage(available uint64) (progress, control uint64, ok bool) {
	q, ok := ReserveFolderBatch(available)
	if !ok || q.ProgressHead < OrderedPageControl+32*16384 {
		return 0, 0, false
	}
	return q.ProgressHead - OrderedPageControl, OrderedPageControl, true
}

// Fresh native-sort scratch is reserved before the same claim CAS, from
// progress control, not from content escrow or a later acquisition grant.
const NativeRunControl = uint64(1 << 20)

func ReserveNativeRunPage(available uint64) (progress, verify, sort uint64, ok bool) {
	p, v, ok := ReserveOrderedFolderPage(available)
	if !ok || p < NativeRunControl+32*16384 {
		return 0, 0, 0, false
	}
	return p - NativeRunControl, v, NativeRunControl, true
}

// Total is used only on the fixed canonical quote, not caller input.
func (q FolderBatchAllocation) Total() uint64 {
	return q.ClaimHead + q.ProgressHead + q.Encode + q.StageWrite + q.StageRead + q.InstalledRead + q.IntegrityRead
}

// Split the owner's remaining balance before any CAS. Cuts are local until
// every obligation fits: no partially reserved schedule may be used.
func ReserveFolderBatch(available uint64) (FolderBatchAllocation, bool) {
	return reserveFolderBatch(available, nil)
}
func reserveFolderBatch(available uint64, charged func(string, uint64)) (FolderBatchAllocation, bool) {
	q := FolderBatchObligations()
	for _, lane := range [...]struct {
		name string
		size uint64
	}{{"claim-head", q.ClaimHead}, {"progress-head", q.ProgressHead}, {"encode", q.Encode}, {"stage-write", q.StageWrite}, {"stage-read", q.StageRead}, {"installed-read", q.InstalledRead}, {"integrity-read", q.IntegrityRead}} {
		if available < lane.size {
			return FolderBatchAllocation{}, false
		}
		available -= lane.size
		if charged != nil {
			charged(lane.name, lane.size)
		}
	}
	return q, true
}
