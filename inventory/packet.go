package inventory

import (
	reading "lsp-trace/internal/inventoryreading"
)

// PacketRequest selects a current task, never an inferred feature or file group.
// The native request supplies the root and complete ordered context membership.
// Page sizes navigate parts, not permission to omit evidence. Additional original
// evidence is always reachable through Selection.Evidence and Selection.Coverage.
type PacketRequest struct {
	Task Task
	Page PageRequest
	// Claim-critical context selection. Provider-record/mixed-folder packets keep
	// complete delivery when both selectors are nil; an explicit selector limits
	// context delivery. Reference/retained adapters default to no context members.
	// Complete original membership stays in Packet.Members, not new tasks.
	Members  []string
	Sections []PacketSelection
}

type PacketSelection = reading.Selection

type PacketCandidate struct {
	ID               string
	Revision         Revision
	Author, SHA256   string
	Bytes            int
	ReferenceMembers []string `json:",omitempty"`
}

type PacketPart struct {
	Section, MemberID, ContentPath, Status string
	SHA256                                 string // digest of the complete section, not this part
	Offset, Total                          int    // UTF-8 bytes in that section
	Content                                []byte // exact bytes; concatenate with no separators
}

type Packet struct {
	Task                   Task
	Evidence               EvidenceRef
	RequestID, InputSHA256 string
	Root                   string
	Members                []string         // original native selected member order; not accepted features
	Candidate              *PacketCandidate `json:",omitempty"`
	Coverage               string
	Delivery               string // common API transport; original native instructions remain separate
	AdditionalReading      Selection
	SourceReading          *Selection `json:",omitempty"` // Exact result-payload/source record for source-acquired runs.
	// Author-only explicit link to the latest rejected attempt and its feedback.
	// Never populated for reviewer packets; no rejection bytes are auto-delivered.
	RejectionReading *Selection `json:",omitempty"`
	Parts            []PacketPart
}
