package targetpacket

import (
	qt "lsp-trace/internal/adr0011querytarget"
)

type PrivateSourceUnit struct {
	Version, ID, InputID, URI, SourceDigest, Revision, Privacy, Workspace string
	SessionID, DocumentVersion, PositionEncoding, SymbolID                string
	Generation                                                            uint64
	DisplayRange, SelectionRange                                          qt.Range
	Body, ClaimCeiling                                                    string
}
