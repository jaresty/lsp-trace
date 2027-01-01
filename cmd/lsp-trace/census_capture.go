package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

const censusRelationshipsUsage = "census relationships DIRECTORY [--method definition|references|incoming|outgoing] [--attempt ID] | census relationship DIRECTORY --occurrence TOKEN"

const censusSymbolsUsage = "census symbols DIRECTORY [--path PATH] [--name EXACT_NAME] | census symbol DIRECTORY --occurrence TOKEN"

const censusCaptureUsage = "usage: lsp-trace census capture SCOPE DIRECTORY [--queries PLAN.json (v2: explicit downDepth/upDepth, optional explorationRoots)] | census inspect DIRECTORY | " + censusRestartUsage + " | " + censusSourceUsage + " | " + censusReadingUsage + " | " + censusSymbolsUsage + " | " + censusRelationshipsUsage

// finishCaptureOffline closes the owned store before any successful JSON output.
// Reading and symbol routes share this small failure boundary; it does not open
// stores, resolve configuration, acquire evidence, or grant read authority.
func finishCaptureOffline(out io.Writer, close func() error, value any, readErr error) error {
	if err := errors.Join(readErr, close()); err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func parseCaptureSymbolsArgs(args []string) (string, census.CaptureSymbolsRequest, string, error) {
	var request census.CaptureSymbolsRequest
	bad := func() (string, census.CaptureSymbolsRequest, string, error) {
		return "", request, "", errors.New(censusSymbolsUsage)
	}
	if len(args) < 2 || (args[0] != "symbols" && args[0] != "symbol") || args[1] == "" || strings.HasPrefix(args[1], "-") {
		return bad()
	}
	values := map[string]string{}
	for i := 2; i < len(args); i++ {
		key, value, equal := strings.Cut(args[i], "=")
		if args[0] == "symbol" && key != "--occurrence" || args[0] == "symbols" && key != "--path" && key != "--name" {
			return bad()
		}
		if _, exists := values[key]; exists {
			return bad()
		}
		if !equal {
			if i+1 == len(args) {
				return bad()
			}
			i++
			value = args[i]
		}
		if value == "" || strings.HasPrefix(value, "--") {
			return bad()
		}
		values[key] = value
	}
	if args[0] == "symbol" && values["--occurrence"] == "" {
		return bad()
	}
	request.Path, request.Name = values["--path"], values["--name"]
	return args[1], request, values["--occurrence"], nil
}

func parseCaptureRelationshipsArgs(args []string) (string, census.CaptureRelationshipsRequest, string, error) {
	var q census.CaptureRelationshipsRequest
	bad := func() (string, census.CaptureRelationshipsRequest, string, error) {
		return "", q, "", errors.New(censusRelationshipsUsage)
	}
	if len(args) < 2 || (args[0] != "relationships" && args[0] != "relationship") || args[1] == "" || strings.HasPrefix(args[1], "-") {
		return bad()
	}
	values := map[string]string{}
	for i := 2; i < len(args); i++ {
		key, value, equal := strings.Cut(args[i], "=")
		if args[0] == "relationship" && key != "--occurrence" || args[0] == "relationships" && key != "--method" && key != "--attempt" {
			return bad()
		}
		if _, exists := values[key]; exists {
			return bad()
		}
		if !equal {
			if i+1 == len(args) {
				return bad()
			}
			i++
			value = args[i]
		}
		if value == "" || strings.HasPrefix(value, "--") {
			return bad()
		}
		values[key] = value
	}
	if args[0] == "relationship" && values["--occurrence"] == "" {
		return bad()
	}
	q.Method, q.Attempt = values["--method"], values["--attempt"]
	if q.Method != "" && q.Method != "definition" && q.Method != "references" && q.Method != "incoming" && q.Method != "outgoing" {
		return bad()
	}
	return args[1], q, values["--occurrence"], nil
}

func parseCaptureArgs(args []string) (scope, destination, queries string, err error) {
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--queries" {
			if queries != "" || i+1 == len(args) {
				return "", "", "", errors.New("capture: --queries requires one plan")
			}
			i++
			queries = args[i]
			if queries == "" {
				return "", "", "", errors.New("capture: empty queries")
			}
			continue
		}
		if strings.HasPrefix(a, "--queries=") {
			if queries != "" {
				return "", "", "", errors.New("capture: duplicate queries")
			}
			queries = strings.TrimPrefix(a, "--queries=")
			if queries == "" {
				return "", "", "", errors.New("capture: empty queries")
			}
			continue
		}
		if strings.HasPrefix(a, "-") {
			return "", "", "", fmt.Errorf("capture: unsupported flag %s (depths and exploration belong in the v2 query plan)", a)
		}
		positional = append(positional, a)
	}
	if len(positional) != 2 {
		return "", "", "", errors.New(censusCaptureUsage)
	}
	return positional[0], positional[1], queries, nil
}

// captureOfflineDependencies reads only the user's store selector. In particular
// it must not reuse configuredArtifactStore(""): that helper probes cwd's workspace
// configuration, which is outside offline capture inspection's authority.
func captureOfflineDependencies() (census.Dependencies, func() error, error) {
	path, err := userProfileConfigPath()
	if err != nil {
		return census.Dependencies{}, nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return census.Dependencies{}, nil, err
	}
	var config struct {
		ArtifactStore *string `toml:"artifact_store"`
	}
	if _, err := toml.Decode(string(raw), &config); err != nil {
		return census.Dependencies{}, nil, err
	}
	if config.ArtifactStore == nil || !filepath.IsAbs(*config.ArtifactStore) || strings.TrimSpace(*config.ArtifactStore) == "" {
		return census.Dependencies{}, nil, errors.New("capture: absolute user artifact_store required")
	}
	root, err := publication.OpenRoot(*config.ArtifactStore)
	if err != nil {
		return census.Dependencies{}, nil, err
	}
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		_ = root.Close()
		return census.Dependencies{}, nil, err
	}
	return census.Dependencies{Artifacts: root, Objects: objects}, root.Close, nil
}

func runCapture(ctx context.Context, args []string, out, stderr io.Writer) (code int) {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	if ctx == nil {
		return fail(errors.New("capture: context required"))
	}
	if len(args) > 0 && args[0] == "restart" {
		return runCaptureRestart(ctx, args[1:], out, stderr)
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		_, err := fmt.Fprintln(out, censusCaptureUsage)
		if err == nil {
			_, err = fmt.Fprintln(out, census.CaptureQualification)
		}
		if err != nil {
			return fail(err)
		}
		return 0
	}
	emit := func(v any) int {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			return fail(err)
		}
		return 0
	}
	if len(args) > 0 && (args[0] == "relationships" || args[0] == "relationship") {
		directory, request, token, err := parseCaptureRelationshipsArgs(args)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		deps, close, err := captureOfflineDependencies()
		if err != nil {
			return fail(err)
		}
		var result any
		if args[0] == "relationship" {
			result, err = census.InspectCaptureRelationship(ctx, filepath.Join(directory, "capture.json"), deps, token)
		} else {
			result, err = census.ListCaptureRelationships(ctx, filepath.Join(directory, "capture.json"), deps, request)
		}
		if err = finishCaptureOffline(out, close, result, err); err != nil {
			return fail(err)
		}
		return 0
	}
	if len(args) > 0 && (args[0] == "symbols" || args[0] == "symbol") {
		directory, request, token, err := parseCaptureSymbolsArgs(args)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		deps, close, err := captureOfflineDependencies()
		if err != nil {
			return fail(err)
		}
		var result any
		if args[0] == "symbol" {
			result, err = census.InspectCaptureSymbol(ctx, filepath.Join(directory, "capture.json"), deps, token)
		} else {
			result, err = census.ListCaptureSymbols(ctx, filepath.Join(directory, "capture.json"), deps, request)
		}
		if err = finishCaptureOffline(out, close, result, err); err != nil {
			return fail(err)
		}
		return 0
	}
	if len(args) > 0 && args[0] == "reading" {
		return runCaptureReading(ctx, args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "source" {
		return runCaptureSource(ctx, args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "inspect" {
		if len(args) != 2 || strings.HasPrefix(args[1], "-") {
			fmt.Fprintln(stderr, censusCaptureUsage)
			return 2
		}
		if _, err := os.Lstat(filepath.Join(args[1], census.RestartSidecar)); err == nil {
			return runRestartInspection(ctx, args[1], out, stderr)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
		deps, close, err := captureOfflineDependencies()
		if err != nil {
			return fail(err)
		}
		defer func() {
			if err := close(); err != nil {
				fmt.Fprintln(stderr, err)
				code = 1
			}
		}()
		view, err := census.InspectCapture(ctx, filepath.Join(args[1], "capture.json"), deps)
		if err != nil {
			return fail(err)
		}
		return emit(view)
	}
	if len(args) == 0 || args[0] != "capture" {
		fmt.Fprintln(stderr, censusCaptureUsage)
		return 2
	}
	scope, destination, queryFile, err := parseCaptureArgs(args[1:])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	var plan *provider.CapturePlan
	if queryFile != "" {
		raw, e := os.ReadFile(queryFile)
		if e != nil {
			return fail(e)
		}
		plan, e = provider.DecodeCapturePlan(raw)
		if e != nil {
			return fail(e)
		}
	}
	options, err := resolveCensusDirectoryOptions(censusCLIOptions{Workspace: scope, Sources: []string{"."}})
	if err != nil {
		return fail(err)
	}
	config, err := censusSourceConfig(options)
	if err != nil {
		return fail(err)
	}
	root, err := openConfiguredArtifactStore(config.Workspace)
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			fmt.Fprintln(stderr, err)
			code = 1
		}
	}()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return fail(err)
	}
	layout, err := createInventoryDirectory(destination)
	if err != nil {
		return fail(err)
	}
	path, release, err := inventoryAdmit(filepath.Join(layout.Directory, "capture.json"))
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := release(); err != nil {
			fmt.Fprintln(stderr, err)
			code = 1
		}
	}()
	deps := census.Dependencies{Artifacts: root, Objects: objects}
	manifest, err := census.CaptureIndependent(ctx, path, deps, func(active context.Context) (provider.CaptureResult, error) {
		return captureSourceAcquire(active, config, plan, objects.Publish)
	})
	if err != nil {
		fmt.Fprintf(stderr, "capture NOT_READY at %s; census inspect is read-only; no retry\n", layout.Directory)
		return fail(err)
	}
	return emit(manifest)
}

func captureSourceScope(c inventorySourceConfig) provider.Scope {
	return provider.Scope{Workspace: c.Workspace, Roots: c.Roots, Filters: c.Filters, PrunedDirectories: c.PrunedDirectories, LanguagePolicy: c.LanguagePolicy.Clone()}
}

func captureSourceAcquire(ctx context.Context, c inventorySourceConfig, plan *provider.CapturePlan, publish func([]byte) (sourceobject.Identity, error)) (provider.CaptureResult, error) {
	session, err := provider.PrepareCapture(ctx, captureSourceScope(c), plan, publish)
	if err != nil {
		return session.Finish(err), err
	}
	return captureSourceExecute(ctx, c, session)
}

func captureSourceExecute(ctx context.Context, c inventorySourceConfig, session *provider.CaptureSession) (provider.CaptureResult, error) {
	err := withServerTransport(ctx, c.Command, c.Args, c.Env, func(active context.Context, conn *jsonrpc.Conn) error {
		client := lsp.NewClient(conn)
		initialization, initErr := client.InitializeObserved(active, fileuri.FromPath(c.Workspace))
		acquireErr := session.Execute(active, client, initialization)
		var shutdownErr error
		if initErr == nil && active.Err() == nil {
			shutdownErr = client.Shutdown(active)
		}
		return errors.Join(initErr, acquireErr, shutdownErr)
	})
	return session.Finish(err), err
}
