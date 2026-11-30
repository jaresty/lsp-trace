package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"lsp-trace/internal/referencegrouping"
	"lsp-trace/sessionruntime"
)

// Explicit read-path disposition for the preserved, unaccepted V2 candidate.
var ErrInventoryUnsupportedRetentionPolicy = errors.New("unsupported inventory retention policy: unaccepted v2 candidate")

const InventoryOriginalRetentionPolicyV3 = "lsp-trace.frame-original-retention.v3"
const retainedOriginalEnvelopeSchemaV3 = "lsp-trace.retained-directional-original.v3"
const retainedBatchSchemaOriginalsV3 = "lsp-trace.inventory-retained-batch.v3"
const retainedPrefixSchemaOriginalsV3 = "lsp-trace.inventory-retained-prefix.v3"
const retainedOriginalMaxBytesV3 = 1 << 20

// V3 is a distinct representation, not a reinterpretation or repair of V2.
// Frames contains captured origin metadata and ordered protocol frames only.
// The disposable decoded interface never appears in this record.
type retainedOriginalEnvelopeV3 struct {
	Schema, Disposition, Completeness string
	Binding                           retainedOriginalBindingV2
	Frames                            sessionruntime.PrivateDirectionalOriginalFramesV3
}

func validOriginalBindingV3(b retainedOriginalBindingV2) bool {
	return b.Policy == InventoryOriginalRetentionPolicyV3 && b.RunID != "" && len(b.RunID) <= 128 && hashV2(b.ParentHead) && hashV2("sha256:"+b.ConfigID) && b.BatchOrdinal >= 0 && b.BatchOrdinal < 1<<20
}

func encodeRetainedOriginalV3(f sessionruntime.PrivateDirectionalOriginalFramesV3, b retainedOriginalBindingV2) ([]byte, sessionruntime.PrivateDirectionalEvidenceViewV2, error) {
	bad := func() ([]byte, sessionruntime.PrivateDirectionalEvidenceViewV2, error) {
		return nil, sessionruntime.PrivateDirectionalEvidenceViewV2{}, ErrPrivateNativeConstructorV2
	}
	e := retainedOriginalEnvelopeV3{Schema: retainedOriginalEnvelopeSchemaV3, Disposition: OriginalRetainedUnconvertedV2, Completeness: "UNKNOWN", Binding: b, Frames: f}
	if !validOriginalBindingV3(b) {
		return bad()
	}
	if _, ok := referencegrouping.PrivateNativeEncodedBoundV2(e, retainedOriginalMaxBytesV3); !ok {
		return bad()
	}
	v, ok := sessionruntime.DerivePrivateDirectionalOriginalV3(f)
	if !ok {
		return bad()
	}
	raw, err := json.Marshal(e)
	if err != nil || len(raw) > retainedOriginalMaxBytesV3 {
		return bad()
	}
	return raw, v, nil
}

// Caller reserves parser work before this entry, including strict outer decode.
// Expected bindings come from the independently checked immutable policy/claim.
func decodeRetainedOriginalV3(ctx context.Context, raw []byte, b retainedOriginalBindingV2) (sessionruntime.PrivateDirectionalEvidenceViewV2, error) {
	bad := func() (sessionruntime.PrivateDirectionalEvidenceViewV2, error) {
		return sessionruntime.PrivateDirectionalEvidenceViewV2{}, ErrPrivateDiscoveryOperationV2
	}
	if !validOriginalBindingV3(b) || len(raw) == 0 || len(raw) > retainedOriginalMaxBytesV3 {
		return bad()
	}
	var e retainedOriginalEnvelopeV3
	if retainedDecodeContextV1(ctx, raw, &e, true) != nil || e.Schema != retainedOriginalEnvelopeSchemaV3 || e.Disposition != OriginalRetainedUnconvertedV2 || e.Completeness != "UNKNOWN" || e.Binding != b {
		return bad()
	}
	v, ok := sessionruntime.DerivePrivateDirectionalOriginalV3(e.Frames)
	if !ok || ctx.Err() != nil {
		return bad()
	}
	return v, nil
}

// retainedEmptyResultV3 classifies a freshly frame-derived, already valid JSON
// result. It does not validate nonempty values or grant protocol acceptance:
// DerivePrivateDirectionalOriginalV3 has established valid JSON before either
// consumer calls it. Standard-library token decoding recognizes empty array
// and null; closing-token/EOF checks also reject malformed empty candidates.
// It is deliberately not a replacement for prior full-frame JSON validation.
// The bounded decoder's buffering, copies and token work are separately funded
// by originalV3ClassificationPasses/Scratch. Original bytes remain unchanged.
// jsontext is used only for this V3 classification. Legacy classification and
// encoding/json v1 marshaling/outer historical decoding remain unchanged.
func retainedEmptyResultV3(raw []byte) bool {
	if len(raw) == 0 || len(raw) > sessionruntime.PrivateDirectionalFrameBytesV3 {
		return false
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.ReadToken()
	if err != nil {
		return false
	}
	if token.Kind() != 'n' {
		if token.Kind() != '[' || decoder.PeekKind() != ']' {
			return false
		}
		end, err := decoder.ReadToken()
		if err != nil || end.Kind() != ']' {
			return false
		}
	}
	_, err = decoder.ReadToken()
	return err == io.EOF
}

func originalRetentionStateMatchesV3(state *InventoryLinuxStateV1, policy *InventoryLinuxConfigV1) bool {
	if state == nil {
		return true
	}
	if originalPolicyV3(policy) == InventoryOriginalRetentionPolicyV3 {
		return state.OriginalRetention == InventoryOriginalRetentionPolicyV3
	}
	return state.OriginalRetention == ""
}

func retainedOriginalSchemaForBatchV3(batch string) string {
	switch batch {
	case retainedBatchSchemaOriginalsV2:
		return "" // unsupported, no migration or comparator invocation
	case retainedBatchSchemaOriginalsV3:
		return retainedOriginalEnvelopeSchemaV3
	}
	return ""
}
