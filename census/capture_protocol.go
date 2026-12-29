package census

import (
	"bytes"
	"context"
	"encoding/json"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/sourceobject"
)

// CaptureProtocolReference names exact submitted params and original result-token
// bytes. Zero-length results on client errors are still exact retained objects.
// These are not transport frames, IDs, or original error envelopes.
type CaptureProtocolReference struct {
	ID     string
	Params sourceobject.Identity
	Result sourceobject.Identity
}
type CaptureOriginals struct {
	Initialization sourceobject.Identity
	Initialize     CaptureProtocolReference
	Observations   []CaptureProtocolReference
}

func retainCaptureOriginals(state provider.CaptureState, objects Objects) (CaptureOriginals, error) {
	var out CaptureOriginals
	raw, _ := json.Marshal(state.Initialization)
	var err error
	out.Initialization, err = objects.Publish(raw)
	if err != nil {
		return out, err
	}
	pair := func(id string, p, r []byte) (CaptureProtocolReference, error) {
		a, err := objects.Publish(p)
		if err != nil {
			return CaptureProtocolReference{}, err
		}
		b, err := objects.Publish(r)
		return CaptureProtocolReference{id, a, b}, err
	}
	out.Initialize, err = pair("initialize", state.Initialization.Params, state.Initialization.Result)
	if err != nil {
		return out, err
	}
	for _, a := range state.Attempts {
		ref, err := pair(a.ID, a.Params, a.Result)
		if err != nil {
			return out, err
		}
		out.Observations = append(out.Observations, ref)
	}
	return out, nil
}
func verifyCaptureOriginals(ctx context.Context, originals CaptureOriginals, state provider.CaptureState, objects Objects) error {
	lookup := Lookup{ctx, objects}
	raw, err := lookup.Get(originals.Initialization)
	if err != nil {
		return err
	}
	expected, _ := json.Marshal(state.Initialization)
	if !bytes.Equal(raw.Bytes, expected) {
		return ErrInvalid
	}
	pair := func(ref CaptureProtocolReference, id string, p, r []byte) error {
		if ref.ID != id {
			return ErrInvalid
		}
		a, err := lookup.Get(ref.Params)
		if err != nil {
			return err
		}
		b, err := lookup.Get(ref.Result)
		if err != nil {
			return err
		}
		if !bytes.Equal(a.Bytes, p) || !bytes.Equal(b.Bytes, r) {
			return ErrInvalid
		}
		return nil
	}
	if err := pair(originals.Initialize, "initialize", state.Initialization.Params, state.Initialization.Result); err != nil {
		return err
	}
	if len(originals.Observations) != len(state.Attempts) {
		return ErrInvalid
	}
	for i, a := range state.Attempts {
		if err := pair(originals.Observations[i], a.ID, a.Params, a.Result); err != nil {
			return err
		}
	}
	return nil
}
