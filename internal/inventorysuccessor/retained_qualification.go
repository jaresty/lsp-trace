//go:build darwin || linux

package inventorysuccessor

import (
	"crypto/sha256"
	"encoding/binary"
)

// Bind the header to the specific live file, not just its contents. The
// parent keeps its file open through Wait, pinning this device/inode pair.
func RetainedQualificationProof(header [RetainedQualificationBindingBytes]byte, dev, ino uint64) [sha256.Size]byte {
	var b [RetainedQualificationBindingBytes + 16]byte
	copy(b[:], header[:])
	binary.BigEndian.PutUint64(b[len(header):], dev)
	binary.BigEndian.PutUint64(b[len(header)+8:], ino)
	return sha256.Sum256(b[:])
}

const RetainedQualificationBinding = "LSP_TRACE_QUALIFICATION_STAGE_BINDING"
const RetainedQualificationBindingBytes = 32

// These are return boundaries, not lifecycle or publication observations.
const (
	RetainedBatchInput        byte = iota + 1
	RetainedBatchExecute           // Execute did not reach the synchronous query callback.
	RetainedBatchQueries           // callback entered, queries did not return nil
	RetainedBatchAfterQueries      // queries returned nil, Execute still failed
	RetainedBatchComplete
	RetainedBatchMaterialize
	RetainedBatchResult
)
