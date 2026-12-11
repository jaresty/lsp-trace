package applicationinventory

import (
	"encoding/json"
	"lsp-trace/internal/publication"
)

// Bound in the exact outer run head. A spent head has no recovery operation.
type candidateHead struct {
	Join      bool                     `json:",omitempty"`
	Eligible  uint16                   `json:",omitempty"`
	Handoff   publication.StoredObject `json:",omitzero"`
	SealSpent bool                     `json:",omitempty"`
	Cursor    string
	Deadline  int64
	Frozen    [16][32]byte
	Caps      [16]uint32
	Options   json.RawMessage
	Spent     bool
	Debit     uint64
}

// Bounded outer head transactions, original marker/selector and observation,
// capture verification and cursor CAS. No directory scan, second range or refund.
const candidateControl = 32 * (4*16384 + // outer head and checked config
	32768 + 4096 + 65536 + // original grant, terminal selector and observation
	4*8192 + // held, consumed and checked cursor transactions, spend marker
	16384 + 2048 + 1<<20 + // capture manifest, selected receipt and original bodies
	65536 + 65536) // bounded runtime-identity input and suffix receipt
