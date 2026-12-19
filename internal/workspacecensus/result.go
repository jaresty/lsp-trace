// Package workspacecensus owns transport-neutral public workspace census
// assembly and verified publication. It does not own acquisition or root lifetime.
package workspacecensus

import (
	"encoding/hex"
	"errors"
	"strings"

	"lsp-trace/internal/captureset"
	"lsp-trace/internal/publication"
)

const ResultVersion = "lsp-trace.workspace-census-result.v1"
const DiagnosticVersion = "lsp-trace.workspace-census-diagnostic.v1"

// Result is not the private V5 continuation contract. The receipt digest
// describes the committed root; BundleSHA256 describes the exact paged stream.
type Result struct {
	SchemaVersion    string                `json:"schema_version"`
	Status           string                `json:"status"`
	Completion       string                `json:"completion"`
	CensusID         string                `json:"census_id"`
	Manifest         captureset.ManifestV2 `json:"manifest"`
	Publication      PublicationReceipt    `json:"publication"`
	BundleSHA256     string                `json:"bundle_sha256"`
	BundleByteLength uint64                `json:"bundle_byte_length"`
}

// PublicationReceipt.CloseStatus describes the published file, NOT Root.Close.
type PublicationReceipt struct {
	FinalSelector       string `json:"selector"`
	Digest              string `json:"root_sha256"`
	ByteLength          uint64 `json:"root_byte_length"`
	Mechanism           string `json:"mechanism"`
	NamespaceAtomic     bool   `json:"namespace_atomic"`
	CrashDurability     string `json:"crash_durability"`
	DirectorySyncStatus string `json:"directory_sync_status"`
	CloseStatus         string `json:"close_status"`
	VerificationStatus  string `json:"verification_status"`
}

type Diagnostic struct {
	SchemaVersion string `json:"schema_version"`
	Code          string `json:"code"`
	Committed     bool   `json:"committed"`
	Retry         bool   `json:"retry"`
	Selector      string `json:"selector,omitempty"`
}

// Outcome contains either Result or Diagnostic. Adapters serialize the selected
// value, not this envelope, after completing their own lifecycle cleanup.
type Outcome struct {
	Result     *Result
	Diagnostic *Diagnostic
}

// Failure never authorizes retry. A committed diagnostic retains its selector.
func Failure(code string, committed bool, selector string) Outcome {
	return Outcome{Diagnostic: &Diagnostic{SchemaVersion: DiagnosticVersion, Code: code, Committed: committed, Selector: selector}}
}

func ValidateResult(r Result) error {
	if r.SchemaVersion != ResultVersion || r.Status != "PUBLISHED" || r.Completion != "BATCH_ACCOUNTING_COMPLETE_NOT_FACET_COMPLETENESS" || r.CensusID == "" || r.BundleByteLength == 0 || !digestValid(r.BundleSHA256) {
		return errors.New("invalid workspace result")
	}
	if err := captureset.ValidateManifestV2(r.Manifest); err != nil {
		return err
	}
	p := r.Publication
	if p.FinalSelector != captureset.CaptureSetPublicationSelectorV2(r.Manifest) || p.VerificationStatus != "VERIFIED" || !p.NamespaceAtomic || p.DirectorySyncStatus != publication.DirectorySyncComplete || p.CloseStatus != publication.CloseComplete || p.ByteLength == 0 || !digestValid(p.Digest) {
		return errors.New("invalid workspace receipt")
	}
	return nil
}

func digestValid(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value[7:])
	return err == nil
}
