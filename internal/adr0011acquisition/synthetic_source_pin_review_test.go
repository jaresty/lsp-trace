package adr0011acquisition

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReviewedSyntheticSourcePin(t *testing.T) {
	got, err := reviewedSyntheticSourcePin()
	if err != nil || got != reviewedSyntheticSourceDigest {
		t.Fatalf("reviewed source pin: %s %v", got, err)
	}
}

const reviewedSyntheticSourceDigest = "sha256:bee4b814ee8bd2137d9bc9779dc74298f6ef68122860555dd332630a04b4520b"
const reviewedSyntheticManifestHash = "62942f42afaeb42834d8e2d60ef603d6d10c10583fb5d3061c3945f33df8485b"
const reviewedSyntheticReviewHash = "e8d1fad906765370ae2d99d5652d239f6a831c1560b220064abcb581b29659a8"
const reviewedSyntheticSourceCount = 256
const reviewedSyntheticSourceBytes = 2442727

// Only tests select this producer-candidate expectation; independent review is pending.
// It is not a binary identity, production pin or public issuer.
func reviewedSyntheticSourcePin() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errSyntheticSourcePin
	}
	qualificationDir := filepath.Join(filepath.Dir(file), "..", "..", "docs", "qualification")
	manifestPath := filepath.Join(qualificationDir, "adr0011-synthetic-source-pin.62942f42afaeb428.manifest.json")
	b, err := os.ReadFile(manifestPath)
	if err != nil || len(b) > 1<<20 || len(b) == 0 {
		return "", errSyntheticSourcePin
	}
	review, err := os.ReadFile(filepath.Join(qualificationDir, "adr0011-synthetic-source-pin.62942f42afaeb428.review.md"))
	if err != nil || len(review) > 1<<20 || len(review) == 0 {
		return "", errSyntheticSourcePin
	}
	reviewDigest := sha256.Sum256(review)
	if hex.EncodeToString(reviewDigest[:]) != reviewedSyntheticReviewHash {
		return "", errSyntheticSourcePin
	}
	digest := sha256.Sum256(b)
	if hex.EncodeToString(digest[:]) != reviewedSyntheticManifestHash {
		return "", errSyntheticSourcePin
	}
	var manifest struct {
		SchemaVersion string `json:"schema_version"`
		Digest        string `json:"digest"`
		Files         []struct {
			Path       string `json:"path"`
			ByteLength uint64 `json:"byte_length"`
			SHA256     string `json:"sha256"`
		} `json:"files"`
	}
	if json.Unmarshal(b, &manifest) != nil || manifest.SchemaVersion != "ADR0011_SYNTHETIC_SOURCE_PIN_V1" || manifest.Digest != reviewedSyntheticSourceDigest || len(manifest.Files) != reviewedSyntheticSourceCount {
		return "", errSyntheticSourcePin
	}
	entries := make([]SyntheticSourceEntry, 0, len(manifest.Files))
	var totalBytes uint64
	for _, f := range manifest.Files {
		totalBytes += f.ByteLength
		if !strings.HasPrefix(f.SHA256, "sha256:") {
			return "", errSyntheticSourcePin
		}
		raw, err := hex.DecodeString(strings.TrimPrefix(f.SHA256, "sha256:"))
		if err != nil || len(raw) != 32 {
			return "", errSyntheticSourcePin
		}
		var hash [32]byte
		copy(hash[:], raw)
		entries = append(entries, SyntheticSourceEntry{Path: f.Path, ByteLength: f.ByteLength, SHA256: hash})
	}
	if totalBytes != reviewedSyntheticSourceBytes {
		return "", errSyntheticSourcePin
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(reviewedSyntheticSourceDigest, "sha256:"))
	if err != nil || len(raw) != 32 {
		return "", errors.New("invalid test pin")
	}
	var expected [32]byte
	copy(expected[:], raw)
	if err := VerifySyntheticSourcePin(entries, expected); err != nil {
		return "", err
	}
	return reviewedSyntheticSourceDigest, nil
}
