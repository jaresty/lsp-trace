package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/server"
	"lsp-trace/internal/slicer"
	"lsp-trace/internal/source"
	"lsp-trace/internal/traverse"
)

type sliceConfig struct {
	workspace, command, fromFile, symbol, seedFile, languageID, output, traceLSP string
	args, env, ats, fromFiles, includes, excludes                                stringsFlag
	downDepth, upDepth, maxNodes                                                 int
	timeout, requestTimeout                                                      time.Duration
	pretty                                                                       bool
	graphProvenance                                                              bool
}

func parseSlice(args []string) (sliceConfig, error) {
	var c sliceConfig
	var profiles profileFlags
	fs := flag.NewFlagSet("slice", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			fs.SetOutput(os.Stdout)
			break
		}
	}
	fs.StringVar(&c.workspace, "workspace", "", "workspace path")
	fs.StringVar(&profiles.ConfigPath, "config", "", "profile config path (replaces default discovery)")
	fs.StringVar(&profiles.Name, "profile", "", "named server profile")
	fs.StringVar(&c.command, "server", "", "language server command")
	fs.Var(&c.args, "server-arg", "repeatable server argument")
	fs.Var(&c.env, "server-env", "repeatable KEY=VALUE")
	fs.Var(&c.fromFiles, "from-file", "repeatable source file or directory; with --symbol, exactly one file identifies one managed exact target")
	fs.StringVar(&c.symbol, "symbol", "", "exact target selector by document symbol (managed --from-file only)")
	fs.Var(&c.ats, "at", "exact target selector by PATH:LINE:COLUMN (repeatable outside managed mode)")
	fs.StringVar(&c.seedFile, "seed-file", "", "JSON file containing labeled starting positions")
	fs.StringVar(&c.languageID, "language-id", "", "document language id")
	fs.IntVar(&c.downDepth, "down-depth", 2, "outgoing discovery depth")
	fs.IntVar(&c.upDepth, "up-depth", 100, "incoming traversal depth; 0 disables")
	fs.IntVar(&c.maxNodes, "max-nodes", 10000, "maximum graph nodes; 0 unlimited")
	fs.DurationVar(&c.timeout, "timeout", 5*time.Minute, "global timeout; 0 unlimited")
	fs.DurationVar(&c.requestTimeout, "request-timeout", 30*time.Second, "request timeout")
	fs.StringVar(&c.output, "output", "", "output destination; caller-provided publication location (artifact selector is the product-generated reference to an immutable artifact)")
	fs.StringVar(&c.traceLSP, "trace-lsp", "", "write JSON-RPC transcript as JSON Lines")
	fs.BoolVar(&c.pretty, "pretty", false, "pretty JSON")
	fs.BoolVar(&c.graphProvenance, "graph-provenance", false, "bounded supplied/post-traversal evidence via one managed exact target; no analyzed-source authentication")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if len(c.fromFiles) > 0 {
		c.fromFile = c.fromFiles[0]
	}
	if c.graphProvenance {
		explicit := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
		if !explicit["up-depth"] {
			c.upDepth = 2
		}
		if !explicit["max-nodes"] {
			c.maxNodes = 100
		}
		if !explicit["timeout"] {
			c.timeout = 5 * time.Second
		}
		if !explicit["request-timeout"] {
			c.requestTimeout = time.Second
		}
		positionTarget := len(c.ats) == 1 && len(c.fromFiles) == 0 && c.symbol == ""
		symbolTarget := len(c.ats) == 0 && len(c.fromFiles) == 1 && c.symbol != ""
		if (!positionTarget && !symbolTarget) || c.seedFile != "" || c.traceLSP != "" {
			return c, fmt.Errorf("--graph-provenance requires exactly one managed target selector: --at PATH:LINE:COLUMN or --from-file PATH --symbol NAME; --seed-file and --trace-lsp are unsupported")
		}
		if c.downDepth < 1 || c.downDepth > 64 || c.upDepth < 0 || c.upDepth > 64 || c.maxNodes < 1 || c.maxNodes > 10000 || c.timeout < time.Millisecond || c.timeout > 60*time.Second || c.requestTimeout < time.Millisecond || c.requestTimeout > 60*time.Second {
			return c, fmt.Errorf("--graph-provenance uses managed bounds: down-depth 1..64, up-depth 0..64, nodes 1..10000, timeouts 1ms..60s")
		}
	}
	if fs.NArg() != 0 {
		return c, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if profiles.ConfigPath != "" && profiles.Name == "" {
		return c, fmt.Errorf("--config requires --profile")
	}
	if c.workspace == "" {
		return c, fmt.Errorf("--workspace and --server are required")
	}
	if err := applySliceProfile(&c, profiles, explicitServerFields(fs)); err != nil {
		return c, err
	}
	if c.command == "" {
		return c, fmt.Errorf("--workspace and --server are required")
	}
	modes := 0
	if len(c.fromFiles) > 0 {
		modes++
	}
	if len(c.ats) > 0 {
		modes++
	}
	if c.seedFile != "" {
		modes++
	}
	if modes != 1 {
		return c, fmt.Errorf("exactly one of --from-file, --at, or --seed-file is required")
	}
	if c.downDepth < 0 || c.upDepth < 0 || c.maxNodes < 0 {
		return c, fmt.Errorf("depth and node limits must be non-negative")
	}
	if c.requestTimeout <= 0 {
		return c, fmt.Errorf("request-timeout must be greater than zero")
	}
	for _, declaration := range c.env {
		key, _, ok := strings.Cut(declaration, "=")
		if !ok || key == "" {
			return c, fmt.Errorf("invalid --server-env %q", declaration)
		}
	}
	return c, nil
}

type resolvedSliceSource struct {
	spec                  seedSpec
	path, uri, text, lang string
	line, column          int
}

func resolveSliceSources(cfg sliceConfig) (string, string, []resolvedSliceSource, error) {
	var specs []seedSpec
	if len(cfg.fromFiles) > 0 {
		workspace, err := filepath.Abs(cfg.workspace)
		if err != nil {
			return "", "", nil, err
		}
		selected := map[string]bool{}
		for _, input := range cfg.fromFiles {
			resolvedPath, err := filepath.Abs(filepath.Join(workspace, input))
			if err != nil {
				return "", "", nil, err
			}
			relativeToWorkspace, err := filepath.Rel(workspace, resolvedPath)
			if err != nil || relativeToWorkspace == ".." || strings.HasPrefix(relativeToWorkspace, ".."+string(filepath.Separator)) {
				return "", "", nil, fmt.Errorf("--from-file must remain within workspace")
			}
			info, err := os.Lstat(resolvedPath)
			if err != nil {
				return "", "", nil, err
			}
			if !info.IsDir() {
				if !info.Mode().IsRegular() {
					return "", "", nil, fmt.Errorf("--from-file target is not a regular file")
				}
				selected[relativeToWorkspace] = true
				continue
			}
			err = filepath.WalkDir(resolvedPath, func(path string, entry os.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if entry.Type()&os.ModeSymlink != 0 {
					if entry.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if entry.IsDir() {
					return nil
				}
				fileInfo, err := entry.Info()
				if err != nil {
					return err
				}
				if !fileInfo.Mode().IsRegular() {
					return nil
				}
				relative, err := filepath.Rel(workspace, path)
				if err != nil {
					return err
				}
				selected[relative] = true
				return nil
			})
			if err != nil {
				return "", "", nil, err
			}
		}
		paths := make([]string, 0, len(selected))
		for path := range selected {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		if len(paths) == 0 {
			return "", "", nil, fmt.Errorf("--from-file inputs contain no regular files")
		}
		specs = make([]seedSpec, len(paths))
		for i, path := range paths {
			specs[i] = seedSpec{Label: fmt.Sprintf("slice-source-%d", i+1), At: path + ":1:1"}
		}
	} else {
		seedConfig := config{seedFile: cfg.seedFile, ats: cfg.ats}
		if err := loadSeeds(&seedConfig); err != nil {
			return "", "", nil, err
		}
		specs = seedConfig.seeds
	}
	var workspaceURI string
	resolved := make([]resolvedSliceSource, 0, len(specs))
	for _, spec := range specs {
		path, line, column, err := parseAt(spec.At)
		if err != nil {
			return "", "", nil, err
		}
		wsURI, uri, resolvedPath, err := source.ResolveTarget(cfg.workspace, path)
		if err != nil {
			return "", "", nil, err
		}
		text, err := os.ReadFile(resolvedPath)
		if err != nil {
			return "", "", nil, err
		}
		if workspaceURI == "" {
			workspaceURI = wsURI
		}
		lang := cfg.languageID
		if lang == "" {
			lang = source.LanguageID(path)
		}
		resolved = append(resolved, resolvedSliceSource{spec: spec, path: path, uri: uri, text: string(text), lang: lang, line: line, column: column})
	}
	scopeURI := workspaceURI
	if cfg.fromFile != "" && len(resolved) == 1 {
		scopeURI = resolved[0].uri
	}
	return workspaceURI, scopeURI, resolved, nil
}

func sliceNode(item lsp.CallHierarchyItem) graph.Node {
	convert := func(r lsp.Range) graph.Range {
		return graph.Range{Start: graph.Position{Line: r.Start.Line, Character: r.Start.Character}, End: graph.Position{Line: r.End.Line, Character: r.End.Character}}
	}
	return graph.NewNode(graph.Item{Name: item.Name, Kind: item.Kind, Detail: item.Detail, URI: item.URI, Range: convert(item.Range), SelectionRange: convert(item.SelectionRange), Data: item.Data})
}

func sliceItemIDs(items []lsp.CallHierarchyItem) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = sliceNode(item).ID
	}
	return ids
}

func sliceClosure(startIDs []string, edges []graph.Edge, outgoing bool, maxDepth int) ([]string, []graph.Edge) {
	adjacent := map[string][]graph.Edge{}
	for _, edge := range edges {
		key := edge.CallerNodeID
		if !outgoing {
			key = edge.CalleeNodeID
		}
		adjacent[key] = append(adjacent[key], edge)
	}
	for key := range adjacent {
		sort.Slice(adjacent[key], func(i, j int) bool { return adjacent[key][i].RelationID < adjacent[key][j].RelationID })
	}
	depth := map[string]int{}
	queue := append([]string(nil), startIDs...)
	sort.Strings(queue)
	for _, id := range queue {
		depth[id] = 0
	}
	reachedEdges := []graph.Edge{}
	seenRelations := map[string]bool{}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if depth[id] >= maxDepth {
			continue
		}
		for _, edge := range adjacent[id] {
			next := edge.CalleeNodeID
			if !outgoing {
				next = edge.CallerNodeID
			}
			if !seenRelations[edge.RelationID] {
				seenRelations[edge.RelationID] = true
				reachedEdges = append(reachedEdges, edge)
			}
			if prior, ok := depth[next]; !ok || depth[id]+1 < prior {
				depth[next] = depth[id] + 1
				queue = append(queue, next)
			}
		}
		sort.Strings(queue)
	}
	nodeIDs := make([]string, 0, len(depth))
	for id := range depth {
		nodeIDs = append(nodeIDs, id)
	}
	sort.Strings(nodeIDs)
	sort.Slice(reachedEdges, func(i, j int) bool { return reachedEdges[i].RelationID < reachedEdges[j].RelationID })
	return nodeIDs, reachedEdges
}

func writeSliceSeedFailures(w io.Writer, seeds []graph.SeedResult) {
	for _, seed := range seeds {
		if seed.Failure != nil {
			fmt.Fprintf(w, "slice seed %q failed during %s: %s\n", seed.Label, seed.Failure.Phase, seed.Failure.Message)
		}
	}
}

func writeSliceDiagnostics(w io.Writer, diagnostics []graph.Diagnostic) {
	nonCallable, outsideCallerRange := 0, 0
	for _, diagnostic := range diagnostics {
		switch {
		case diagnostic.Phase == "slice-prepare" && diagnostic.Method == "textDocument/prepareCallHierarchy" && strings.HasSuffix(diagnostic.Message, " is not a function"):
			nonCallable++
		case diagnostic.Phase == "traverse" && diagnostic.Method == "callHierarchy/incomingCalls" && diagnostic.Message == "SERVER_CALL_SITE_OUTSIDE_CALLER_RANGE":
			outsideCallerRange++
		default:
			fmt.Fprintf(w, "%s: %s\n", diagnostic.Phase, diagnostic.Message)
		}
	}
	if nonCallable > 0 {
		fmt.Fprintf(w, "slice-prepare: skipped %d non-callable document symbols\n", nonCallable)
	}
	if outsideCallerRange > 0 {
		fmt.Fprintf(w, "traverse: SERVER_CALL_SITE_OUTSIDE_CALLER_RANGE (%d occurrences)\n", outsideCallerRange)
	}
}

func runSlice(args []string) int {
	cfg, err := parseSlice(args)
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if cfg.timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, cfg.timeout)
		defer cancel()
	}
	if cfg.graphProvenance {
		return runGraphProvenanceSlice(ctx, cfg, os.Stdout, os.Stderr)
	}
	workspaceURI, sourceURI, sources, err := resolveSliceSources(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var traceFile *os.File
	var trace jsonrpc.TraceFunc
	if cfg.traceLSP != "" {
		traceFile, err = os.OpenFile(cfg.traceLSP, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer traceFile.Close()
		encoder := json.NewEncoder(traceFile)
		trace = func(event jsonrpc.TraceEvent) { _ = encoder.Encode(event) }
	}
	proc, err := server.Start(ctx, cfg.command, cfg.args, cfg.env)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	conn := jsonrpc.NewWithTrace(proc.Stdout, proc.Stdin, trace)
	stopped := false
	stopProcess := func() {
		if !stopped {
			_ = stopServerTransport(proc, conn, 2*time.Second)
			stopped = true
		}
	}
	defer stopProcess()
	relayEarlyFailure := func(err error) int {
		stopProcess()
		if captured := proc.Stderr(); captured != "" {
			fmt.Fprint(os.Stderr, captured)
			if !strings.HasSuffix(captured, "\n") {
				fmt.Fprintln(os.Stderr)
			}
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	client := lsp.NewClient(conn)
	rctx, done := context.WithTimeout(ctx, cfg.requestTimeout)
	err = client.Initialize(rctx, workspaceURI)
	done()
	if err != nil {
		return relayEarlyFailure(err)
	}
	shutDown := false
	shutdownClient := func() {
		if !shutDown {
			_ = client.Shutdown(context.Background())
			shutDown = true
		}
	}
	defer shutdownClient()
	opened := map[string]bool{}
	for _, source := range sources {
		if opened[source.uri] {
			continue
		}
		if err := client.DidOpen(source.uri, source.lang, source.text); err != nil {
			shutdownClient()
			return relayEarlyFailure(err)
		}
		opened[source.uri] = true
	}
	timed := requestTimeoutClient{parent: ctx, timeout: cfg.requestTimeout, client: client}
	seedResults := make([]graph.SeedResult, 0, len(sources))
	prepared := []lsp.CallHierarchyItem{}
	if cfg.fromFile == "" {
		for _, source := range sources {
			requested := graph.Target{URI: source.uri, Line: source.line, Column: source.column}
			params := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: source.uri}, Position: lsp.Position{Line: uint32(source.line - 1), Character: uint32(source.column - 1)}}
			items, prepareErr := timed.PrepareCallHierarchy(ctx, params)
			seedResult := graph.SeedResult{Label: source.spec.Label, Requested: requested}
			if prepareErr != nil {
				seedResult.Failure = &graph.SeedFailure{Phase: "slice-prepare", Message: prepareErr.Error()}
			} else if len(items) == 0 {
				seedResult.Failure = &graph.SeedFailure{Phase: "slice-prepare", Message: string(graph.PrepareReturnedNoItem)}
			} else {
				for _, item := range items {
					seedResult.PreparedTargetIDs = append(seedResult.PreparedTargetIDs, sliceNode(item).ID)
				}
				prepared = append(prepared, items...)
			}
			seedResults = append(seedResults, seedResult)
		}
	}
	var discovery slicer.Discovery
	startsByURI := map[string][]string{}
	if cfg.fromFile != "" {
		discovery.Complete = true
		discovery.PreparationCensusComplete = true
		discovery.TraversalComplete = true
		layersByDepth := map[int][]string{}
		for _, source := range sources {
			maxNodes := cfg.maxNodes
			if maxNodes > 0 {
				maxNodes -= len(discovery.Nodes)
				if maxNodes < 1 {
					discovery.Complete, discovery.Truncated = false, true
					break
				}
			}
			part := slicer.Discover(ctx, timed, source.uri, slicer.Options{DownDepth: cfg.downDepth, MaxNodes: maxNodes})
			startsByURI[source.uri] = append([]string(nil), part.StartNodeIDs...)
			discovery.Complete = discovery.Complete && part.Complete
			discovery.PreparationCensusComplete = discovery.PreparationCensusComplete && part.PreparationCensusComplete
			discovery.TraversalComplete = discovery.TraversalComplete && part.TraversalComplete
			discovery.Truncated = discovery.Truncated || part.Truncated
			discovery.PreparationAccounting.DocumentSymbols += part.PreparationAccounting.DocumentSymbols
			discovery.PreparationAccounting.Attempted += part.PreparationAccounting.Attempted
			discovery.PreparationAccounting.Prepared += part.PreparationAccounting.Prepared
			discovery.PreparationAccounting.NotPreparable += part.PreparationAccounting.NotPreparable
			discovery.PreparationAccounting.Failed += part.PreparationAccounting.Failed
			discovery.PreparationDispositions = append(discovery.PreparationDispositions, part.PreparationDispositions...)
			discovery.StartNodeIDs = append(discovery.StartNodeIDs, part.StartNodeIDs...)
			discovery.FrontierItems = append(discovery.FrontierItems, part.FrontierItems...)
			discovery.OutgoingTerminalItems = append(discovery.OutgoingTerminalItems, part.OutgoingTerminalItems...)
			discovery.UpwardStartItems = append(discovery.UpwardStartItems, part.UpwardStartItems...)
			discovery.Nodes = append(discovery.Nodes, part.Nodes...)
			discovery.Edges = append(discovery.Edges, part.Edges...)
			discovery.Diagnostics = append(discovery.Diagnostics, part.Diagnostics...)
			for _, layer := range part.Layers {
				layersByDepth[layer.Depth] = append(layersByDepth[layer.Depth], layer.NodeIDs...)
			}
		}
		depths := make([]int, 0, len(layersByDepth))
		for depth := range layersByDepth {
			depths = append(depths, depth)
		}
		sort.Ints(depths)
		for _, depth := range depths {
			ids := layersByDepth[depth]
			sort.Strings(ids)
			discovery.Layers = append(discovery.Layers, slicer.Layer{Depth: depth, NodeIDs: ids})
		}
	} else {
		discovery = slicer.DiscoverPrepared(ctx, timed, prepared, slicer.Options{DownDepth: cfg.downDepth, MaxNodes: cfg.maxNodes})
	}
	down := graph.Result{SchemaVersion: graph.SchemaVersionV3, Nodes: discovery.Nodes, Edges: discovery.Edges, Diagnostics: discovery.Diagnostics, Summary: graph.Summary{Complete: discovery.Complete, Truncated: discovery.Truncated}}
	down.Canonicalize()
	up := graph.Result{SchemaVersion: graph.SchemaVersionV3, Summary: graph.Summary{Complete: true}}
	if len(discovery.UpwardStartItems) > 0 && cfg.upDepth > 0 {
		upMaxNodes := 0
		if cfg.maxNodes > 0 {
			remaining := cfg.maxNodes - len(discovery.Nodes)
			if remaining < 0 {
				remaining = 0
			}
			upMaxNodes = len(discovery.UpwardStartItems) + remaining
		}
		up = traverse.IncomingPrepared(ctx, timed, discovery.UpwardStartItems, traverse.Options{MaxDepth: cfg.upDepth, MaxNodes: upMaxNodes, SchemaVersion: graph.SchemaVersionV3})
	}
	graph.ReconcileIncomingAliases(down, &up)
	result := graph.MergeResults(down, up)
	layers := make([]graph.SliceLayer, len(discovery.Layers))
	for i, layer := range discovery.Layers {
		layers[i] = graph.SliceLayer{Depth: layer.Depth, NodeIDs: append([]string(nil), layer.NodeIDs...)}
	}
	frontierIDs := []string{}
	if cfg.downDepth < len(layers) {
		frontierIDs = append(frontierIDs, layers[cfg.downDepth].NodeIDs...)
	}
	outgoingIDs := make([]string, len(down.Edges))
	for i, edge := range down.Edges {
		outgoingIDs[i] = edge.RelationID
	}
	startMode := "from_file"
	if len(cfg.ats) > 0 {
		startMode = "at"
	}
	if cfg.seedFile != "" {
		startMode = "seed_file"
	}
	outgoingTerminalIDs := sliceItemIDs(discovery.OutgoingTerminalItems)
	upwardStartIDs := sliceItemIDs(discovery.UpwardStartItems)
	result.Slice = &graph.SliceEvidence{StartMode: startMode, SourceURI: sourceURI, DownDepth: cfg.downDepth, UpDepth: cfg.upDepth, StartingNodeIDs: discovery.StartNodeIDs, Layers: layers, FrontierNodeIDs: frontierIDs, OutgoingTerminalNodeIDs: outgoingTerminalIDs, UpwardStartNodeIDs: upwardStartIDs, OutgoingRelationIDs: outgoingIDs, TraversalComplete: discovery.TraversalComplete}
	if cfg.fromFile != "" {
		preparation := &graph.SlicePreparationEvidence{
			Complete: discovery.PreparationCensusComplete,
			Accounting: graph.SlicePreparationAccounting{
				DocumentSymbols: discovery.PreparationAccounting.DocumentSymbols,
				Attempted:       discovery.PreparationAccounting.Attempted,
				Prepared:        discovery.PreparationAccounting.Prepared,
				NotPreparable:   discovery.PreparationAccounting.NotPreparable,
				Failed:          discovery.PreparationAccounting.Failed,
			},
		}
		for _, disposition := range discovery.PreparationDispositions {
			preparation.Dispositions = append(preparation.Dispositions, graph.SlicePreparationDisposition{
				Name: disposition.Name, Kind: disposition.Kind,
				SelectionRange: graph.Range{Start: graph.Position{Line: disposition.SelectionRange.Start.Line, Character: disposition.SelectionRange.Start.Character}, End: graph.Position{Line: disposition.SelectionRange.End.Line, Character: disposition.SelectionRange.End.Character}},
				Status:         disposition.Status, PreparedItemIDs: append([]string(nil), disposition.PreparedItemIDs...), Message: disposition.Message,
			})
		}
		result.Slice.Preparation = preparation
	}
	environment := map[string]string{}
	for _, declaration := range cfg.env {
		k, v, _ := strings.Cut(declaration, "=")
		environment[k] = v
	}
	workingDirectory, _ := os.Getwd()
	outputMode := "stdout"
	if cfg.output != "" {
		outputMode = "file"
	}
	invocationSeeds := make([]graph.InvocationSeed, 0, len(sources))
	for _, source := range sources {
		sum := sha256.Sum256([]byte(source.text))
		invocationSeeds = append(invocationSeeds, graph.InvocationSeed{Label: source.spec.Label, At: source.spec.At, ResolvedURI: source.uri, ContentSHA256: fmt.Sprintf("sha256:%x", sum[:]), LanguageID: source.lang})
	}
	primaryTarget := graph.Target{}
	languageID := cfg.languageID
	if len(sources) > 0 {
		primaryTarget = graph.Target{URI: sources[0].uri, Line: sources[0].line, Column: sources[0].column}
		if languageID == "" {
			languageID = sources[0].lang
		}
	}
	result.Invocation = graph.Invocation{
		WorkspaceURI: workspaceURI, WorkingDirectory: workingDirectory, EffectiveEnvironment: effectiveEnvironmentNames(os.Environ(), cfg.env),
		Target: primaryTarget, Server: graph.ServerInvocation{Command: cfg.command, Arguments: cfg.args, Environment: recordedServerEnvironment(environment)},
		Limits: graph.Limits{MaxDepth: cfg.upDepth, MaxNodes: cfg.maxNodes, TimeoutMS: cfg.timeout.Milliseconds()}, RequestTimeoutMS: cfg.requestTimeout.Milliseconds(), Concurrency: 1,
		LanguageID: languageID, Trace: graph.TraceConfig{Enabled: cfg.traceLSP != "", Path: cfg.traceLSP}, OutputMode: outputMode, OutputPath: cfg.output, Seeds: invocationSeeds,
	}
	if cfg.fromFile != "" {
		seedResults = make([]graph.SeedResult, 0, len(sources))
		for _, source := range sources {
			seedResults = append(seedResults, graph.SeedResult{
				Label: source.spec.Label,
				Requested: graph.Target{
					URI: source.uri, Line: source.line, Column: source.column,
				},
				PreparedTargetIDs: append([]string(nil), startsByURI[source.uri]...),
			})
		}
	}
	for i := range seedResults {
		seed := &seedResults[i]
		if seed.Failure != nil {
			continue
		}
		downNodeIDs, downEdges := sliceClosure(seed.PreparedTargetIDs, down.Edges, true, cfg.downDepth)
		downSet := make(map[string]bool, len(downNodeIDs))
		for _, id := range downNodeIDs {
			downSet[id] = true
		}
		seedUpwardStarts := []string{}
		for _, id := range upwardStartIDs {
			if downSet[id] {
				seedUpwardStarts = append(seedUpwardStarts, id)
			}
		}
		upNodeIDs, upEdges := sliceClosure(seedUpwardStarts, up.Edges, false, cfg.upDepth)
		nodeSet := make(map[string]bool, len(downNodeIDs)+len(upNodeIDs))
		for _, id := range append(downNodeIDs, upNodeIDs...) {
			nodeSet[id] = true
		}
		for id := range nodeSet {
			seed.ReachedNodeIDs = append(seed.ReachedNodeIDs, id)
		}
		relationSet := map[string]graph.Edge{}
		for _, edge := range append(downEdges, upEdges...) {
			relationSet[edge.RelationID] = edge
		}
		for relationID, edge := range relationSet {
			seed.ReachedRelationIDs = append(seed.ReachedRelationIDs, relationID)
			seed.ReachedEdges = append(seed.ReachedEdges, edge)
		}
	}
	result.Seeds = seedResults
	result.Tool = graph.ToolIdentity{Name: "lsp-trace", Version: graph.Unknown}
	result.Capabilities.CallHierarchyProvider = client.SupportsCallHierarchy()
	result.CapabilityQuality.Advertised = result.Capabilities.CallHierarchyProvider
	shutdownClient()
	stopProcess()
	if traceFile != nil {
		_ = traceFile.Sync()
		if transcript, readErr := os.ReadFile(cfg.traceLSP); readErr == nil {
			sum := sha256.Sum256(transcript)
			result.Invocation.Trace.ContentSHA256 = fmt.Sprintf("sha256:%x", sum[:])
		}
	}
	retainServerStderr := !result.Summary.Complete
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Phase == "slice-outgoing" {
			retainServerStderr = true
			break
		}
	}
	if captured := proc.Stderr(); captured != "" && retainServerStderr {
		result.Diagnostics = append(result.Diagnostics, graph.Diagnostic{Phase: "server-stderr", Message: captured})
	}
	result.Canonicalize()
	data, err := marshalResult(result, cfg.pretty)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	writeSliceSeedFailures(os.Stderr, result.Seeds)
	writeSliceDiagnostics(os.Stderr, result.Diagnostics)
	if cfg.output == "" {
		_, err = os.Stdout.Write(data)
	} else {
		err = publishBundle(cfg.output, data)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !result.Summary.Complete {
		writeStructuredIncompleteStatus(os.Stderr, cfg.output != "")
		return 2
	}
	return 0
}
