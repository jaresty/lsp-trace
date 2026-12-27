package inventory

import (
	qt "lsp-trace/internal/adr0011querytarget"
)

// ReviewedRequest binds one last-approved description, not the current task or
// content digest. Revision is the candidate's authored revision (starting at 1).
// Unknown evidence, malformed requests and records without approval are invalid;
// a different candidate/revision on an approved record is stale, not history access.
type ReviewedRequest struct {
	Evidence  EvidenceRef
	Candidate string
	Revision  Revision
}

// ReviewedSourceLocator is an explicit allowlist of source identity/provenance.
// It deliberately does not embed SourceUnit: Body and future evidence payloads
// must not become consumer content through an upstream schema addition.
type ReviewedSourceLocator struct {
	Version, ID, InputID, URI, SourceDigest, Revision, Privacy, Workspace string
	SessionID, DocumentVersion, PositionEncoding, SymbolID                string
	Generation                                                            uint64
	DisplayRange, SelectionRange                                          qt.Range
	ClaimCeiling                                                          string
}

// ReviewedView delivers a whole last-approved description, not group membership
// or semantic acceptance. Compact means evidence bodies are omitted, not a hard
// byte bound: description and metadata have no pagination or arbitrary size cap.
// Description preserves exact submitted bytes (base64 in JSON).
type ReviewedView struct {
	Evidence          EvidenceRef
	Candidate         string
	Revision          Revision
	Description       []byte
	Bytes             int
	SHA256            string
	Source            ReviewedSourceLocator
	Task              Task
	Pending           bool
	Disposition       string
	Qualification     string
	Delivery          string
	AdditionalReading Selection
}
