// Package retainedcontext contains the original retained wire types and pure
// correspondence validators. It has no lifecycle, filesystem admission or IO.
package retainedcontext

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

var ErrInvalid = errors.New("retained context: invalid original input")

const RetainedWorkspaceStageVersionV3 = "lsp-trace.retained-workspace-preparation-source.v3"
const RetainedWorkspaceManifestVersionV3 = "lsp-trace.retained-workspace-root-manifest.v3"
const RetainedWorkspaceSharedVersionV3 = "lsp-trace.retained-workspace-shared-context.v3"
const RetainedWorkspaceIndexVersionV3 = "lsp-trace.retained-workspace-shared-index.v3"
const RetainedWorkspaceChunkBytesV3 = 32768

type RetainedWorkspaceMemberContext struct {
	NodeID, Status, DocumentSymbolExecution string
	Unit                                    tp.PrivateSourceUnit
}

// This is immutable evidence indexing, not an inventory task-delivery cursor.
// The manifest binds the ordered index and original shared object transitively.
type RetainedWorkspaceSharedIndexV3 struct {
	Version, SourceVersion, SealDigest, GroupingDigest string
	GlobalPartition                                    publication.StoredObject
	Original                                           publication.StoredObject
	ChunkBytes                                         int
	Chunks                                             []publication.StoredObject
}

type RetainedWorkspaceSharedContextV3 struct {
	Version, SourceVersion, PolicyStatus, SourceCeiling, Completeness, Absence string
	Authority                                                                  int
	Accepted                                                                   bool
	SealDigest, GroupingDigest                                                 string
	GlobalPartition                                                            publication.StoredObject
	Partition                                                                  programc.PartitionMathPrivate
	Members                                                                    []RetainedWorkspaceMemberContext
	Relations                                                                  []census.MixedGroupingDisposition
	Facets                                                                     []census.MixedFacet
}

type RetainedWorkspaceRootManifestV3 struct {
	Version, SourceVersion, RunID, LeadID              string
	RootIndex                                          int
	Root                                               census.MixedGroupingRoot
	RootUnit                                           tp.PrivateSourceUnit
	SealDigest, GroupingDigest                         string
	Seal, GlobalPartition, SharedContext, SharedIndex  publication.StoredObject
	PolicyStatus, SourceCeiling, Completeness, Absence string
	Authority                                          int
	Accepted                                           bool
}

func ValidateRetainedWorkspaceManifestV3(raw []byte, unit tp.PrivateSourceUnit, run, lead string) (RetainedWorkspaceRootManifestV3, error) {
	var m RetainedWorkspaceRootManifestV3
	if durableStrict(raw, &m) != nil || m.Version != RetainedWorkspaceManifestVersionV3 || m.SourceVersion != RetainedWorkspaceStageVersionV3 || !durableID(run) || m.RunID != run || m.LeadID != lead || m.RootIndex < 0 || lead != fmt.Sprintf("retained-root-%06d", m.RootIndex) || m.Root.NodeID != unit.InputID || !m.Seal.Valid() || !m.GlobalPartition.Valid() || !m.SharedContext.Valid() || !m.SharedIndex.Valid() || m.SealDigest != "sha256:"+m.Seal.ID || m.GroupingDigest != "sha256:"+m.GlobalPartition.ID || m.PolicyStatus != "CANDIDATE_UNQUALIFIED" || m.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" || m.Completeness != "UNKNOWN" || m.Absence != "PROHIBITED" || m.Authority != 0 || m.Accepted || unit.ID != nativeDigest(raw) {
		return m, ErrInvalid
	}
	canonical, err := json.Marshal(m)
	if err != nil || !bytes.Equal(canonical, raw) {
		return m, ErrInvalid
	}
	unit.ID = m.RootUnit.ID
	if !reflect.DeepEqual(unit, m.RootUnit) {
		return m, ErrInvalid
	}
	return m, nil
}

// ValidateRetainedWorkspaceIndexV3 validates policy, identity, order cardinality,
// and exact chunk lengths without opening the full shared object.
func ValidateRetainedWorkspaceIndexV3(raw []byte, m RetainedWorkspaceRootManifestV3) (RetainedWorkspaceSharedIndexV3, error) {
	var index RetainedWorkspaceSharedIndexV3
	if !m.SharedIndex.Valid() || len(raw) != m.SharedIndex.Bytes || nativeDigest(raw) != "sha256:"+m.SharedIndex.ID {
		return index, ErrInvalid
	}
	if durableStrict(raw, &index) != nil || index.Version != RetainedWorkspaceIndexVersionV3 || index.SourceVersion != m.SourceVersion || index.SealDigest != m.SealDigest || index.GroupingDigest != m.GroupingDigest || index.GlobalPartition != m.GlobalPartition || index.Original != m.SharedContext || index.ChunkBytes != RetainedWorkspaceChunkBytesV3 || !index.Original.Valid() || len(index.Chunks) != (index.Original.Bytes-1)/RetainedWorkspaceChunkBytesV3+1 {
		return index, ErrInvalid
	}
	for i, r := range index.Chunks {
		if !r.Valid() || r.Bytes != min(RetainedWorkspaceChunkBytesV3, index.Original.Bytes-i*RetainedWorkspaceChunkBytesV3) {
			return index, ErrInvalid
		}
	}
	canonical, err := json.Marshal(index)
	if err != nil || !bytes.Equal(canonical, raw) {
		return index, ErrInvalid
	}
	return index, nil
}

func nativeDigest(b []byte) string {
	h := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(h[:])
}
func durableID(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == s
}
func durableStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return ErrInvalid
	}
	canonical, e := json.Marshal(v)
	if e != nil || !bytes.Equal(canonical, b) {
		return ErrInvalid
	}
	return nil
}
