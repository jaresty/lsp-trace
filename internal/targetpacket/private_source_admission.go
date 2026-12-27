package targetpacket

import (
	qt "lsp-trace/internal/adr0011querytarget"
)

const PrivateSourceVersion = "lsp-trace.private.source-admission.v1"

const PrivateSourceCeiling = "SOURCE_UNIT_ONLY;AUTHORITY_0;ACCEPTED_FALSE;IDENTITY_UNRESOLVED;COMPLETENESS_UNKNOWN;ABSENCE_PROHIBITED"

type PrivateSourceUnit struct {
	Version, ID, InputID, URI, SourceDigest, Revision, Privacy, Workspace string
	SessionID, DocumentVersion, PositionEncoding, SymbolID                string
	Generation                                                            uint64
	DisplayRange, SelectionRange                                          qt.Range
	Body, ClaimCeiling                                                    string
}
