package graphprovenance

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/sessionruntime"
)

// AdmitManagedReplaySupply is the managed-session owner adapter, not a universal
// provider schema. It admits original notification/content correspondence once;
// returned metadata makes no analyzed-version or producer-authentication claim.
// It performs no store, workspace or protocol lookup.
func AdmitManagedReplaySupply(rec acquisition.RequestRecord, supply acquisition.Supply) (acquisition.SupplyMetadata, error) {
	m := acquisition.SupplyMetadata{OperationID: rec.ID, URI: supply.URI, LanguageID: supply.LanguageID, SessionID: rec.Context.SessionID, Generation: rec.Context.Generation, ObservationPresent: len(supply.Observation) > 0, EvidenceBytes: rec.EvidenceBytes, Status: "NO_NOTIFICATION_OBSERVATION"}
	if rec.Method != "source/prepareDocument" || rec.Outcome != "SUCCESS" {
		return m, errors.New("not a successful supply operation")
	}
	var locator acquisition.Locator
	if json.Unmarshal(rec.Params, &locator) != nil || locator.URI != supply.URI || locator.LanguageID != "" && locator.LanguageID != supply.LanguageID {
		return m, errors.New("supply operation locator mismatch")
	}
	if len(supply.Observation) == 0 || bytes.Equal(supply.Observation, []byte("null")) {
		return m, nil
	}
	var observed sessionruntime.DocumentSupply
	decoder := json.NewDecoder(bytes.NewReader(supply.Observation))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&observed); err != nil {
		return m, err
	}
	normalized, err := json.Marshal(observed)
	if err != nil {
		return m, err
	}
	left, le := canonicalV2(normalized)
	right, re := canonicalV2(supply.Observation)
	if le != nil || re != nil || !bytes.Equal(left, right) {
		return m, errors.New("managed supply carrier mismatch")
	}
	if observed.Classification != Supplied || observed.URI != supply.URI || observed.SessionID != rec.Context.SessionID || observed.Generation != rec.Context.Generation || !utf8.Valid(observed.Content) {
		return m, errors.New("managed supply context mismatch")
	}
	receipt := Receipt{URI: supply.URI, Content: observed.Content, Supply: &SupplyMetadata{SessionID: observed.SessionID, Generation: observed.Generation, Version: observed.DocumentVersion, Method: observed.Method, Params: observed.Params}}
	if err := validateSupplyV2(&receipt); err != nil {
		return m, err
	}
	if observed.Method == "textDocument/didOpen" && supply.LanguageID != "" {
		var p struct {
			TextDocument struct {
				LanguageID string `json:"languageId"`
			} `json:"textDocument"`
		}
		if json.Unmarshal(observed.Params, &p) != nil || p.TextDocument.LanguageID != supply.LanguageID {
			return m, errors.New("managed supply language mismatch")
		}
	}
	digest := sha256.Sum256(observed.Content)
	m.Content = &sourceobject.Identity{Digest: fmt.Sprintf("sha256:%x", digest), ByteLength: uint64(len(observed.Content))}
	m.VersionKnown = true
	m.Version = int64(observed.DocumentVersion)
	m.NotificationMethod = observed.Method
	m.Status = "LSP_SUPPLIED"
	return m, nil
}
