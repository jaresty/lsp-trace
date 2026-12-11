package inventorysuccessor

const checkpointCursorMax = 8192

// Both payload reservations live only as long as the already spent range proof.
// This is NOT a remaining grant: no credit for metadata, transfer or startup.
type rangeCheckpointShares struct {
	limit       countersV2
	observation candidateObservationDebit
}

func (s *rangeCheckpointShares) reserve(old int) error {
	if old <= 0 || old > checkpointCursorMax {
		return errFolderCeiling
	}
	obs := observationPayloadQuote(folderPriorObservationMax)
	// Temporary write and clone, two predecessor reads and digests, temporary
	// verification, final readback, equality checks and receipt hash. Round up
	// to 64 full passes including both buffers and limit-reader sentinel bytes.
	cursor := countersV2{WriteBytes: 2 * checkpointCursorMax, ReadHashBytes: 64 * (checkpointCursorMax + 2)}
	combined, err := addCountersV2(obs, cursor)
	if err != nil || !combined.within(s.limit) {
		return errFolderCeiling
	}
	s.observation.cap = obs
	return nil
}
