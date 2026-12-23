// Package retainedresolver resolves source bytes under exact retained-manifest
// custody. It never reads a working-tree path, contacts a network, or falls
// through between storage classes.
package retainedresolver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"lsp-trace/internal/retainedlifecycle"
	"lsp-trace/internal/sourceobject"
)

type Code string

const (
	CodeInvalidRequest   Code = "INVALID_REQUEST"
	CodeManifestMismatch Code = "MANIFEST_MISMATCH"
	CodeEntryMissing     Code = "ENTRY_MISSING"
	CodeUnavailable      Code = "UNAVAILABLE"
	CodeClassMismatch    Code = "STORAGE_CLASS_MISMATCH"
	CodeCustodyMismatch  Code = "CUSTODY_MISMATCH"
	CodeResolutionFailed Code = "RESOLUTION_FAILED"
	CodeIdentityMismatch Code = "IDENTITY_MISMATCH"
	CodeMissing          Code = "MISSING"
	CodeCorrupt          Code = "CORRUPT"
	CodeWithheld         Code = "WITHHELD"
	CodeCollected        Code = "COLLECTED"
	CodeShallowHistory   Code = "SHALLOW_HISTORY"
	CodeRewrittenHistory Code = "REWRITTEN_HISTORY"
	CodeGCCollected      Code = "GC_COLLECTED"
	CodeDeleted          Code = "DELETED"
	CodeLimit            Code = "LIMIT"
)

type Error struct {
	Code  Code
	cause error
}

func (e *Error) Error() string          { return string(e.Code) }
func (e *Error) Unwrap() error          { return e.cause }
func fail(code Code, cause error) error { return &Error{Code: code, cause: cause} }
func IsCode(err error, code Code) bool {
	var typed *Error
	return errors.As(err, &typed) && typed.Code == code
}

type ObjectLookup interface {
	Get(sourceobject.Identity) (sourceobject.Object, error)
}

type Dependencies struct {
	Objects   ObjectLookup
	Lifecycle retainedlifecycle.Classifier
}

type Result struct {
	EntryID         string
	StorageClass    string
	CustodyIdentity string
	Object          sourceobject.Object
}

func ContentCustodyIdentity(class string, id sourceobject.Identity) string {
	raw, _ := json.Marshal(struct {
		Class  string                `json:"storage_class"`
		Source sourceobject.Identity `json:"source_identity"`
	}{class, id})
	return domainDigest("lsp-trace-retained-object-custody-v1", raw)
}

func domainDigest(domain string, raw []byte) string {
	preimage := append(append([]byte(domain), 0), raw...)
	return digest(preimage)
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func classifyLifecycle(state retainedlifecycle.State) error {
	switch state {
	case retainedlifecycle.StateUnknown:
		return nil
	case retainedlifecycle.StateMissing:
		return fail(CodeMissing, errors.New("retained object is missing"))
	case retainedlifecycle.StateCorrupt:
		return fail(CodeCorrupt, errors.New("retained object is corrupt"))
	case retainedlifecycle.StateWithheld:
		return fail(CodeWithheld, errors.New("retained object is withheld"))
	case retainedlifecycle.StateCollected:
		return fail(CodeCollected, errors.New("retained object is collected"))
	case retainedlifecycle.StateShallowHistory:
		return fail(CodeShallowHistory, errors.New("retained Git history is shallow"))
	case retainedlifecycle.StateRewrittenHistory:
		return fail(CodeRewrittenHistory, errors.New("retained Git history was rewritten"))
	case retainedlifecycle.StateGCCollected:
		return fail(CodeGCCollected, errors.New("retained Git object was garbage collected"))
	case retainedlifecycle.StateDeleted:
		return fail(CodeDeleted, errors.New("retained object was explicitly deleted"))
	default:
		return fail(CodeResolutionFailed, errors.New("invalid retained lifecycle state"))
	}
}

func classifyLookup(err error) error {
	switch {
	case sourceobject.IsCode(err, sourceobject.CodeMissing):
		return fail(CodeMissing, err)
	case sourceobject.IsCode(err, sourceobject.CodeCorrupt):
		return fail(CodeCorrupt, err)
	case sourceobject.IsCode(err, sourceobject.CodeLimit):
		return fail(CodeLimit, err)
	}
	var typed *Error
	if errors.As(err, &typed) {
		return err
	}
	return fail(CodeResolutionFailed, err)
}
