package census

import (
	"context"
	"errors"
)

// CaptureProjection is a freshly validated shared observation view. Its exported
// fields are evidence, not an authority token; every public read reopens the ref.
type CaptureProjection struct {
	Inspection    CaptureInspection
	Symbols       CaptureSymbols
	Relationships CaptureRelationships
}

func ProjectCaptureReference(ctx context.Context, ref Reference, d Dependencies) (CaptureProjection, error) {
	var out CaptureProjection
	view, err := InspectCaptureReference(ctx, ref, d)
	if err != nil {
		return out, err
	}
	symbols, err := listCaptureSymbolsView(ctx, view, CaptureSymbolsRequest{})
	if err != nil {
		return out, err
	}
	relationships, err := listCaptureRelationshipsView(ctx, view, CaptureRelationshipsRequest{})
	if err != nil {
		return out, err
	}
	out = CaptureProjection{view, symbols, relationships}
	return out, ctx.Err()
}

// ReadCaptureOccurrenceReference binds an exact observed extent to freshly checked
// committed source. Support is explicit; callers cannot turn support into selection.
func ReadCaptureOccurrenceReference(ctx context.Context, ref Reference, d Dependencies, token string, support bool) (CaptureSymbol, CaptureSourceRange, error) {
	var source CaptureSourceRange
	view, err := InspectCaptureReference(ctx, ref, d)
	if err != nil {
		return CaptureSymbol{}, source, err
	}
	symbol, err := inspectCaptureSymbolView(ctx, view, token)
	if err != nil {
		return symbol, source, err
	}
	if !symbol.Readable || symbol.Range == nil {
		return symbol, source, errors.New("capture source: occurrence extent unavailable")
	}
	request := CaptureSourceRequest{Path: symbol.Path, Encoding: symbol.Encoding, Range: *symbol.Range}
	source, err = readCaptureSourceScopeView(ctx, view, request, support)
	return symbol, source, err
}
