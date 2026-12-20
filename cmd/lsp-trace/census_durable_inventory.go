//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/censusresult"
	"lsp-trace/internal/publication"
)

const censusDurableStoreEnv = "LSP_TRACE_CENSUS_STORE"

func censusOwnerArgv(store, op, run string, tail ...string) []string {
	a := append([]string{"lsp-trace", "census", "durable", op, run}, tail...)
	return append(a, "--store", store)
}

// Re-decoration must not accumulate store flags. Preserve parent-root versus
// exact-store meaning while replacing any previous pin.
func censusPinOperation(argv []string, flag, path string) []string {
	out := make([]string, 0, len(argv)+2)
	for i := 0; i < len(argv); i++ {
		if argv[i] == "--store" || argv[i] == "--publication-root" {
			if i+1 < len(argv) {
				i++
			}
			continue
		}
		if strings.HasPrefix(argv[i], "--publication-root=") {
			continue
		}
		out = append(out, argv[i])
	}
	return append(out, flag, path)
}

func censusOwnerTask(t ai.DurableTask, store string) ai.DurableTask {
	if t.ReviewerRecovery != nil {
		return censusRecoveryTask(t, store)
	}
	t = censusAdvertiseReading(t)
	if t.Schema != "lsp-trace.durable-inventory-task.v3" && !(t.Schema == "lsp-trace.durable-inventory-task.v2" && len(t.Contract.Operations) == 0) {
		for name, argv := range t.Contract.Operations {
			t.Contract.Operations[name] = censusPinOperation(argv, "--store", store)
		}
		return censusAdvertiseSemanticIO(t)
	}
	t.Contract.Operations = map[string][]string{"task": censusOwnerArgv(store, "task", t.RunID), "current_task": censusOwnerArgv(store, "task", t.RunID), "exact_task": censusOwnerArgv(store, "task", t.RunID, t.TaskID)}
	if t.Status == "PENDING" {
		offset := t.RequiredInputNextOffset
		if len(t.Artifacts) > 0 && offset >= t.Artifacts[0].Bytes {
			offset = 0
		} // optional separately charged reread, never a refund
		t.Contract.Operations["read"] = censusOwnerArgv(store, "read", t.RunID, t.TaskID, "input", strconv.Itoa(offset), "32768")
		t.Contract.Operations["submit"] = censusOwnerArgv(store, "submit", t.RunID, t.TaskID, t.Role)
	}
	if t.Status == "PUBLISHED" {
		t.Contract.Operations["result"] = censusOwnerArgv(store, "result", t.RunID, t.TaskID)
		t.Contract.Operations["read"] = censusOwnerArgv(store, "read", t.RunID, t.TaskID, "input", "0", "32768")
	}
	t.Contract.Rules = strings.ReplaceAll(t.Contract.Rules, "API-only connected profile: call DurableStore.Task, Read, Submit and Result with this RunID and current TaskID. No CLI operation is activated.", "CLI connected profile: execute the returned argv arrays, not shell strings. --store is the exact canonical owned store, not a parent directory. For subsequent pages replace only offset with offset plus decoded Data byte length; validate the complete raw input against InputSHA256 when supplied (new v10 tasks). Submit answer bytes on stdin and close stdin. Status is observation, not replay permission.")
	return censusAdvertiseSemanticIO(t)
}

func censusTaskStoreContext(task ai.DurableTask, explicit string) ai.DurableTask {
	if task.ReviewerRecovery != nil {
		if explicit != "" {
			return censusRecoveryTask(task, filepath.Join(explicit, "durable"))
		}
		return censusRecoveryFence(task)
	}
	task = censusAdvertiseReading(task)
	if explicit != "" {
		for name, argv := range task.Contract.Operations {
			task.Contract.Operations[name] = censusPinOperation(argv, "--publication-root", explicit)
		}
	}
	return censusAdvertiseSemanticIO(task)
}

func openDefaultCensusStore(workspace string) (*publication.Root, string, error) {
	return openSelectedCensusStore(workspace, "")
}

// Explicit public selection wins; the environment override is compatibility only.
func openSelectedCensusStore(workspace, explicit string) (*publication.Root, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return openSelectedCensusStoreContext(ctx, workspace, explicit)
}

func openSelectedCensusStoreContext(ctx context.Context, workspace, explicit string) (root *publication.Root, directory string, err error) {
	defer func() { err = censusStoreIOError(err) }()
	if ctx == nil {
		return nil, "", ai.ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return nil, "", e
	}
	path := explicit
	if path == "" {
		path = os.Getenv(censusDurableStoreEnv)
	}
	if path == "" {
		base, e := os.UserConfigDir()
		if e != nil {
			return nil, "", e
		}
		base, e = censusDefaultConfigDirectory(base, workspace)
		if e != nil {
			return nil, "", e
		}
		for _, name := range []string{"lsp-trace", "census", "durable"} {
			base, e = censusOwnedDirectory(base, name, false)
			if e != nil {
				return nil, "", e
			}
		}
		path = base
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, "", censusStoreError(censusresult.StorePathInvalid, nil)
	}
	canonical, e := filepath.EvalSymlinks(path)
	if e != nil {
		// ENOENT alone is not evidence of an alias (including dangling ancestry).
		if errors.Is(e, os.ErrNotExist) {
			return nil, "", censusStoreError(censusresult.StoreRootMissing, e)
		}
		return nil, "", e
	}
	if canonical != path {
		return nil, "", censusStoreError(censusresult.StoreAliasRefused, nil)
	}
	if workspace != "" && censusPathWithin(workspace, path) {
		return nil, "", censusStoreError(censusresult.StoreSourceOverlap, nil)
	}
	info, e := os.Lstat(path)
	if e != nil {
		return nil, "", e
	}
	if !info.IsDir() {
		return nil, "", censusStoreError(censusresult.StorePathInvalid, nil)
	}
	root, e = publication.OpenRoot(path)
	if e != nil {
		return nil, "", e
	}
	if e = root.ValidatePrivate(); e != nil {
		_ = root.Close()
		return nil, "", e
	}
	if _, e = publication.ReadStorageStatus(ctx, root); e != nil {
		_ = root.Close()
		return nil, "", e
	}
	return root, path, nil
}
func preflightCensusInventoryStore(workspace, explicit string) (string, string, error) {
	path := ""
	if explicit != "" {
		root, _, e := openSelectedCensusStore(workspace, explicit)
		if e != nil {
			return "", "", e
		}
		if e = root.Close(); e != nil {
			return "", "", e
		}
		path, e = censusOwnedDirectory(explicit, "durable", false)
		if e != nil {
			return "", "", e
		}
	}
	root, dir, e := openSelectedCensusStore(workspace, path)
	if e != nil {
		return "", "", e
	}
	e = root.Close()
	base := explicit
	if base == "" {
		base = filepath.Dir(dir)
		if os.Getenv(censusDurableStoreEnv) != "" {
			base = dir
		}
	}
	return dir, base, e
}

func runCensusDurable(args []string, input io.Reader, out, diagnostic io.Writer) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	ctx, stop := censusDurableCommandContext(ctx, args)
	defer stop()
	return runCensusDurableContext(ctx, args, input, out, diagnostic)
}

func runCensusDurableContext(ctx context.Context, args []string, input io.Reader, out, diagnostic io.Writer) int {
	if len(args) > 0 && args[0] == "inventory-consumer" {
		return runCensusInventoryConsumer(args[1:], out, diagnostic)
	}
	// Local inventory selection precedes ordinary RunID positional lookup.
	if len(args) > 0 && args[0] == "inventory-context" {
		return runCensusInventoryContext(args[1:], out, diagnostic)
	}
	// Fresh retained preparation has no existing run and must precede lookup.
	if len(args) > 0 && args[0] == "start-retained" {
		return runCensusStartRetained(args[1:], input, out, diagnostic)
	}
	stage := censusStageSyntax
	trustedRun := "" // Set only after an owned-store current-run observation succeeds.
	recoveredResult := false
	operation := "unknown"
	if len(args) > 0 {
		switch args[0] {
		case "consumer-view", "packet-view":
			operation = args[0]
		case "recovery-binding", "recover-review", "task", "read", "submit", "result", "prepare", "packet", "answer", "work", "record-packet", "record-answer", "record-read", "record-view", "aggregate-view":
			operation = args[0]
		}
	}
	fail := func(err error) int {
		reason := censusresult.InvalidOperation
		if stage == censusStageConfig && operation != "unknown" {
			reason = censusConfigReason(err)
		} else if stage == censusStageAssembly && operation != "unknown" {
			reason = censusresult.RunUnavailable
			if errors.Is(err, ai.ErrUnsupportedStoredVersion) {
				reason = censusresult.UnsupportedStoredVersion
			} else if trustedRun != "" {
				reason = censusresult.OperationUnconfirmed
			}
		}
		if censusRecoveryOperation(operation) || recoveredResult {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				reason = censusresult.RunUnavailable
				if trustedRun != "" {
					reason = censusresult.OperationUnconfirmed
				}
			}
			return writeCensusRecoveryFailure(diagnostic, operation, reason, trustedRun, err)
		}
		return writeCensusOperationFailure(diagnostic, operation, reason, trustedRun)
	}
	// A single explicit store option, repeated on ID-only calls; never import a manifest.
	positional, explicit, direct, parseErr := censusDurableArguments(args)
	if parseErr != nil {
		return fail(parseErr)
	}
	args = positional
	if len(args) > 0 && args[0] == "record-packet" {
		preflight, stop := context.WithTimeout(context.Background(), 30*time.Second)
		request, err := censusReadingPreflight(preflight, args, input)
		stop()
		if err != nil {
			// Bounded actionable usage, never echo caller source or request bytes.
			_, _ = io.WriteString(diagnostic, censusReadingUsage+"\n")
			return fail(err)
		}
		raw, _ := json.Marshal(request)
		input = bytes.NewReader(raw)
	}
	operation = "unknown"
	if len(args) > 0 {
		switch args[0] {
		case "consumer-view", "packet-view":
			operation = args[0]
		case "recovery-binding", "recover-review", "task", "read", "submit", "result", "prepare", "packet", "answer", "work", "record-packet", "record-answer", "record-read", "record-view", "aggregate-view":
			operation = args[0]
		}
	}
	if len(args) < 2 {
		return fail(errors.New("usage: census durable task RUN_ID [TASK_ID] | prepare|read|submit|result RUN_ID TASK_ID ..."))
	}
	if args[0] == "consumer-view" && (direct == "" || explicit != "") {
		return fail(ai.ErrDurableInventory)
	}
	if args[0] == "packet-view" && direct == "" && explicit == "" {
		return fail(ai.ErrDurableInventory)
	}
	var recoveryRequest ai.ReviewerRecoveryRequest
	if censusRecoveryOperation(operation) {
		if len(args) != 3 || direct == "" || explicit != "" || !censusRecoveryID(args[1]) || !censusRecoveryID(args[2]) {
			return fail(ai.ErrReviewerRecoveryBinding)
		}
		if ctx == nil {
			return fail(ai.ErrReviewerRecoveryBinding)
		}
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		if operation == "recover-review" {
			var err error
			recoveryRequest, err = censusReadRecoveryRequest(ctx, input, args[1], args[2])
			if err != nil {
				return fail(err)
			}
		}
	}
	stage = censusStageConfig
	selected := direct
	if direct != "" && explicit != "" {
		return fail(ai.ErrDurableInventory)
	}
	if explicit != "" {
		// Validate the public parent too; do not silently canonicalize aliases or '..'.
		parent, _, e := openSelectedCensusStore("", explicit)
		if e != nil {
			return fail(e)
		}
		if e = parent.Close(); e != nil {
			return fail(e)
		}
		selected = filepath.Join(explicit, "durable")
	}
	if ctx == nil || ctx.Err() != nil {
		return fail(ai.ErrDurableInventory)
	}
	var root *publication.Root
	var dir string
	var e error
	if censusRecoveryOperation(operation) || operation == "result" {
		root, dir, e = openSelectedCensusStoreContext(ctx, "", selected)
	} else {
		root, dir, e = openSelectedCensusStore("", selected)
	}
	if e != nil {
		return fail(e)
	}
	// Preserve explicitly configured one-item milestone handles without interpreting
	// a corrupt inventory record as a legacy fallback.
	if !censusRecoveryOperation(operation) && len(args[1]) == 64 {
		_, probe := root.ReadSelectorWithAbsence("inventory-run-"+args[1]+".json", 16384)
		if errors.Is(probe, os.ErrNotExist) && explicit == "" && direct == "" && os.Getenv(censusDurableStoreEnv) != "" {
			_ = root.Close()
			return runCensusDurableDescribe(args, input, out, diagnostic)
		}
	}
	stage = censusStageAssembly
	store := ai.DurableStore{Root: root, Directory: dir}
	run := args[1]
	if censusRecoveryOperation(operation) {
		if current, lookupErr := store.ReviewerPublicationRecoveryTask(ctx, run); lookupErr == nil {
			trustedRun = current.RunID
		}
	} else {
		if operation == "result" {
			if current, lookupErr := store.ReviewerPublicationRecoveryTask(ctx, run); lookupErr == nil && current.ReviewerRecovery != nil {
				trustedRun = current.RunID
				recoveredResult = true
			} else {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
				defer cancel()
			}
		}
		if !recoveredResult {
			if current, lookupErr := store.Task(ctx, run, ""); lookupErr == nil {
				trustedRun = current.RunID
			}
		}
	}
	task := ""
	if len(args) > 2 {
		task = args[2]
	}
	var result any
	switch args[0] {
	case "recovery-binding":
		result, e = censusRecoveryBinding(ctx, store, run, task, dir)
	case "recover-review":
		result, e = store.RecoverReviewerPublication(ctx, recoveryRequest)
	case "work":
		if len(args) != 2 {
			e = ai.ErrDurableInventory
		} else {
			result, e = store.Work(ctx, run)
		}
	case "record-packet":
		result, e = censusRecordPacketDelivery(ctx, store, dir, args, input)
	case "record-read", "record-view", "consumer-view":
		if args[0] == "record-read" && len(args) != 6 || args[0] != "record-read" && len(args) != 7 {
			e = ai.ErrDurableInventory
			break
		}
		offsetArg, limitArg := args[4], args[5]
		if args[0] != "record-read" {
			offsetArg, limitArg = args[5], "32768"
		}
		offset, oe := strconv.Atoi(offsetArg)
		limit, le := strconv.Atoi(limitArg)
		if oe != nil || le != nil {
			e = ai.ErrDurableInventory
			break
		}
		var raw []byte
		raw, e = readCensusDurableInputBound(ctx, input, 4096)
		if e != nil {
			break
		}
		if len(raw) > 4096 {
			e = ai.ErrDurableInventory
			break
		}
		var binding ai.RecordBinding
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if e = decoder.Decode(&binding); e != nil {
			break
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF || binding.RunID != run {
			e = ai.ErrDurableInventory
			break
		}
		if args[0] != "record-read" {
			var document censusRecordViewDocument
			if offset < 0 {
				e = ai.ErrDurableInventory
				break
			}
			document, e = censusRecordViewProfile(ctx, store, task, binding, args[3], args[4], args[6], args[0] == "consumer-view")
			if e == nil {
				if args[0] == "consumer-view" {
					result, e = censusBoundConsumerView(document, offset, dir)
				} else {
					result, e = censusBoundRecordView(document, offset, dir)
				}
				if ctx.Err() != nil {
					result, e = nil, ctx.Err()
				}
			}
		} else {
			result, e = store.RecordRead(ctx, task, binding, args[3], offset, limit)
		}
	case "record-answer":
		if len(args) != 3 {
			e = ai.ErrDurableInventory
			break
		}
		var raw []byte
		raw, e = readCensusDurableInputBound(ctx, input, 0)
		if e == nil {
			result, e = censusRecordAnswer(ctx, store, run, task, raw)
		}
	case "packet-view":
		result, e = censusPacketViewOperation(ctx, store, args, dir)
	case "aggregate-view":
		if len(args) != 6 {
			e = ai.ErrDurableInventory
			break
		}
		offset, parseErr := strconv.Atoi(args[5])
		if parseErr != nil {
			e = ai.ErrDurableInventory
			break
		}
		result, e = censusAggregateView(ctx, store, run, task, args[3], args[4], offset, dir)
	case "packet":
		if len(args) != 3 {
			e = ai.ErrDurableInventory
		} else {
			result, e = censusSemanticPacket(ctx, store, run, task)
		}
	case "answer":
		if len(args) != 3 {
			e = ai.ErrDurableInventory
		} else {
			result, e = censusSemanticAnswer(ctx, store, run, task, func() ([]byte, error) { return readCensusDurableInput(ctx, input) })
		}
	case "prepare":
		if len(args) != 3 {
			e = ai.ErrDurableInventory
		} else {
			result, e = store.PrepareFolderInput(ctx, run, task)
		}
	case "task":
		if len(args) != 2 && len(args) != 3 {
			e = ai.ErrDurableInventory
		} else {
			result, e = store.Task(ctx, run, task)
		}
	case "read":
		if len(args) != 6 {
			e = ai.ErrDurableInventory
			break
		}
		offset, oe := strconv.Atoi(args[4])
		limit, le := strconv.Atoi(args[5])
		if oe != nil || le != nil {
			e = ai.ErrDurableInventory
			break
		}
		result, e = store.Read(ctx, run, task, args[3], offset, limit)
	case "local-result":
		if len(args) != 4 {
			e = ai.ErrDurableInventory
			break
		}
		result, e = store.LocalResult(ctx, run, task, args[3])
	case "review", "review-decision":
		if len(args) != 4 {
			e = ai.ErrDurableInventory
			break
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		result, e = store.CallerReview(ctx, run, task, args[3], args[0], func() ([]byte, error) { return readCensusDurableInputBound(ctx, input, 65536) })
	case "propose", "proposal":
		if len(args) != 3 {
			e = ai.ErrDurableInventory
			break
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var response func() ([]byte, error)
		if args[0] == "propose" {
			response = func() ([]byte, error) { return readCensusDurableInputBound(ctx, input, 65536) }
		}
		result, e = store.CallerGroup(ctx, run, task, response, args[0] == "proposal")
	case "submit":
		if len(args) != 4 {
			e = ai.ErrDurableInventory
			break
		}
		var pending ai.DurableTask
		pending, e = store.Task(ctx, run, task)
		if e != nil {
			break
		}
		if pending.Status != "PENDING" || args[3] != pending.Role {
			e = ai.ErrDurableInventory
			break
		}
		// The invocation already has a bounded context. Only shorten it when
		// the pending task actually advertises an expiry.
		if pending.DeadlineUnixNano != 0 {
			var stop context.CancelFunc
			ctx, stop = context.WithDeadline(ctx, time.Unix(0, pending.DeadlineUnixNano))
			defer stop()
		}
		var raw []byte
		if pending.Contract.RouteHeader != "" {
			raw, e = readCensusDurableInputBound(ctx, input, int64(pending.Contract.MaxSubmissionBytes))
		} else {
			raw, e = readCensusDurableInput(ctx, input)
		}
		if e == nil {
			result, e = store.Submit(ctx, run, task, args[3], raw)
		}
	case "result":
		if len(args) != 3 {
			e = ai.ErrDurableInventory
		} else {
			result, e = store.Result(ctx, run, task)
		}
	default:
		e = ai.ErrDurableInventory
	}
	e = errors.Join(e, root.Close())
	if e != nil {
		var cap *ai.CapacityRefusal
		if operation == "prepare" && errors.As(e, &cap) && cap.Metrics != nil {
			m := cap.Metrics
			_ = json.NewEncoder(diagnostic).Encode(struct {
				Schema, Operation, Reason, Action           string
				Spent, Protected, Limit, Available, Deficit uint64
			}{"lsp-trace.folder-preparation-refusal.v1", "prepare", cap.Reason, "STOP", m.Spent, m.Protected, m.Limit, m.Available, m.Deficit})
			return 1
		}
		return fail(e)
	}
	decorate := func(task ai.DurableTask) ai.DurableTask {
		if task.ReviewerRecovery != nil {
			return censusOwnerTask(task, dir)
		}
		if explicit != "" {
			return censusTaskStoreContext(task, explicit)
		}
		return censusOwnerTask(task, dir)
	}
	switch value := result.(type) {
	case []byte:
		// record-view is already encoded and bounded including pinned operations.
		if _, e = out.Write(value); e != nil {
			return fail(e)
		}
		return 0
	case ai.DurableTask:
		result = decorate(value)
	case censusRecordResponse:
		value.Task = decorate(value.Task)
		result = value
	case censusRecordPacket:
		for name, argv := range value.Assignment.Operations {
			if explicit != "" {
				argv = censusPinOperation(argv, "--publication-root", explicit)
			} else {
				argv = censusPinOperation(argv, "--store", dir)
			}
			value.Assignment.Operations[name] = argv
		}
		result = value
	case ai.WorkManifest:
		value.Task = decorate(value.Task)
		for i := range value.Records {
			value.Records[i] = censusAdvertiseReadingRecord(value.Task, value.Records[i])
			if len(value.Records[i].Operations["record_read"]) > 0 {
				value.Records[i].Operations["record_root"] = []string{"lsp-trace", "census", "durable", "record-view", run, value.Task.TaskID, "root", "-", "0", "text"}
			}
			for name, argv := range value.Records[i].Operations {
				if explicit != "" {
					argv = censusPinOperation(argv, "--publication-root", explicit)
				} else {
					argv = censusPinOperation(argv, "--store", dir)
				}
				value.Records[i].Operations[name] = argv
			}
		}
		result = value
	}
	if e = json.NewEncoder(out).Encode(result); e != nil {
		return fail(e)
	}
	return 0
}
