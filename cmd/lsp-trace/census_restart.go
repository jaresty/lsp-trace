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

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

const censusRestartUsage = "census restart PREVIOUS_DIRECTORY NEW_DIRECTORY --request ID --previous SNAPSHOT_TOKEN --authorize-fresh [--fresh-scope SCOPE (--queries PLAN|--symbols-only)] | census restart --recover NEW_DIRECTORY --request ID"

type restartArgs struct {
	previous, destination, request, token, freshScope, queries string
	authorize, symbols, recover                                bool
}

func parseRestartArgs(args []string) (restartArgs, error) {
	var r restartArgs
	var positional []string
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		key, value, equal := strings.Cut(args[i], "=")
		if !strings.HasPrefix(key, "-") {
			positional = append(positional, args[i])
			continue
		}
		if seen[key] {
			return r, errors.New(censusRestartUsage)
		}
		seen[key] = true
		switch key {
		case "--authorize-fresh", "--symbols-only":
			if equal {
				return r, errors.New(censusRestartUsage)
			}
			if key == "--authorize-fresh" {
				r.authorize = true
			} else {
				r.symbols = true
			}
			continue
		case "--request", "--previous", "--fresh-scope", "--queries", "--recover":
		default:
			return r, errors.New(censusRestartUsage)
		}
		if !equal {
			if i+1 == len(args) {
				return r, errors.New(censusRestartUsage)
			}
			i++
			value = args[i]
		}
		if value == "" || strings.HasPrefix(value, "-") {
			return r, errors.New(censusRestartUsage)
		}
		switch key {
		case "--request":
			r.request = value
		case "--previous":
			r.token = value
		case "--fresh-scope":
			r.freshScope = value
		case "--queries":
			r.queries = value
		case "--recover":
			r.recover = true
			r.destination = value
		}
	}
	if r.request == "" {
		return r, errors.New(censusRestartUsage)
	}
	if r.recover {
		if len(positional) != 0 || len(seen) != 2 {
			return r, errors.New(censusRestartUsage)
		}
	} else {
		if len(positional) != 2 || !r.authorize || r.token == "" {
			return r, errors.New(censusRestartUsage)
		}
		r.previous, r.destination = positional[0], positional[1]
		if r.freshScope == "" && (r.symbols || r.queries != "") || r.freshScope != "" && (r.symbols == (r.queries != "")) {
			return r, errors.New(censusRestartUsage)
		}
	}
	return r, nil
}

// Package-private checkpoints are set only by the test peer. No flag,
// environment variable, configuration or public interface activates them.
var testHookRestartCheckpoint func(string) error

func restartCheckpoint(point string) error {
	if testHookRestartCheckpoint != nil {
		return testHookRestartCheckpoint(point)
	}
	return nil
}
func restartDependencies(directory string) (census.Dependencies, func() error, error) {
	p, err := census.ReadRestartPointer(directory)
	if err != nil {
		return census.Dependencies{}, nil, err
	}
	root, err := publication.OpenRoot(p.Store)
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
func runRestartInspection(ctx context.Context, directory string, out, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	directory, err := filepath.Abs(directory)
	if err != nil {
		return fail(err)
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return fail(err)
	}
	pointer, err := census.ReadRestartPointer(directory)
	if err != nil {
		return fail(err)
	}
	deps, close, err := restartDependencies(directory)
	if err != nil {
		return fail(err)
	}
	recovery, readErr := census.RecoverRestart(ctx, directory, pointer.Request, deps)
	var view census.CaptureInspection
	if readErr == nil {
		capturePath := filepath.Join(directory, "capture.json")
		view, readErr = census.InspectCapture(ctx, capturePath, deps)
		// Only direct absence of this manifest is an inspectable UNKNOWN.
		// Keep InspectCapture's DEFERRED / NOT_ADMITTED qualifications and
		// zero manifest; never reinterpret a wrapped missing dependency.
		missing, absent := readErr.(*os.PathError)
		if absent && missing.Path == capturePath && os.IsNotExist(missing) && recovery.Status == "UNKNOWN" {
			readErr = nil
		}
		view.Successor = &recovery
	}
	if err = finishCaptureOffline(out, close, view, readErr); err != nil {
		return fail(err)
	}
	return 0
}

func emitRestart(out io.Writer, r census.RestartRecovery) error {
	if r.Receipt != nil {
		return json.NewEncoder(out).Encode(r.Receipt)
	}
	return json.NewEncoder(out).Encode(r)
}

func runCaptureRestart(ctx context.Context, args []string, out, stderr io.Writer) (code int) {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	if ctx == nil {
		return fail(errors.New("restart: context required"))
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if _, err := fmt.Fprintln(out, censusRestartUsage); err != nil {
			return fail(err)
		}
		return 0
	}
	a, err := parseRestartArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if a.recover {
		directory, err := filepath.Abs(a.destination)
		if err != nil {
			return fail(err)
		}
		directory, err = filepath.EvalSymlinks(directory)
		if err != nil {
			return fail(err)
		}
		deps, close, err := restartDependencies(directory)
		if err != nil {
			return fail(err)
		}
		r, e := census.RecoverRestart(ctx, directory, a.request, deps)
		if err = errors.Join(e, close()); err != nil {
			return fail(err)
		}
		if err = emitRestart(out, r); err != nil {
			return fail(err)
		}
		if r.Status != "completed" {
			return fail(fmt.Errorf("restart: outcome %s; no dispatch", r.Status))
		}
		return 0
	}
	deps, close, err := captureOfflineDependencies()
	if err != nil {
		return fail(err)
	}
	// Explicit close/release before stdout; defers cover every earlier owned exit.
	closed := false
	defer func() {
		if !closed {
			if e := close(); e != nil {
				fmt.Fprintln(stderr, e)
				code = 1
			}
		}
	}()
	requestPath, err := census.RestartRequestPath(deps.Artifacts, a.request)
	if err != nil {
		return fail(err)
	}
	_, releaseRequest, err := inventoryAdmit(requestPath)
	if err != nil {
		return fail(err)
	}
	releasedRequest := false
	defer func() {
		if !releasedRequest {
			if e := releaseRequest(); e != nil {
				fmt.Fprintln(stderr, e)
				code = 1
			}
		}
	}()
	if _, e := os.Lstat(requestPath); !errors.Is(e, os.ErrNotExist) {
		return fail(errors.New("restart: request already reserved or unavailable; no dispatch; use --recover"))
	}
	p, err := census.ReadRestartPredecessor(ctx, filepath.Join(a.previous, "capture.json"), a.token, deps)
	if err != nil {
		return fail(err)
	}
	scopePath := a.freshScope
	if scopePath == "" {
		if p.Inspection.Invocation == nil {
			return fail(errors.New("restart: previous invocation UNAVAILABLE; explicit --fresh-scope with --queries or --symbols-only required"))
		}
		scopePath = p.Inspection.Invocation.Scope.Workspace
	}
	options, err := resolveCensusDirectoryOptions(censusCLIOptions{Workspace: scopePath, Sources: []string{"."}})
	if err != nil {
		return fail(err)
	}
	config, err := censusSourceConfig(options)
	if err != nil {
		return fail(err)
	}
	var plan *provider.CapturePlan
	scope := captureSourceScope(config)
	mode := "explicit-fresh"
	if a.freshScope == "" {
		mode = "same-selection"
		scope = p.Inspection.Invocation.Scope
		plan = p.Inspection.Invocation.Plan
		scope.DownDepth, scope.UpDepth, scope.ExplorationRoots = 0, 0, nil
	} else if a.queries != "" {
		raw, e := os.ReadFile(a.queries)
		if e != nil {
			return fail(e)
		}
		plan, err = provider.DecodeCapturePlan(raw)
		if err != nil {
			return fail(err)
		}
	}
	layout, err := createInventoryDirectory(a.destination)
	if err != nil {
		return fail(err)
	}
	path, release, err := inventoryAdmit(filepath.Join(layout.Directory, "capture.json"))
	if err != nil {
		return fail(err)
	}
	released := false
	defer func() {
		if !released {
			if e := release(); e != nil {
				fmt.Fprintln(stderr, e)
				code = 1
			}
		}
	}()
	scope.Context.ID = ""
	intent := census.RestartIntent{Version: census.RestartVersion, Request: a.request, Destination: layout.Directory, Previous: p.Snapshot, Mode: mode, ProviderSelector: config.Command, Scope: scope, Plan: plan}
	binding, err := census.RestartExecutionBinding(intent)
	if err != nil {
		return fail(err)
	}
	scope.Context.ID = binding
	session, err := provider.PrepareCapture(ctx, scope, plan, deps.Objects.Publish)
	if err != nil {
		return fail(err)
	}
	invocation, err := session.PreparedInvocation()
	if err != nil {
		return fail(err)
	}
	if _, err = census.ReserveRestart(ctx, deps, p, intent, invocation); err != nil {
		return fail(err)
	}
	if err = restartCheckpoint("reserved"); err != nil {
		return fail(err)
	}
	_, captureErr := census.CaptureIndependent(ctx, path, deps, func(active context.Context) (provider.CaptureResult, error) {
		if _, err := capturegit.Check(active, *invocation.GitBefore.Repository); err != nil {
			return session.Finish(err), err
		}
		return captureSourceExecute(active, config, session)
	})
	if err = restartCheckpoint("terminal"); err != nil {
		return fail(errors.Join(captureErr, err))
	}
	r, err := census.PublishRestartReceipt(context.WithoutCancel(ctx), layout.Directory, a.request, deps)
	if err != nil {
		return fail(errors.Join(captureErr, err))
	}
	if err = restartCheckpoint("receipt"); err != nil {
		return fail(errors.Join(captureErr, err))
	}
	releaseErr := release()
	released = true
	requestErr := releaseRequest()
	releasedRequest = true
	closeErr := close()
	closed = true
	if err = errors.Join(releaseErr, requestErr, closeErr); err != nil {
		return fail(errors.Join(captureErr, err))
	}
	if err = emitRestart(out, r); err != nil {
		return fail(errors.Join(captureErr, err))
	}
	if captureErr != nil {
		return fail(captureErr)
	}
	if r.Status != "completed" {
		return fail(fmt.Errorf("restart: outcome %s", r.Status))
	}
	return 0
}
