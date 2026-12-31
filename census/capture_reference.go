package census

import (
	"context"
	"errors"

	"lsp-trace/internal/capturegit"
)

// CaptureProjection is a freshly validated shared observation view. Its exported
// fields are evidence, not an authority token; every public read reopens the ref.
type CaptureProjection struct {
	Inspection    CaptureInspection
	Symbols       CaptureSymbols
	Relationships CaptureRelationships
	Calls         []CaptureCallObservation
}

// CaptureCallObservation retains an attempt even when no relationship rows exist.
// Diagnostics are query/global shape failures, not evidence of successful emptiness.
type CaptureCallObservation struct {
	Attempt       CaptureRelationshipAttempt
	Query         CaptureRelationshipQuery
	Diagnostics   []string
	Relationships []string
}

func ProjectCaptureReference(ctx context.Context, ref Reference, d Dependencies) (CaptureProjection, error) {
	return projectCaptureReference(ctx, ref, d, nil)
}

// ProjectCaptureReferenceForInventoryRead is an internal-use bridge. The internal
// capability is never returned in evidence; ordinary public reads omit it.
func ProjectCaptureReferenceForInventoryRead(ctx context.Context, ref Reference, d Dependencies, scope *capturegit.ReadScope) (CaptureProjection, error) {
	if scope == nil {
		return CaptureProjection{}, ErrInvalid
	}
	return projectCaptureReference(ctx, ref, d, scope)
}
func projectCaptureReference(ctx context.Context, ref Reference, d Dependencies, scope *capturegit.ReadScope) (CaptureProjection, error) {
	if err := scope.Err(); err != nil {
		return CaptureProjection{}, err
	}
	var out CaptureProjection
	view, err := InspectCaptureReference(ctx, ref, d)
	if err != nil {
		return out, err
	}
	// A combined projection may reuse exact, successfully verified Git bytes,
	// but every observation still runs its own qualification against those bytes.
	// Keep this lifetime explicit and local: never pass it through ctx to external
	// dependencies, retain it across ordinary operations, or close a caller's scope.
	if scope == nil {
		scope = capturegit.NewReadScope(ctx)
		defer scope.Close()
	}
	symbols, err := listCaptureSymbolsView(ctx, view, CaptureSymbolsRequest{}, scope)
	if err != nil {
		return out, err
	}
	relationships, err := listCaptureRelationshipsView(ctx, view, CaptureRelationshipsRequest{}, scope)
	if err != nil {
		return out, err
	}
	out = CaptureProjection{Inspection: view, Symbols: symbols, Relationships: relationships, Calls: []CaptureCallObservation{}}
	if view.State != nil {
		for _, availability := range relationships.Availability {
			if availability.Method != "callHierarchy/incomingCalls" && availability.Method != "callHierarchy/outgoingCalls" {
				continue
			}
			for _, attempt := range availability.Attempts {
				if err := ctx.Err(); err != nil {
					return CaptureProjection{}, err
				}
				a := view.State.Attempts[attempt.Locator.Attempt]
				query, diagnostics := captureCallQuery(a, symbols.Occurrences, view.State.Attempts)
				call := CaptureCallObservation{Attempt: attempt, Query: query, Diagnostics: diagnostics, Relationships: []string{}}
				for _, row := range relationships.Occurrences {
					if row.Locator.ID == a.ID {
						call.Relationships = append(call.Relationships, row.Occurrence)
					}
				}
				out.Calls = append(out.Calls, call)
			}
		}
	}
	return out, ctx.Err()
}

// ReadCaptureOccurrenceReference binds an exact observed extent to freshly checked
// committed source. Support is explicit; callers cannot turn support into selection.
func ReadCaptureOccurrenceReference(ctx context.Context, ref Reference, d Dependencies, token string, support bool) (CaptureSymbol, CaptureSourceRange, error) {
	return readCaptureOccurrenceReference(ctx, ref, d, token, support, nil)
}

// ReadCaptureOccurrenceReferenceForInventoryRead shares the ordinary validation
// algorithm, with only Git byte resolution scoped by the inventory owner.
func ReadCaptureOccurrenceReferenceForInventoryRead(ctx context.Context, ref Reference, d Dependencies, token string, support bool, scope *capturegit.ReadScope) (CaptureSymbol, CaptureSourceRange, error) {
	if scope == nil {
		return CaptureSymbol{}, CaptureSourceRange{}, ErrInvalid
	}
	return readCaptureOccurrenceReference(ctx, ref, d, token, support, scope)
}
func readCaptureOccurrenceReference(ctx context.Context, ref Reference, d Dependencies, token string, support bool, scope *capturegit.ReadScope) (CaptureSymbol, CaptureSourceRange, error) {
	if err := scope.Err(); err != nil {
		return CaptureSymbol{}, CaptureSourceRange{}, err
	}
	var source CaptureSourceRange
	view, err := InspectCaptureReference(ctx, ref, d)
	if err != nil {
		return CaptureSymbol{}, source, err
	}
	// Reuse only verified Git bytes within this exact read; every same-binding
	// observation still receives qualification. Never retain a scope across ordinary
	// operations, pass it through ctx, or close a caller-owned scope.
	if scope == nil {
		scope = capturegit.NewReadScope(ctx)
		defer scope.Close()
	}
	symbol, err := inspectCaptureOccurrenceView(ctx, view, token, scope)
	if err != nil {
		return symbol, source, err
	}
	if !symbol.Readable || symbol.Range == nil {
		return symbol, source, errors.New("capture source: occurrence extent unavailable")
	}
	request := CaptureSourceRequest{Path: symbol.Path, Encoding: symbol.Encoding, Range: *symbol.Range}
	source, err = readCaptureSourceScopeView(ctx, view, request, support, scope)
	return symbol, source, err
}
