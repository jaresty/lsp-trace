package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/lsp"
)

// SymbolOriginal is supplied by the live issuer or the released partition owner.
// The predecessor is the source selected by the replay scheduler, not by the token.
type SymbolOriginal func(RequestRecord, string, Supply, int) ([]byte, error)
type symbolOwnerKey struct{}

func WithSymbolOriginal(ctx context.Context, owner SymbolOriginal) context.Context {
	return context.WithValue(ctx, symbolOwnerKey{}, owner)
}

type symbolOfferKey struct{}
type SymbolOffer struct {
	RequestID, TargetID string
	OriginalLimit       int
	Token               string
}

func ScheduledSymbolOffer(ctx context.Context) *SymbolOffer {
	o, _ := ctx.Value(symbolOfferKey{}).(*SymbolOffer)
	return o
}

func normalizedSymbolOriginal(rec RequestRecord, raw []byte, limit int) (json.RawMessage, error) {
	if len(raw) == 0 || len(raw) > limit {
		return nil, errors.New("symbol original outside response bound")
	}
	var params lsp.DocumentSymbolParams
	if err := json.Unmarshal(rec.Params, &params); err != nil {
		return nil, err
	}
	var rows []json.RawMessage
	var symbols []lsp.DocumentSymbol
	if err := validateWireShape(rec.Method, raw); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	if rows != nil {
		var err error
		symbols, err = decodeSymbolRows(params, rows)
		if err != nil {
			return nil, err
		}
	}
	out, _, err := boundedJSON(symbols, limit)
	return out, err
}
