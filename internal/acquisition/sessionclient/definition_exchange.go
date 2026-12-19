package sessionclient

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/acquisition"
	mr "lsp-trace/internal/adr0011methodresult"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	transport "lsp-trace/internal/adr0011methodtransport"
	"lsp-trace/internal/lsp"
	"lsp-trace/sessionruntime"
	"time"
)

// CanonicalDefinitionProbePrivate preserves the private qualification adapter.
func CanonicalDefinitionProbePrivate(rt Runtime) acquisition.DefinitionProbePrivate {
	return CanonicalMixedLocationProbe(rt)
}

// CanonicalMixedLocationProbe uses the resolver's retained supply, never a
// returned location, as query authority for the public mixed scheduler.
func CanonicalMixedLocationProbe(rt Runtime) acquisition.MixedLocationProbe {
	return canonicalLocationProbe(func(ctx context.Context, ac acquisition.AcquisitionContext, source sessionruntime.OwnedDocumentBinding, method string, pos lsp.Position, b int64, m int) (sessionruntime.OwnedMethodPair, mr.Result, error) {
		return observeLocations(ctx, rt, ac, source, method, pos, b, m)
	})
}

// AcquireFolderMixed runs only inside the caller's existing discovery window. No
// new session, discovery pass, graph projection, or publication is performed.
func AcquireFolderMixed(ctx context.Context, s *sessionruntime.PrivateDiscoverySession, q acquisition.Request) error {
	if s == nil {
		return errors.New("existing discovery session required")
	}
	return s.RunFolderMixed(ctx, q, FolderLocationProbePrivate(s))
}

// FolderLocationProbePrivate executes an already scheduled query inside the existing discovery window.
func FolderLocationProbePrivate(s *sessionruntime.PrivateDiscoverySession) acquisition.DefinitionProbePrivate {
	return locationProbe(s, func(ctx context.Context, ac acquisition.AcquisitionContext, source sessionruntime.OwnedDocumentBinding, method string, pos lsp.Position, b int64, m int) (sessionruntime.OwnedMethodPair, mr.Result, error) {
		p, e := s.FolderLocation(ctx, ac, source, method, pos, int(b), m)
		if e != nil {
			return p, mr.Result{}, e
		}
		locations, f := syntax.ParseRaw(p.Method, p.Result, 1000)
		if f != nil {
			acquisition.ObserveReferencesPrivate(ctx, acquisition.ReferencesDecode)
			return p, mr.Result{}, fmt.Errorf("location result: %v", f)
		}
		return p, locations, nil
	})
}

type locationObserver func(context.Context, acquisition.AcquisitionContext, sessionruntime.OwnedDocumentBinding, string, lsp.Position, int64, int) (sessionruntime.OwnedMethodPair, mr.Result, error)

func canonicalLocationProbe(observe locationObserver) acquisition.DefinitionProbePrivate {
	return locationProbe(nil, observe)
}
func locationProbe(folder *sessionruntime.PrivateDiscoverySession, observe locationObserver) acquisition.DefinitionProbePrivate {
	return func(ctx context.Context, ac acquisition.AcquisitionContext, s acquisition.Supply, method string, pos lsp.Position, capBytes, capMessages int) (acquisition.DefinitionObservation, error) {
		acquisition.ObserveReferencesPrivate(ctx, acquisition.ReferencesLocal)
		var source sessionruntime.OwnedDocumentBinding
		var compact bool
		var err error
		if folder != nil {
			source, compact, err = folder.FrozenLocationBinding(ctx, ac, s)
			if err != nil {
				return acquisition.DefinitionObservation{}, errors.New("LOCATION_SOURCE_UNAVAILABLE")
			}
		}
		if !compact {
			var d sessionruntime.DocumentSupply
			if json.Unmarshal(s.Observation, &d) != nil || d.URI != s.URI || d.SessionID != ac.SessionID || d.Generation != ac.Generation || d.Classification != "LSP_SUPPLIED" {
				return acquisition.DefinitionObservation{}, errors.New("LOCATION_SOURCE_UNAVAILABLE")
			}
			source = sessionruntime.OwnedDocumentBinding{URI: d.URI, Version: d.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(d.Content))}
		}
		// Reserve headroom for both canonical base64 encodings and keyed metadata before the effect.
		wire := (capBytes - 8192 - 8*len(source.URI)) / 4
		if wire < 1 {
			return acquisition.DefinitionObservation{}, errors.New("LOCATION_EVIDENCE_BUDGET")
		}
		acquisition.ObserveReferencesPrivate(ctx, acquisition.ReferencesUnknown)
		p, locations, e := observe(ctx, ac, source, method, pos, int64(min(wire, 1<<20)), min(capMessages, 64))
		if e != nil {
			return acquisition.DefinitionObservation{}, e
		}
		pair, e := mr.BuildOwnerPairCanonical(p)
		return acquisition.DefinitionObservation{Pair: pair, Locations: locations}, e
	}
}

// ObserveDefinitionPrivate captures one already scheduled query on an existing
// supplied document. It neither supplies a new URI nor admits a returned
// location as a next query. Callers must reserve the operation before entry.
func ObserveDefinitionPrivate(ctx context.Context, rt Runtime, ac acquisition.AcquisitionContext, source sessionruntime.OwnedDocumentBinding, pos lsp.Position, maxBytes int64, maxMessages int) (sessionruntime.OwnedMethodPair, mr.Result, error) {
	return observeLocations(ctx, rt, ac, source, transport.MethodDefinition, pos, maxBytes, maxMessages)
}
func observeLocations(ctx context.Context, rt Runtime, ac acquisition.AcquisitionContext, source sessionruntime.OwnedDocumentBinding, method string, pos lsp.Position, maxBytes int64, maxMessages int) (sessionruntime.OwnedMethodPair, mr.Result, error) {
	var zero sessionruntime.OwnedMethodPair
	if ctx == nil || ctx.Err() != nil || rt == nil || ac.SessionID == "" || ac.Generation == 0 || source.URI == "" || len(source.URI) > 4096 || source.Version <= 0 || maxBytes < 1 || maxBytes > 1<<20 || maxMessages < 1 || maxMessages > 64 {
		return zero, mr.Result{}, errors.New("invalid definition exchange bounds")
	}
	deadline, ok := ctx.Deadline()
	if !ok || !time.Now().Before(deadline) {
		return zero, mr.Result{}, errors.New("definition exchange requires live deadline")
	}
	params, e := json.Marshal(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: source.URI}, Position: pos})
	if method == transport.MethodReferences {
		params, e = json.Marshal(struct {
			lsp.PrepareCallHierarchyParams
			Context struct {
				IncludeDeclaration bool `json:"includeDeclaration"`
			} `json:"context"`
		}{PrepareCallHierarchyParams: lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: source.URI}, Position: pos}})
	} else if method != transport.MethodDefinition {
		return zero, mr.Result{}, errors.New("unsupported location query")
	}
	if e != nil {
		return zero, mr.Result{}, e
	}
	managed, ok := rt.(transport.Runtime)
	if !ok {
		return zero, mr.Result{}, errors.New("managed definition metadata unavailable")
	}
	req := transport.Request{SessionID: ac.SessionID, Generation: ac.Generation, Method: method, Params: params, Deadline: deadline, MaxBytes: maxBytes, MaxMessages: maxMessages, CaptureOwnedMethodPair: true, ExpectedOwnedDocument: &source}
	observed := transport.New(managed).Execute(ctx, req)
	if observed.Outcome() == transport.OutcomeUnsupportedCapability {
		return zero, mr.Result{}, errors.New("LOCATION_CAPABILITY_UNAVAILABLE")
	}
	if observed.FailureText() == string(sessionruntime.DocumentSupplyUnavailable) {
		return zero, mr.Result{}, errors.New("LOCATION_SOURCE_UNAVAILABLE")
	}
	p, ok := observed.OwnedPair()
	if !ok || p.Source == nil || *p.Source != source {
		return zero, mr.Result{}, fmt.Errorf("source-bound definition exchange unavailable: %s %s", observed.Outcome(), observed.FailureText())
	}
	locations, failure := mr.Parse(observed, 1000)
	if failure != nil {
		return p, mr.Result{}, fmt.Errorf("definition locations: %v", failure)
	}
	return p, locations, nil
}
