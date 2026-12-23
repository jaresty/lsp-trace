package graphprovenance

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"

	"lsp-trace/internal/acquisition"
	mr "lsp-trace/internal/adr0011methodresult"
	"lsp-trace/internal/strictjson"
	"lsp-trace/sessionruntime"
)

// These are existing provider-owned protocol schemas, not a universal source
// receipt. Exact retained pair bytes remain the sole object; locations are
// derived by acquisition. Their reported frame facts are not authentication.
type nativeOwnerPair struct {
	Version      string
	ClaimCeiling string
	SessionID    string
	Generation   uint64
	KeyID        uint64
	Method       string
	ParamsBase64 string
	ResultBase64 string
	Write        sessionruntime.RequestWriteObservation
	Read         sessionruntime.ResponseReadObservation
	Source       *sessionruntime.OwnedDocumentBinding
}

func nativeProtocolJSON(raw []byte, v any) error {
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	if err := checkNativeShape(raw, reflect.TypeOf(v).Elem()); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v)
}
func nativeSameParams(a, b []byte) bool {
	var x, y any
	first := json.NewDecoder(bytes.NewReader(a))
	first.UseNumber()
	second := json.NewDecoder(bytes.NewReader(b))
	second.UseNumber()
	return first.Decode(&x) == nil && second.Decode(&y) == nil && reflect.DeepEqual(x, y)
}
func validateNativeProtocols(ledger acquisition.SemanticLedger) error {
	sources := map[string]*acquisition.SourceObservation{}
	for _, o := range ledger.Observations {
		if o.Source != nil {
			sources[o.ID] = o.Source
		}
		if o.ProtocolKind != "LSP_LOCATION_PAIR" {
			continue
		}
		source := sources[o.ProtocolSourceID]
		if source == nil {
			return errors.New("missing location source predecessor")
		}
		var tag struct{ Version string }
		if err := json.Unmarshal(o.Protocol, &tag); err != nil {
			return err
		}
		switch tag.Version {
		case "":
			// The existing syntax-only controlled adapter has precisely this shape.
			var pair struct{ ResultBase64 []byte }
			if err := nativeProtocolJSON(o.Protocol, &pair); err != nil {
				return err
			}
		case mr.OwnerPairCanonicalVersion:
			var p nativeOwnerPair
			if err := nativeProtocolJSON(o.Protocol, &p); err != nil {
				return err
			}
			params, err := base64.StdEncoding.DecodeString(p.ParamsBase64)
			if err != nil {
				return err
			}
			result, err := base64.StdEncoding.DecodeString(p.ResultBase64)
			if err != nil {
				return err
			}
			if p.SessionID != ledger.Intent.Request.Context.SessionID || p.Generation != ledger.Intent.Request.Context.Generation || p.Method != o.Method || !nativeSameParams(params, o.Params) {
				return errors.New("native owner-pair context/method/params mismatch")
			}
			if p.Source != nil && (source.Content == nil || source.Version == nil || p.Source.URI != source.URI || int64(p.Source.Version) != *source.Version || p.Source.SHA256 != source.Content.Digest) {
				return errors.New("native owner-pair source identity/version mismatch")
			}
			// Legacy RawMessage embedding can remove the canonical outer newline.
			// Verify the known schema's canonical projection, not an invented source
			// receipt or a claim about original transport serialization charges.
			canonical, err := json.Marshal(p)
			if err != nil {
				return err
			}
			expected := mr.OwnerPairExpected{SessionID: p.SessionID, Generation: p.Generation, KeyID: p.KeyID, Method: p.Method, Params: params, Result: result, Write: p.Write, Read: p.Read, Source: p.Source}
			if err = mr.VerifyOwnerPairCanonical(append(canonical, '\n'), expected); err != nil {
				return err
			}
		case mr.CanonicalCandidateVersion:
			var p mr.CanonicalCandidate
			if err := nativeProtocolJSON(o.Protocol, &p); err != nil {
				return err
			}
			params, err := base64.StdEncoding.DecodeString(p.ParamsBase64)
			if err != nil {
				return err
			}
			if p.SessionID != ledger.Intent.Request.Context.SessionID || p.Generation != ledger.Intent.Request.Context.Generation || p.Method != o.Method || p.QueryURI != source.URI || p.PositionEncoding != ledger.Intent.Request.Context.PositionEncoding || !nativeSameParams(params, o.Params) {
				return errors.New("native candidate context/method/params mismatch")
			}
			canonical, err := json.Marshal(p)
			if err != nil {
				return err
			}
			if _, err = mr.VerifyCanonicalCandidate(append(canonical, '\n')); err != nil {
				return err
			}
		default:
			return errors.New("unsupported native location-pair schema")
		}
	}
	return nil
}
