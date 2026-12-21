package provider

import (
	"context"
	"encoding/json"
	"errors"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
)

// Successful source acquisition requires both capabilities. Replay consumes only
// recorded discovery queries and supplied source snapshots; it cannot dispatch.
type discoveryReplay struct {
	sources      map[string]Source
	observations []Observation
	next         int
	err          error
}

func (*discoveryReplay) SupportsDocumentSymbols() bool { return true }
func (*discoveryReplay) SupportsCallHierarchy() bool   { return true }
func (d *discoveryReplay) Supply(_ context.Context, f censusacquisition.SourceFile) error {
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
	return acquisition.DecodeOperationPayload(method, o.Result)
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
