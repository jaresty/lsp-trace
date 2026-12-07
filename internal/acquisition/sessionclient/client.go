// Package sessionclient binds the neutral acquisition coordinator to an existing
// exact managed runtime. It imports neither incomingops nor sliceops.
package sessionclient

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/directionalraw"
	"lsp-trace/sessionruntime"
)

type Runtime interface {
	RoundTrip(context.Context, sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult
}
type documentRuntime interface {
	PrepareDocument(context.Context, sessionruntime.DocumentRequest) sessionruntime.DocumentResult
}

// New uses the coordinator's declared exact generation and request context on
// each call. Runtime, not the coordinator, validates that generation's authority.
func New(runtime Runtime) acquisition.Client {
	// Sequence is deterministic within this acquisition-client owner. It is not a
	// process-global order and therefore does not race unrelated acquisitions.
	var sequence atomic.Uint64
	client := acquisition.NewWireClient(func(ctx context.Context, r acquisition.WireRequest) (json.RawMessage, error) {
		deadline, _ := ctx.Deadline()
		req := sessionruntime.RoundTripRequest{SessionID: r.Context.SessionID, Generation: r.Context.Generation, Method: r.Method, Params: r.Params, Deadline: deadline, MaxMessages: r.MaxMessages, MaxBytes: int64(r.MaxBytes), DiagnosticSequence: sequence.Add(1)}
		if supply, ok := acquisition.DefinitionPrepareSource(ctx); ok {
			var d sessionruntime.DocumentSupply
			if r.Method != "textDocument/prepareCallHierarchy" || json.Unmarshal(supply.Observation, &d) != nil || d.URI != supply.URI || d.SessionID != r.Context.SessionID || d.Generation != r.Context.Generation || d.Classification != "LSP_SUPPLIED" {
				return nil, fmt.Errorf("target source unavailable")
			}
			req.ExpectedOwnedDocument = &sessionruntime.OwnedDocumentBinding{URI: d.URI, Version: d.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(d.Content))}
		}
		result := runtime.RoundTrip(ctx, req)
		if result.Failure != "" {
			return nil, fmt.Errorf("%s", result.Failure)
		}
		if result.ServerError != nil {
			return nil, fmt.Errorf("json-rpc error %d: %s", result.ServerError.Code, result.ServerError.Message)
		}
		return result.Result, nil
	})
	if directional, ok := runtime.(interface {
		RoundTripDirectionalPrivate(context.Context, sessionruntime.RoundTripRequest) (sessionruntime.RoundTripResult, directionalraw.Lease)
	}); ok {
		client.SetDirectionalPrivate(func(ctx context.Context, r acquisition.WireRequest) (directionalraw.Lease, error) {
			deadline, _ := ctx.Deadline()
			result, lease := directional.RoundTripDirectionalPrivate(ctx, sessionruntime.RoundTripRequest{SessionID: r.Context.SessionID, Generation: r.Context.Generation, Method: r.Method, Params: r.Params, Deadline: deadline, MaxMessages: r.MaxMessages, MaxBytes: int64(r.MaxBytes)})
			if result.Failure != "" {
				return lease, fmt.Errorf("%s", result.Failure)
			}
			if result.ServerError != nil {
				return lease, fmt.Errorf("json-rpc error %d", result.ServerError.Code)
			}
			return lease, nil
		})
	}
	supplier, ok := runtime.(documentRuntime)
	if !ok {
		return client
	}
	var supplyMu sync.Mutex
	seenSupply := make(map[string]int)
	return acquisition.WithDocumentSupply(client, func(ctx context.Context, a acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
		req := sessionruntime.DocumentRequest{SessionID: a.SessionID, Generation: a.Generation, URI: l.URI, LanguageID: l.LanguageID, CaptureSupply: true}
		if budget, bound := acquisition.DefinitionSupplyBudget(ctx); bound {
			n := (budget - 8192 - 16*(len(l.URI)+len(a.SessionID))) / 8
			if n < 1 {
				return acquisition.Supply{}, fmt.Errorf("definition source evidence capacity unavailable")
			}
			req.PreparedNoFollow = true
			req.PrivateSourceByteLimit = min(n, sessionruntime.MaxDocumentSupplyBytes)
		}
		document := supplier.PrepareDocument(ctx, req)
		if document.Failure != "" {
			return acquisition.Supply{}, fmt.Errorf("%s", document.Failure)
		}
		var observation json.RawMessage
		if document.Supply != nil {
			supplyMu.Lock()
			alreadySeen := seenSupply[document.Supply.URI] == document.Supply.DocumentVersion
			if !alreadySeen {
				seenSupply[document.Supply.URI] = document.Supply.DocumentVersion
			}
			supplyMu.Unlock()
			if !alreadySeen {
				var err error
				observation, err = json.Marshal(document.Supply)
				if err != nil {
					return acquisition.Supply{}, err
				}
			}
		}
		return acquisition.Supply{URI: document.URI, LanguageID: document.LanguageID, Observation: observation}, nil
	})
}
