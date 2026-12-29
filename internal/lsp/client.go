package lsp

import (
	context "context"
	json "encoding/json"
	"errors"
	jsonrpc "lsp-trace/internal/jsonrpc"
	os "os"
)

type Client struct {
	conn             *jsonrpc.Conn
	InitializeResult InitializeResult
}

func NewClient(conn *jsonrpc.Conn) *Client { return &Client{conn: conn} }

// RequestResult returns the original JSON result token on this client's existing
// transport. It does not retain framing, response envelopes, or transport IDs.
func (c *Client) RequestResult(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result json.RawMessage
	err := c.conn.Call(ctx, method, params, &result)
	return result, err
}

func (c *Client) Initialize(ctx context.Context, rootURI string) error {
	params := InitializeParams{ProcessID: os.Getpid(), ClientInfo: ClientInfo{Name: "lsp-trace"}, RootURI: rootURI, Capabilities: map[string]interface{}{"textDocument": map[string]interface{}{"callHierarchy": map[string]interface{}{"dynamicRegistration": false}, "typeHierarchy": map[string]interface{}{"dynamicRegistration": false}, "documentSymbol": map[string]interface{}{"hierarchicalDocumentSymbolSupport": true}}}}
	if err := c.conn.Call(ctx, "initialize", params, &c.InitializeResult); err != nil {
		return err
	}
	return c.conn.Notify("initialized", struct{}{})
}

// InitializationObservation retains submitted params and the original result token.
// Errors describe client observations, not JSON-RPC error envelopes. Notification
// failure is separate: a successful initialize response does not imply initialized.
type InitializationObservation struct {
	Params                []byte
	Result                []byte
	RequestError          string
	DecodeError           string
	NotificationAttempted bool
	NotificationError     string
}

// InitializeObserved is additive: legacy Initialize's capabilities and behavior
// remain unchanged. This capture client offers only UTF-16 positional encoding.
func (c *Client) InitializeObserved(ctx context.Context, rootURI string) (InitializationObservation, error) {
	params := InitializeParams{ProcessID: os.Getpid(), ClientInfo: ClientInfo{Name: "lsp-trace"}, RootURI: rootURI, Capabilities: map[string]interface{}{
		"general": map[string]interface{}{"positionEncodings": []string{"utf-16"}},
		"textDocument": map[string]interface{}{
			"definition":     map[string]interface{}{"dynamicRegistration": false, "linkSupport": true},
			"references":     map[string]interface{}{"dynamicRegistration": false},
			"callHierarchy":  map[string]interface{}{"dynamicRegistration": false},
			"documentSymbol": map[string]interface{}{"hierarchicalDocumentSymbolSupport": true},
		},
	}}
	p, err := json.Marshal(params)
	o := InitializationObservation{Params: p}
	if err != nil {
		return o, err
	}
	raw, err := c.RequestResult(ctx, "initialize", p)
	o.Result = append([]byte(nil), raw...)
	if err != nil {
		o.RequestError = err.Error()
		return o, err
	}
	c.InitializeResult, err = DecodeObservedInitializeResult(raw)
	if err != nil {
		o.DecodeError = err.Error()
		return o, err
	}
	o.NotificationAttempted = true
	err = c.conn.Notify("initialized", struct{}{})
	if err != nil {
		o.NotificationError = err.Error()
	}
	return o, err
}

// DecodeObservedInitializeResult projects only exact protocol keys. Unknown and
// case-distinct fields remain opaque extensions in the separately retained raw
// result. Legacy Initialize deliberately does not use this additive decoder.
func DecodeObservedInitializeResult(raw []byte) (InitializeResult, error) {
	var envelope map[string]json.RawMessage
	var caps map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil || envelope == nil || json.Unmarshal(envelope["capabilities"], &caps) != nil || caps == nil {
		return InitializeResult{}, errors.New("initialize result requires a capabilities object")
	}
	return InitializeResult{Capabilities: ServerCapabilities{
		DefinitionProvider: caps["definitionProvider"], ReferencesProvider: caps["referencesProvider"],
		PositionEncoding: caps["positionEncoding"], CallHierarchyProvider: caps["callHierarchyProvider"],
		TypeHierarchyProvider: caps["typeHierarchyProvider"], DocumentSymbolProvider: caps["documentSymbolProvider"],
		WorkspaceSymbolProvider: caps["workspaceSymbolProvider"],
	}}, nil
}

func (c *Client) SupportsCallHierarchy() bool {
	return supportsProvider(c.InitializeResult.Capabilities.CallHierarchyProvider)
}

func supportsProvider(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "false" {
		return false
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	var obj map[string]interface{}
	return json.Unmarshal(raw, &obj) == nil
}

func (c *Client) SupportsDocumentSymbols() bool {
	return supportsCapability(c.InitializeResult.Capabilities.DocumentSymbolProvider)
}

func supportsCapability(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "false" {
		return false
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	var obj map[string]interface{}
	return json.Unmarshal(raw, &obj) == nil
}

func (c *Client) DidOpen(uri, languageID, text string) error {
	return c.conn.Notify("textDocument/didOpen", DidOpenTextDocumentParams{TextDocument: TextDocumentItem{URI: uri, LanguageID: languageID, Version: 1, Text: text}})
}

func (c *Client) PrepareCallHierarchy(ctx context.Context, p PrepareCallHierarchyParams) ([]CallHierarchyItem, error) {
	var raw json.RawMessage
	if err := c.conn.Call(ctx, "textDocument/prepareCallHierarchy", p, &raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []CallHierarchyItem
	return items, json.Unmarshal(raw, &items)
}

func (c *Client) DocumentSymbols(ctx context.Context, p DocumentSymbolParams) ([]DocumentSymbol, error) {
	var raw json.RawMessage
	if err := c.conn.Call(ctx, "textDocument/documentSymbol", p, &raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var symbols []DocumentSymbol
	return symbols, json.Unmarshal(raw, &symbols)
}

func (c *Client) IncomingCalls(ctx context.Context, item CallHierarchyItem) ([]CallHierarchyIncomingCall, bool, error) {
	var raw json.RawMessage
	if err := c.conn.Call(ctx, "callHierarchy/incomingCalls", CallHierarchyIncomingCallsParams{Item: item}, &raw); err != nil {
		return nil, false, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true, nil
	}
	var calls []CallHierarchyIncomingCall
	return calls, false, json.Unmarshal(raw, &calls)
}

func (c *Client) OutgoingCalls(ctx context.Context, item CallHierarchyItem) ([]CallHierarchyOutgoingCall, bool, error) {
	var raw json.RawMessage
	if err := c.conn.Call(ctx, "callHierarchy/outgoingCalls", CallHierarchyOutgoingCallsParams{Item: item}, &raw); err != nil {
		return nil, false, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true, nil
	}
	var calls []CallHierarchyOutgoingCall
	return calls, false, json.Unmarshal(raw, &calls)
}

func (c *Client) Shutdown(ctx context.Context) error {
	if err := c.conn.Call(ctx, "shutdown", nil, nil); err != nil {
		return err
	}
	return c.conn.Notify("exit", nil)
}
