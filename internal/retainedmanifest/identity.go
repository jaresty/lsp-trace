package retainedmanifest

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Current native-reference semantic ceiling and identity primitives.
const (
	SemanticOwner       = "CUSTODY_AND_AVAILABILITY_ONLY"
	SourceGraphComplete = "UNKNOWN"
)

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
func canonicalDigest(value string) bool {
	if len(value) != len("sha256:")+sha256.Size*2 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
	return err == nil
}
func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
