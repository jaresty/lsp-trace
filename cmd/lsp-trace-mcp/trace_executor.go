package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"sort"
	"time"

	"lsp-trace/acquisitionops"
	"lsp-trace/incomingops"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisitionorchestration"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/seedformat"
	"lsp-trace/internal/strictjson"
	"lsp-trace/sessionruntime"
)

const traceOperation operation.Name = "trace"

type traceRuntime interface {
	acquisitionorchestration.Runtime
}

type documentRuntime interface {
	PrepareDocument(context.Context, sessionruntime.DocumentRequest) sessionruntime.DocumentResult
}

type Position struct {
	Line      uint32 `json:"line"`
	Character uint32 `json:"character"`
}
type input struct {
	SessionID        string  `json:"session_id"`
	Generation       uint64  `json:"generation,omitempty"`
	URI              string  `json:"uri"`
	Symbol           string  `json:"symbol,omitempty"`
	Line             *uint32 `json:"line,omitempty"`
	Character        *uint32 `json:"character,omitempty"`
	LanguageID       string  `json:"language_id,omitempty"`
	DownDepth        *int    `json:"down_depth,omitempty"`
	UpDepth          *int    `json:"up_depth,omitempty"`
	MaxNodes         *int    `json:"max_nodes,omitempty"`
	TimeoutMS        *int    `json:"timeout_ms,omitempty"`
	RequestTimeoutMS *int    `json:"request_timeout_ms,omitempty"`
	TopmostSiblings  bool    `json:"topmost_siblings,omitempty"`
}

type traceExecutor struct {
	runtime     traceRuntime
	acquisition any // test-only injection; production uses internal orchestration
}

func newTraceExecutor(r *hostSelectorRuntime) *traceExecutor {
	return &traceExecutor{runtime: r}
}

func decode(raw []byte, dst any) error {
	if len(raw) > acquisitionops.MaxInputBytes {
		return fmt.Errorf("trace input exceeds %d bytes", acquisitionops.MaxInputBytes)
	}
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("one JSON object required")
	}
	return nil
}
func value(p *int, fallback int) int {
	if p != nil {
		return *p
	}
	return fallback
}
func fail(code string, err error, diagnostics ...string) (operation.Result, *operation.Failure) {
	return operation.Result{}, &operation.Failure{Code: code, Err: err, Diagnostics: diagnostics}
}

func (e *traceExecutor) Execute(parent context.Context, op operation.Request) (operation.Result, *operation.Failure) {
	if e == nil || e.runtime == nil || op.Name != traceOperation {
		return fail(operation.FailureNotImplemented, operation.ErrNotImplemented)
	}
	var in input
	if err := decode(op.Input, &in); err != nil {
		return fail(operation.FailureInvalidInput, err)
	}
	positionSelected := in.Line != nil && in.Character != nil
	if (in.Line == nil) != (in.Character == nil) || (in.Symbol == "") == !positionSelected {
		return fail(operation.FailureInvalidInput, fmt.Errorf("exactly one target mode is required: symbol or line/character"))
	}
	if op.ArtifactStore == nil {
		return fail(operation.FailureInvalidInput, fmt.Errorf("trace requires a host-configured artifact store"))
	}
	if err := op.ArtifactStore.ValidatePrivate(); err != nil {
		return fail(operation.FailureInvalidInput, err)
	}
	resolvedID, generation, sf := incomingops.ResolveSession(e.runtime, in.SessionID, in.Generation)
	if sf != "" {
		return fail(string(sf), nil)
	}
	metadata, sf := e.runtime.Metadata(resolvedID, generation)
	if sf != "" {
		return fail(string(sf), nil)
	}
	if !metadata.CallHierarchySupport {
		return fail(string(graph.UnsupportedCallHierarchy), nil)
	}
	if in.Symbol != "" && !metadata.DocumentSymbolSupport {
		return fail("UNSUPPORTED_DOCUMENT_SYMBOL", nil)
	}
	switch metadata.PositionEncoding {
	case "utf-8", "utf-16", "utf-32":
	default:
		return fail("UNSUPPORTED_POSITION_ENCODING", fmt.Errorf("retained position encoding %q is unsupported", metadata.PositionEncoding))
	}
	timeout, requestTimeout := value(in.TimeoutMS, 5000), value(in.RequestTimeoutMS, 1000)
	ctx, cancel := context.WithTimeout(parent, time.Duration(timeout)*time.Millisecond)
	defer cancel()
	positions := []Position{}
	if positionSelected {
		positions = append(positions, Position{Line: *in.Line, Character: *in.Character})
	}
	var preparedDocument *sessionruntime.DocumentResult
	if d, ok := e.runtime.(documentRuntime); ok {
		doc := d.PrepareDocument(ctx, sessionruntime.DocumentRequest{SessionID: resolvedID, Generation: generation, URI: in.URI, LanguageID: in.LanguageID, CaptureSupply: true})
		if doc.Failure != "" {
			return fail(string(doc.Failure), nil)
		}
		if doc.Supply == nil {
			return fail("DOCUMENT_SUPPLY_UNAVAILABLE", fmt.Errorf("prepared document supply unavailable"))
		}
		in.LanguageID = doc.LanguageID
		preparedDocument = &doc
	}
	if in.Symbol != "" {
		p, f := resolveSymbol(ctx, e.runtime, resolvedID, generation, in.URI, in.Symbol, requestTimeout)
		if f != nil {
			return operation.Result{}, f
		}
		positions = []Position{p}
	}
	targets := make([]acquisitionops.Target, len(positions))
	for i, p := range positions {
		line, character := p.Line, p.Character
		id := fmt.Sprintf("trace-%03d", i)
		if i == 0 {
			id = "root"
		}
		targets[i] = acquisitionops.Target{ID: id, Locator: acquisition.Locator{URI: in.URI, Line: &line, Character: &character, LanguageID: in.LanguageID}, DownDepth: in.DownDepth, UpDepth: in.UpDepth}
	}
	manifest := acquisitionops.Manifest{SchemaVersion: acquisitionops.ManifestVersion, CoordinateConvention: "zero-based-session", Root: targets[0], RequiredTargets: targets[1:], Expansion: acquisitionops.Expansion{TopmostSiblings: in.TopmostSiblings}, Limits: acquisitionops.Limits{MaxNodes: in.MaxNodes, TimeoutMS: in.TimeoutMS, RequestTimeoutMS: in.RequestTimeoutMS}}
	request := acquisitionops.Input{SessionID: resolvedID, Generation: generation, SeedManifest: manifest, OutputVersion: "lsp-trace.native-acquisition-record.v1"}
	raw, err := json.Marshal(request)
	if err != nil {
		return fail(operation.FailureInternal, err)
	}
	seedSpec, workspace, err := explicitSeedSpec(e.runtime, resolvedID, generation, in, positions)
	if err != nil {
		return fail(operation.FailureInvalidInput, err)
	}
	requestOp := operation.Request{Name: acquisitionops.SliceV3, RequestID: op.RequestID, Input: raw, PublicationRoot: op.PublicationRoot, ArtifactStore: op.ArtifactStore}
	if injected, ok := e.acquisition.(interface {
		ExecuteExplicitTrace(context.Context, operation.Request, []byte, string, sessionruntime.DocumentResult) (operation.Result, *operation.Failure)
	}); ok && preparedDocument != nil {
		return injected.ExecuteExplicitTrace(ctx, requestOp, seedSpec, workspace, *preparedDocument)
	}
	if preparedDocument != nil {
		return acquisitionorchestration.ExecuteExplicitTracePrepared(ctx, e.runtime, requestOp, seedSpec, *preparedDocument)
	}
	return acquisitionorchestration.ExecuteExplicitTrace(ctx, e.runtime, requestOp, seedSpec)
}

func explicitSeedSpec(runtime traceRuntime, id string, generation uint64, in input, positions []Position) ([]byte, string, error) {
	workspace := ""
	for _, record := range runtime.Records() {
		if record.SessionID == id && record.Generation == generation {
			if workspace != "" {
				return nil, "", fmt.Errorf("ambiguous host workspace")
			}
			workspace = record.Profile.Workspace().String()
		}
	}
	if workspace == "" {
		return nil, "", fmt.Errorf("host workspace unavailable")
	}
	u, err := url.Parse(in.URI)
	if err != nil || u.Scheme != "file" || u.Host != "" {
		return nil, "", fmt.Errorf("canonical file URI required")
	}
	rel, err := filepath.Rel(workspace, filepath.FromSlash(u.Path))
	if err != nil || rel == ".." || filepath.IsAbs(rel) {
		return nil, "", fmt.Errorf("trace URI is outside managed workspace")
	}
	path := filepath.ToSlash(rel)
	file := seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Defaults: seedformat.Defaults{DownDepth: in.DownDepth, UpDepth: in.UpDepth}, Seeds: make([]seedformat.Seed, len(positions))}
	for i, p := range positions {
		label := fmt.Sprintf("trace-%03d", i)
		if i == 0 {
			label = "root"
		}
		file.Seeds[i] = seedformat.Seed{Type: seedformat.PositionType, Position: &seedformat.Position{Label: label, Path: path, Line: uint64(p.Line) + 1, Column: uint64(p.Character) + 1}}
	}
	encoded, err := seedformat.EncodeCanonical(file, workspace)
	return encoded, workspace, err
}

func resolveSymbol(ctx context.Context, runtime traceRuntime, id string, generation uint64, uri, name string, requestTimeout int) (Position, *operation.Failure) {
	client := incomingops.NewSessionClient(runtime, id, generation, time.Duration(requestTimeout)*time.Millisecond)
	symbols, err := client.DocumentSymbols(ctx, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}})
	if err != nil {
		_, f := fail("DOCUMENT_SYMBOL_FAILED", err)
		return Position{}, f
	}
	var matches []lsp.Position
	stack := append([]lsp.DocumentSymbol(nil), symbols...)
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if s.Name == name {
			if !incomingops.ValidDocumentSymbolTarget(s) {
				_, f := fail("DOCUMENT_SYMBOL_MALFORMED_RANGE", fmt.Errorf("document symbol %q has invalid ranges", name))
				return Position{}, f
			}
			matches = append(matches, s.SelectionRange.Start)
		}
		stack = append(stack, s.Children...)
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Line != matches[j].Line {
			return matches[i].Line < matches[j].Line
		}
		return matches[i].Character < matches[j].Character
	})
	if len(matches) == 0 {
		_, f := fail("DOCUMENT_SYMBOL_ABSENT", fmt.Errorf("document symbol %q matched 0 symbols", name), "use an exact symbol name or line/character")
		return Position{}, f
	}
	if len(matches) > 1 {
		shown := len(matches)
		if shown > 8 {
			shown = 8
		}
		candidates := make([]string, shown)
		for i := 0; i < shown; i++ {
			candidates[i] = fmt.Sprintf("line=%d,character=%d", matches[i].Line, matches[i].Character)
		}
		_, f := fail("DOCUMENT_SYMBOL_AMBIGUOUS", fmt.Errorf("document symbol %q matched %d symbols", name, len(matches)), fmt.Sprintf("total=%d omitted=%d candidates=%v; use line/character", len(matches), len(matches)-shown, candidates))
		return Position{}, f
	}
	return Position{Line: matches[0].Line, Character: matches[0].Character}, nil
}
