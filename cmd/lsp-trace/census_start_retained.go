//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censusrequest"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	product "lsp-trace/internal/privatehostproductv3"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/strictjson"
)

// A supplied pin validates bytes, not historical publication custody or
// provider authentication. No receipt-based startup or implicit input exists.
type censusRetainedPinnedSeal struct {
	Path       string `json:"path"`
	Digest     string `json:"digest"`
	ByteLength uint64 `json:"byte_length"`
}

type censusRetainedStartInput struct {
	DescriptionReview string                    `json:"description_review,omitempty"`
	PinnedSeal        *censusRetainedPinnedSeal `json:"pinned_seal"`
	Interpreter       string                    `json:"interpreter"`
	Reviewer          string                    `json:"reviewer"`
	ReviewMode        cat.ReviewModeV3          `json:"review_mode"`
}

func runCensusStartRetained(args []string, input io.Reader, out, diagnostic io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runCensusStartRetainedContext(ctx, args, input, out, diagnostic)
}

func runCensusStartRetainedContext(parent context.Context, args []string, input io.Reader, out, diagnostic io.Writer) int {
	stage, source, destination := "configuration", "", ""
	var prepared ai.RetainedWorkspaceStart
	var initialized bool
	fail := func(err error) int {
		code := "RETAINED_START_REFUSED"
		if errors.Is(err, context.Canceled) {
			code = "CANCELLED"
		}
		if errors.Is(err, context.DeadlineExceeded) {
			code = "DEADLINE_EXCEEDED"
		}
		operations := map[string][]string{}
		if prepared.Task.RunID != "" && destination != "" {
			operations["current_task"] = censusOwnerArgv(destination, "task", prepared.Task.RunID)
			operations["work"] = censusOwnerArgv(destination, "work", prepared.Task.RunID)
		}
		_ = json.NewEncoder(diagnostic).Encode(map[string]any{
			"schema_version": "lsp-trace.retained-start-command.v1", "code": code, "stage": stage,
			"store": destination, "run_id": prepared.Task.RunID, "task_id": prepared.Task.TaskID,
			"state_may_be_committed": initialized, "preparation": prepared.Preparation, "operations": operations,
			"action": "STOP; preserve store and evidence; observe current_task if available; otherwise inspect retained preparation; do not retry, replay or rebase", "retry": false,
			"policy_status": retainedMixedCandidate, "authority": 0, "accepted": false, "completeness": "UNKNOWN", "absence": "PROHIBITED", "source_ceiling": "ANALYZED_VERSION_UNVERIFIED",
		})
		return 1
	}
	// Separate grammar: no RunID, implicit store, provider or admission flags.
	timeout := time.Duration(censusrequest.DefaultTimeoutMS) * time.Millisecond
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		name := args[i]
		if seen[name] || i+1 >= len(args) {
			return fail(ai.ErrDurableInventory)
		}
		seen[name] = true
		i++
		value := args[i]
		switch name {
		case "--store":
			destination = value
		case "--timeout":
			var err error
			timeout, err = time.ParseDuration(value)
			if err != nil {
				return fail(err)
			}
		default:
			return fail(ai.ErrDurableInventory)
		}
	}
	if parent == nil || destination == "" || timeout <= 0 || timeout > time.Duration(censusrequest.DefaultTimeoutMS)*time.Millisecond {
		return fail(ai.ErrDurableInventory)
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	stage = "input"
	raw, err := readCensusDurableInputBound(ctx, input, 64<<10)
	if err != nil {
		return fail(err)
	}
	if len(raw) > 64<<10 || !utf8.Valid(raw) {
		return fail(ai.ErrDurableInventory)
	}
	if err = strictjson.RejectDuplicates(raw); err != nil {
		return fail(err)
	}
	var request censusRetainedStartInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&request); err != nil {
		return fail(err)
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return fail(ai.ErrDurableInventory)
	}
	// Presence is checked separately from zero values: null is not an input mode.
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return fail(ai.ErrDurableInventory)
	}
	for key := range fields {
		switch key {
		case "pinned_seal", "interpreter", "reviewer", "review_mode", "description_review":
		default:
			return fail(ai.ErrDurableInventory)
		}
		if bytes.Equal(bytes.TrimSpace(fields[key]), []byte("null")) {
			return fail(ai.ErrDurableInventory)
		}
	}
	if _, present := fields["description_review"]; present && request.DescriptionReview != ai.DescriptionReviewExactCandidateV1 {
		return fail(ai.ErrDurableInventory)
	}
	{
		pin := request.PinnedSeal
		var nested map[string]json.RawMessage
		if pin == nil || json.Unmarshal(fields["pinned_seal"], &nested) != nil || len(nested) != 3 {
			return fail(ai.ErrDurableInventory)
		}
		for _, key := range []string{"path", "digest", "byte_length"} {
			if len(nested[key]) == 0 || bytes.Equal(bytes.TrimSpace(nested[key]), []byte("null")) {
				return fail(ai.ErrDurableInventory)
			}
		}
		// Exactly the existing ReopenMixedSeal/checked-reader length domain.
		// Reject before converting, opening, reading, or allocating file bytes.
		if pin.ByteLength == 0 || pin.ByteLength >= math.MaxInt64 || !filepath.IsAbs(pin.Path) || filepath.Clean(pin.Path) != pin.Path {
			return fail(ai.ErrDurableInventory)
		}
		if len(pin.Digest) != 71 || !strings.HasPrefix(pin.Digest, "sha256:") || strings.Trim(pin.Digest[7:], "0123456789abcdef") != "" {
			return fail(ai.ErrDurableInventory)
		}
		source = filepath.Dir(pin.Path)
	}
	if strings.TrimSpace(request.Interpreter) == "" || strings.TrimSpace(request.Reviewer) == "" || !request.ReviewMode.Valid() || !request.ReviewMode.AllowsSameActor() && request.Interpreter == request.Reviewer {
		return fail(ai.ErrDurableInventory)
	}
	stage = "paths"
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination || censusPathWithin(source, destination) || censusPathWithin(destination, source) {
		return fail(ai.ErrDurableInventory)
	}
	// The file's parent is only a read-only directory capability, never a
	// manufactured publication receipt or caller-supplied publication root.
	sourceRoot, _, err := openSelectedCensusStore("", source)
	if err != nil {
		return fail(err)
	}
	defer sourceRoot.Close()
	destinationParent, _, err := openSelectedCensusStore("", filepath.Dir(destination))
	if err != nil {
		return fail(err)
	}
	defer destinationParent.Close()
	if _, err = os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return fail(ai.ErrDurableInventory)
	}
	stage = "retained_reopen"
	pinned := request.PinnedSeal
	sealedBytes, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, sourceRoot, filepath.Base(pinned.Path), int64(pinned.ByteLength))
	if err != nil {
		return fail(err)
	}
	if uint64(len(sealedBytes)) != pinned.ByteLength {
		return fail(ai.ErrDurableInventory)
	}
	seal, err := census.OpenMixedSeal(ctx, sealedBytes, pinned.Digest)
	if err != nil {
		return fail(err)
	}
	grouped, err := census.GroupRetainedWorkspaceMixedForVersion(ctx, seal, census.RetainedWorkspaceGroupingVersionV2)
	if err != nil {
		return fail(err)
	}
	// No destination semantic initialization occurs until config, paths, input
	// and retained grouping have passed. No cleanup or automatic retry thereafter.
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	stage = "destination"
	root, err := destinationParent.OpenPrivateChild(filepath.Base(destination), true)
	if err != nil {
		return fail(err)
	}
	initialized = true
	defer root.Close()
	// A separate bounded command provenance record does not alter accepted
	// evidence identity. It records this invocation, not historical acquisition.
	stage = "input_provenance"
	inputMetadata := struct {
		Schema     string `json:"schema_version"`
		Custody    string `json:"input_provenance"`
		Digest     string `json:"digest"`
		ByteLength uint64 `json:"byte_length"`
		Admission  string `json:"public_admission"`
	}{"lsp-trace.retained-start-input.v1", "SUPPLIED_BYTES_DIGEST_VALIDATED_ONLY", pinned.Digest, pinned.ByteLength, "NO_PUBLIC_ADMISSION"}
	metadata, err := json.Marshal(inputMetadata)
	if err != nil || len(metadata) > 4096 {
		return fail(ai.ErrDurableInventory)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	if _, err = publication.PublishBoundFile(root, "retained-start-input.json", metadata, func(got []byte) error {
		if !bytes.Equal(got, metadata) {
			return ai.ErrDurableInventory
		}
		return nil
	}); err != nil {
		return fail(err)
	}
	pin := cat.NativeDigestV3([]byte("UNSPECIFIED_CALLER_DECLARATION_NO_EXECUTION_AUTHENTICATION"))
	config := ai.RetainedWorkspacePreparationConfig{Interpreter: request.Interpreter, DescriptionReview: request.DescriptionReview,
		Policy: sc.DurableDescribePolicyV1{Reviewer: request.Reviewer, ReviewMode: request.ReviewMode, RolePrompts: [2]string{product.InventoryRolePromptV3("interpreter"), product.InventoryRolePromptV3("reviewer")}},
		Pins:   dw.HostPinsV2{WorkerSHA256: pin, ModelSHA256: pin, GrammarSHA256: pin},
		Limits: dw.SuppliedResponseLimits{MaxAdapterBytes: 64 << 10, MaxSemanticBytes: 32 << 10}, DeadlineMS: int(censusrequest.DefaultRequestTimeoutMS)}
	stage = "semantic_preparation"
	prepared, err = (ai.DurableStore{Root: root, Directory: destination}).StartRetainedWorkspaceReferenceCandidateV4(ctx, seal, grouped, config)
	if err != nil {
		// The public preparation receipt can precede Task. Preserve any available run
		// identity for observation without interpreting or repairing owner internals.
		if prepared.Task.RunID == "" && prepared.Preparation.ID != "" {
			if raw, readErr := publication.ReadObject(root, "retained-workspace-preparation-", prepared.Preparation); readErr == nil {
				var p ai.RetainedWorkspacePreparation
				if json.Unmarshal(raw, &p) == nil {
					prepared.Task.RunID = p.RunID
				}
			}
		}
		return fail(err)
	}
	if err = root.Close(); err != nil {
		return fail(err)
	}
	if err = sourceRoot.Close(); err != nil {
		return fail(err)
	}
	if err = destinationParent.Close(); err != nil {
		return fail(err)
	}
	stage = "output"
	// Native Task remains the success payload; its argv carries the canonical
	// exact store paired with RunID, without a registry or new wrapper schema.
	if err = json.NewEncoder(out).Encode(censusOwnerTask(prepared.Task, destination)); err != nil {
		return fail(err)
	}
	return 0
}
