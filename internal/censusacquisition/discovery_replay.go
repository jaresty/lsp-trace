package censusacquisition

import (
	context "context"
	json "encoding/json"
	errors "errors"
	acquisition "lsp-trace/internal/acquisition"
	jsonrpc "lsp-trace/internal/jsonrpc"
	lsp "lsp-trace/internal/lsp"
)

// RetainedDiscoveryObservation is one retained result-payload observation, not a native
// wire receipt. Params and Result retain their exact bytes and request order.
type RetainedDiscoveryObservation struct {
	Method         string
	Params, Result []byte
	Error          string
	ErrorCode      *int
}

// RetainedDiscovery contains data only. Sources identifies the supplied snapshots;
// the enclosing record remains responsible for their content hashes and lengths.
// It cannot provide a supplier, client, enumerator, or resource-budget override.
type RetainedDiscovery struct {
	Workspace      string
	Session        SessionIdentity
	Filters        Filters
	Files, Sources []SourceFile
	Observations   []RetainedDiscoveryObservation
}

// ReplayDiscovery re-derives unbounded provider discovery using only retained
// data and the shared lexical engine. It grants no local filesystem or provider
// authority. Both discovery capabilities are required by the provider contract.
// Every observation must bind the next exact request and be consumed once.
func ReplayDiscovery(data RetainedDiscovery) (Discovery, error) {
	selected, err := SelectedSourceFiles(data.Workspace, data.Files, data.Filters)
	if err != nil {
		return Discovery{}, err
	}
	allowed := make(map[string]SourceFile, len(selected))
	for _, f := range selected {
		allowed[f.URI] = f
	}
	r := &discoveryReplay{sources: make(map[string]SourceFile, len(data.Sources)), observations: data.Observations}
	for _, f := range data.Sources {
		if want, ok := allowed[f.URI]; !ok || want != f {
			return Discovery{}, errors.New("discovery source identity mismatch")
		}
		if _, ok := r.sources[f.URI]; ok {
			return Discovery{}, errors.New("duplicate discovery source")
		}
		r.sources[f.URI] = f
	}
	a := DiscoveryAdapter{unbounded: true, Workspace: data.Workspace, Filters: data.Filters, Files: StaticFiles(data.Files), Supplier: r, Client: r}
	out, err := a.discoverRetained(context.Background(), data.Session)
	if err != nil {
		return out, err
	}
	if r.err != nil {
		return out, r.err
	}
	if r.next != len(r.observations) {
		return out, errors.New("unconsumed discovery observations")
	}
	return out, nil
}

type discoveryReplay struct {
	sources      map[string]SourceFile
	observations []RetainedDiscoveryObservation
	next         int
	err          error
}

func (*discoveryReplay) SupportsDocumentSymbols() bool { return true }

func (*discoveryReplay) SupportsCallHierarchy() bool { return true }

func (d *discoveryReplay) Supply(_ context.Context, f SourceFile) error {
	if _, ok := d.sources[f.URI]; !ok {
		return errors.New("source unavailable")
	}
	return nil
}

func (d *discoveryReplay) query(method string, params any) (acquisition.OperationValue, error) {
	if d.next >= len(d.observations) {
		d.err = errors.New("discovery replay exhausted")
		return acquisition.OperationValue{}, d.err
	}
	o := d.observations[d.next]
	d.next++
	raw, err := json.Marshal(params)
	if err != nil {
		return acquisition.OperationValue{}, err
	}
	if method != o.Method || string(raw) != string(o.Params) {
		d.err = errors.New("discovery request mismatch")
		return acquisition.OperationValue{}, d.err
	}
	if o.Error != "" {
		if o.ErrorCode != nil {
			return acquisition.OperationValue{}, &jsonrpc.Error{Code: *o.ErrorCode, Message: o.Error}
		}
		return acquisition.OperationValue{}, errors.New(o.Error)
	}
	value, err := acquisition.DecodeOperationPayload(method, o.Result)
	if err != nil {
		d.err = err
	}
	return value, err
}

func (d *discoveryReplay) DocumentSymbols(_ context.Context, p lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	v, err := d.query("textDocument/documentSymbol", p)
	if err != nil {
		return nil, err
	}
	return *v.Symbols, nil
}

func (d *discoveryReplay) PrepareCallHierarchy(_ context.Context, p lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	v, err := d.query("textDocument/prepareCallHierarchy", p)
	if err != nil {
		return nil, err
	}
	return *v.Prepared, nil
}
