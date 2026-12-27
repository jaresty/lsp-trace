package publication

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"golang.org/x/text/unicode/norm"
	"strings"
)

func DigestForTest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Only reserved-name comparison uses this normalization. Never a filename/ID transform.
func canonicalFinalComponent(name string) string { return strings.ToLower(norm.NFC.String(name)) }

var ErrBoundFilePolicy = errors.New("bound file policy violation")
var ErrBoundFileLimit = errors.New("object/read SIZE LIMIT exceeded")
var ErrBoundFileLength = errors.New("bound file exact length mismatch")

func validBoundPublicationSize(length uint64) bool {
	return length < uint64(1<<63-1) && length < uint64(^uint(0)>>1)
}
