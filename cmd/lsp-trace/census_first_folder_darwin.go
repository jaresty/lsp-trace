package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/censusacquisition"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	pa "lsp-trace/internal/partitionaccounting"
	product "lsp-trace/internal/privatehostproductv3"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"time"
)

func firstFolderStart(ctx context.Context, o censusCLIOptions, s ai.DurableStore, st ai.InventoryJobStatus, construct censusInventoryConstruction, out, diag io.Writer) (bool, int) {
	// Only Start has the live index returned by enumeration of this newly
	// created job. Reopening a recorded owner never selects a new workflow.
	bareStart := o.FolderInvocation && st.HasLiveFolderIndex()
	if st.Enumeration != nil && (bareStart || st.NeedsMembershipPages() || st.Enumeration.Counts.Regular > 8 || !is.SingleIndexFits(st.Enumeration.CommittedSegmentBytes)) && !st.Enumeration.UnknownRemainder && st.Enumeration.Counts.Selected > 0 && st.Enumeration.Counts.Regular == st.Enumeration.Counts.Selected+st.Enumeration.Counts.NotSource && st.Enumeration.Counts.Unavailable == 0 && st.Enumeration.Counts.UnsupportedKind == 0 {
		p, proof, e := s.IndexedFolderOwner(ctx, st)
		if e != nil {
			return true, writeFolderClaimFailure(diag, st.RunID, e)
		}
		if p.NeedsClaimedReplay() || p.Count() > 1 {
			end := time.Now().Add(min(o.RequestTimeout, 15*time.Second))

			if !o.TimeoutExplicit {
				o.Timeout = 180 * time.Second
			}
			o.durableDeadline = time.Now().Add(min(180*time.Second, o.Timeout))
			if bareStart {
				end = minTimeForFolder(time.Now().Add(sessionruntime.FrozenPartitionWindow), o.durableDeadline)
				if d, ok := ctx.Deadline(); ok {
					end = minTimeForFolder(end, d)
				}
			}
			captureRoot, err := s.Root.OpenPrivateChild("durable", true)
			if err != nil {
				return true, writeClaimedFolderFailure(diag, st.RunID, "open_range_capture")
			}
			defer captureRoot.Close()
			capture := ai.FolderRangeCapture{Root: captureRoot, Deadline: o.durableDeadline, ByteLimit: o.CompletionByteLimit, PacketLimit: o.CompletionPacketLimit}
			var freezer *ai.RangeYieldOwner
			o.PartitionOnlyRecovery = true
			if o.PartitionOnlyRecovery {
				o.PartitionTrafficPolicy = is.PartitionTraversalPolicy
			}
			makeRange, service := folderRangeCallbacks(o, st.RunID, construct, end)
			p.RestrictVerificationDeadline(minTimeForFolder(end, o.durableDeadline))
			indexedRange := makeRange
			if bareStart && !o.TimeoutExplicit {
				o.IndexedCheckpoint = !o.PartitionOnlyRecovery
				o.RangeDirectCleanup = true
				indexedRange = indexedCheckpointRange(makeRange)
			}
			done, e := p.ExecuteStart(ctx, proof, indexedRange, service, capture.Transfer, func(p *is.FolderPartitionsV2) error {
				raw, err := json.Marshal(o)
				if err != nil {
					return err
				}
				freezeCtx, stop := context.WithDeadline(ctx, minTimeForFolder(end, o.durableDeadline))
				defer stop()
				freezer, err = s.FreezeRanges(freezeCtx, p, st.RunID, o.Workspace, raw, o.durableDeadline, o.CompletionByteLimit, o.CompletionPacketLimit)
				return err
			})
			if e == nil && freezer != nil {
				if len(done) != 1 {
					return true, 1
				}
				head, err := freezer.Yield(ctx, p, done[0], &capture)
				if err != nil {
					return true, writeClaimedFolderFailure(diag, st.RunID, "range_yield")
				}
				if bareStart && !o.TimeoutExplicit {
					return true, driveFolderRanges(ctx, st.RunID, head, diag, func(current string, next *string) int {
						return consumeRangeStep(ctx, s, st.RunID, current, construct, out, diag, func(err error) int { return folderSealFailure(diag, st.RunID, p, err) }, next)
					})
				}
				return true, writeRangeContinuation(out, s.Directory, st.RunID, head)
			}
			if d, ok := e.(*is.VerifiedFolderDenominator); ok && d.NativePlan != nil && d.NativePlan.Ranges > is.PreparedRouteThreshold() {
				opts, err := json.Marshal(o)
				if err != nil {
					return true, 1
				}
				expiry := o.durableDeadline
				if !o.TimeoutExplicit {
					expiry = time.Time{}
				}
				head, err := s.BeginNativePrep(ctx, st.RunID, d, opts, expiry, min(o.RequestTimeout, 15*time.Second))
				if err != nil {
					return true, writeClaimedFolderFailure(diag, st.RunID, "begin_source_preparation")
				}
				return true, writePrep(out, s.Directory, st.RunID, head, false)
			}
			var held *is.CommittedCursorTransferError
			if errors.As(e, &held) && held.CandidateBoundary().Cursor != "" {
				raw, _ := json.Marshal(o)
				head, err := s.YieldCandidate(ctx, st.RunID, held, raw)
				if err != nil {
					return true, writeClaimedFolderFailure(diag, st.RunID, "candidate_yield")
				}
				return true, writeRangeContinuation(out, s.Directory, st.RunID, head)
			}
			if e != nil {
				return true, folderAcquisitionFailure(diag, st.RunID, p, len(done), e)
			}
			child, cancel := context.WithDeadline(ctx, end)
			defer cancel()
			var prepared ai.DurableTask
			var handoff *ai.DurableTask
			if bareStart {
				handoff = &prepared
			}
			if e := partitionController(child, o, s, st.RunID, p, done, out, handoff); e != nil {
				return true, folderSealFailure(diag, st.RunID, p, e)
			}
			cancel()
			if prepared.Phase != "" {
				if err := finishLinkedFolderPreparation(ctx, s.Directory, st.RunID, o.durableDeadline, prepared, out); err != nil {
					return true, writeClaimedFolderFailure(diag, st.RunID, "folder_preparation")
				}
			}
			return true, 0
		}
	}
	return firstFolderWithController(ctx, o, s, st, construct, out, diag, startCensusDurableInventoryObserved)
}

// Finish only machine-owned preparation. The caller receives the first semantic
// task; no PrepareInputs claim is retried if its outcome is uncertain.
func finishLinkedFolderPreparation(ctx context.Context, parent, run string, deadline time.Time, task ai.DurableTask, out io.Writer) (err error) {
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	dir, err := censusOwnedDirectory(parent, "durable", false)
	if err != nil {
		return err
	}
	root, path, err := openSelectedCensusStore("", dir)
	if err != nil {
		return err
	}
	store := ai.DurableStore{Root: root, Directory: path}
	for task.Phase == "PrepareInputs" {
		if ctx.Err() != nil || task.RunID != run || task.TaskID == "" || task.Status != "PENDING" || task.Role != "controller" {
			err = ai.ErrDurableInventory
			break
		}
		previous := task.TaskID
		task, err = store.PrepareFolderInput(ctx, run, previous)
		if err != nil {
			break
		}
		if task.RunID != run || task.PreviousTaskID != previous || task.TaskID == previous {
			err = ai.ErrDurableInventory
			break
		}
	}
	if err = errors.Join(err, root.Close()); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(censusTaskStoreContext(task, parent))
}

type firstFolderController func(context.Context, censusCLIOptions, product.InventoryNativeInputsV3, []product.InventoryTargetV3, []ai.Lead, io.Writer, is.DiscoveryProducer, is.DiscoveryCompletion, *ai.DurableTask) error

func firstFolderWithController(ctx context.Context, o censusCLIOptions, s ai.DurableStore, st ai.InventoryJobStatus, construct censusInventoryConstruction, out, diag io.Writer, start firstFolderController) (bool, int) {
	if st.Enumeration == nil || st.Enumeration.Counts.Selected == 0 || st.Enumeration.Counts.Selected > 16 || st.Enumeration.UnknownRemainder {
		return false, 0
	}
	p, e := s.FreshFirstFolderPreview(ctx, st)
	if e != nil {
		return false, 0
	}
	fail := func(stage censusFailureStage, e error) int { return writeCensusFailure(diag, stage, true, e) }
	end := time.Now().Add(min(o.RequestTimeout, 15*time.Second))
	c, e := construct(ai.InventoryNativeBatchV1{Workspace: o.Workspace, Members: p.Members(), FirstFolder: true}, end, nil)
	if e != nil {
		return true, fail(censusStageConfig, e)
	}
	if o.FolderInvocation {
		c.FolderDepths = sessionruntime.FolderMixedDepths{Enabled: true, Down: o.DownDepth, Up: o.UpDepth}
	}
	permit, e := s.ReserveFirstFolder(ctx, st.RunID, st.Head, p, c)
	if e != nil {
		if errors.Is(e, ai.ErrFolderClaimSpent) {
			return true, writeClaimedFolderFailure(diag, st.RunID, "single_window_verification")
		}
		if errors.Is(e, ai.ErrFolderClaimUnconfirmed) {
			return true, writeFolderClaimFailure(diag, st.RunID, e)
		}
		return true, fail(censusStageAcquisition, e)
	}
	child, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	op, root, e := permit.Open(child, c)
	if e != nil {
		return true, fail(censusStageAcquisition, e)
	}
	// Keep successor bytes in the same storage quota. Public operations use
	// the existing --publication-root BASE => BASE/durable selection rule.
	o.durablePublicRoot = s.Directory
	o.durableStorePath, e = censusOwnedDirectory(s.Directory, "durable", false)
	if e != nil {
		root.Close()
		return true, fail(censusStageConfig, e)
	}
	o.PublicationRoot, e = censusOwnedDirectory(s.Directory, "first-folder-"+st.RunID, true)
	if e != nil {
		root.Close()
		return true, fail(censusStageConfig, e)
	}
	if !o.TimeoutExplicit {
		o.Timeout = 180 * time.Second
	}
	o.durableDeadline = time.Now().Add(min(o.Timeout, 180*time.Second))
	var task ai.DurableTask
	var response bytes.Buffer
	code := executeFirstFolder(child, o, p.Files(), op, root, c, &response, func(ctx context.Context, o censusCLIOptions, inputs product.InventoryNativeInputsV3, targets []product.InventoryTargetV3, leads []ai.Lead, out io.Writer, _ product.ApplicationGrant, _ string, expected is.DiscoveryProducer, proof is.DiscoveryCompletion) error {
		return start(ctx, o, inputs, targets, leads, out, expected, proof, &task)
	}, fail)
	if code != 0 {
		return true, code
	}
	if e = s.LinkFirstFolder(child, permit, op, task); e != nil {
		return true, fail(censusStageAssembly, e)
	}
	if _, e = response.WriteTo(out); e != nil {
		return true, fail(censusStageAssembly, e)
	}
	return true, 0
}

// This caller has a committed partition-owner claim; rerunning Start cannot
// recover its execution authority, even when no provider was reached.
func writeClaimedFolderFailure(w io.Writer, run, operation string, progress ...is.ConfirmedRangeProgress) int {
	return writeClaimedFolderDiagnostic(w, run, operation, nil, progress...)
}

func writeClaimedFolderDiagnostic(w io.Writer, run, operation string, refusal *is.RangePreclaimRefusal, progress ...is.ConfirmedRangeProgress) int {
	d := map[string]any{"schema_version": "lsp-trace.folder-claimed-refusal.v1", "RunID": run, "Operation": operation, "Status": "CLAIMED_OUTCOME_UNCONFIRMED", "Action": "OBSERVE_OWNER_STATUS", "retry": false}
	if refusal != nil {
		d["preclaim"] = refusal
	}
	if len(progress) == 1 {
		d["ConfirmedProgress"] = progress[0]
	}
	_ = json.NewEncoder(w).Encode(d)
	return 1
}

func writeFolderClaimFailure(w io.Writer, run string, err error) int {
	status, action := "NOT_CLAIMED_BY_INVOCATION", "STOP"
	if errors.Is(err, ai.ErrFolderClaimUnconfirmed) {
		status, action = "CLAIM_UNCONFIRMED", "OBSERVE_OWNER_STATUS"
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"schema_version": "lsp-trace.folder-claim-refusal.v1", "RunID": run, "Operation": "partition_owner_claim", "Status": status, "Action": action, "retry": false})
	return 1
}

type checkpointRangeFactory = func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error)

func indexedCheckpointRange(base checkpointRangeFactory) checkpointRangeFactory {
	return func(i int, members []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error) {
		c, err := base(i, members)
		c.IndexedOrdinaryAckWait = true
		c.PreparedDirectCleanup = true
		return c, err
	}
}

func folderRangeCallbacks(o censusCLIOptions, run string, construct censusInventoryConstruction, end time.Time) (func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error) {
	return func(ordinal int, m []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error) {
			c, e := construct(ai.InventoryNativeBatchV1{RunID: run, Workspace: o.Workspace, Ordinal: ordinal, Members: m, FirstFolder: true}, end, nil)
			if e != nil {
				return c, e
			}
			depths := sessionruntime.FolderMixedDepths{Enabled: true, Down: o.DownDepth, Up: o.UpDepth}
			if c.FolderDepths.Enabled && c.FolderDepths != depths {
				return c, is.ErrDiscoveryProvenance
			}
			if !o.PartitionOnlyRecovery || o.PartitionTrafficPolicy != is.PartitionTraversalPolicy {
				return c, is.ErrDiscoveryProvenance
			}
			c.PartitionOnlyRecovery = true
			c.FrozenCensusTraffic = true
			c.FolderDepths = depths
			return c, nil
		}, func(files []censusacquisition.SourceFile, _ func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
			return censusScopedMixedDiscovery(o, files, true)
		}
}
func writePrep(out io.Writer, dir, run, head string, done bool) int {
	op := map[string][]string{"status": censusOwnerArgv(dir, "status", run)}
	status := "SOURCE_PAGES_PREPARED_NO_RANGE_AUTHORITY"
	if !done {
		status = "READY_PREPARE_SOURCE_PAGE"
		op["prepare-source-page"] = censusOwnerArgv(dir, "prepare-source-page", run, head)
	}
	if json.NewEncoder(out).Encode(struct {
		RunID, Head, Status string
		Operations          map[string][]string
	}{run, head, status, op}) != nil {
		return 1
	}
	return 0
}
func prepareAdvertisedPage(ctx context.Context, s ai.DurableStore, run, head string, out io.Writer, fail func(error) int) int {
	h, done, e := s.PrepareNativePage(ctx, run, head)
	if e != nil {
		return fail(e)
	}
	if done && s.PreparedOrdinalReady(ctx, run, h) {
		return writePreparedOrdinal(out, s.Directory, run, h)
	}
	return writePrep(out, s.Directory, run, h, done)
}
func writeRangeContinuation(out io.Writer, dir, run, head string) int {
	if json.NewEncoder(out).Encode(struct {
		RunID, Head, Status string
		Operations          map[string][]string
	}{run, head, "READY_NEXT_RANGE", map[string][]string{"next-range": censusOwnerArgv(dir, "next-range", run, head), "status": censusOwnerArgv(dir, "status", run)}}) != nil {
		return 1
	}
	return 0
}

// Each head passed to step was returned by a successful checkpoint commit.
// Never issue another claim after cancellation or an uncertain step outcome.
func driveFolderRanges(ctx context.Context, run, head string, diag io.Writer, step func(string, *string) int) int {
	for head != "" {
		if ctx.Err() != nil {
			_ = json.NewEncoder(diag).Encode(map[string]string{"RunID": run, "Head": head, "Status": "STOPPED_BEFORE_NEXT_CLAIM", "Action": "OBSERVE_OWNER_STATUS"})
			return 1
		}
		var next string
		code := step(head, &next)
		if code != 0 || next == "" {
			return code
		}
		if next == head {
			return writeClaimedFolderFailure(diag, run, "unchanged_range_head")
		}
		head = next
	}
	return 1
}

func consumeAdvertisedRange(ctx context.Context, s ai.DurableStore, run, head string, construct censusInventoryConstruction, out, diag io.Writer, fail func(error) int) int {
	return consumeRangeStep(ctx, s, run, head, construct, out, diag, fail, nil)
}
func consumeRangeStep(parent context.Context, s ai.DurableStore, run, head string, construct censusInventoryConstruction, out, diag io.Writer, fail func(error) int, next *string) int {
	began := time.Now()
	ctx, stop := context.WithDeadline(parent, began.Add(15*time.Second))
	defer stop()
	root, e := s.Root.OpenPrivateChild("durable", false)
	if e != nil {
		return fail(e)
	}
	defer root.Close()
	m, x, c, proof, e := s.ClaimNextRange(ctx, run, head, root)
	if e != nil {
		return fail(e)
	}
	if m.Candidate != nil {
		b, opts := *m.Candidate, m.Options
		var o censusCLIOptions
		if json.Unmarshal(opts, &o) != nil {
			return fail(ai.ErrDurableInventory)
		}
		end := time.Unix(0, b.Deadline)
		mk, svc := folderRangeCallbacks(o, run, construct, end)
		if o.IndexedCheckpoint {
			mk = indexedCheckpointRange(mk)
		}
		var sealHead, nextHead string
		err := is.ExecuteCandidateSuccessor(ctx, s.Root, run, b, proof, mk, svc, func(bound context.Context, c is.RangeCapture, plan string) error {
			return ai.VerifyCandidateCapture(bound, root, run, plan, c)
		}, func(bound context.Context, c is.RangeCapture, owner sessionruntime.PrivateDiscoveryOwnedMethods, row []pa.Candidate, priorBytes int) ([]publication.StoredObject, error) {
			return ai.StageCandidateOriginal(bound, root, run, c, owner, row, priorBytes)
		}, func(bound context.Context, handoff is.CandidateBatchHandoff) error {
			var e error
			nextHead, e = s.AdvanceCandidate(bound, run, handoff)
			return e
		}, func(bound context.Context, owner is.CandidateSealOwner) error {
			work, err := s.Root.OpenPrivateChild("first-folder-"+run, true)
			if err != nil {
				return err
			}
			defer work.Close()
			ctrl, err := work.OpenPrivateChild("folder-controller", true)
			if err != nil {
				return err
			}
			defer ctrl.Close()
			q := applicationCoordinatorQuote(1, 0)
			bounds := [14]uint64{q.LogicalBytes, q.ReadHashBytes, q.WriteBytes, q.Records, q.ParserBytes, q.ProviderRequests, q.ProviderMessages, q.Work, q.ActiveNS, q.Calls, q.RequestBytes, q.ResponseBytes, q.WireBytes, q.OutputBytes}
			ref, expected, err := owner.Freeze(bound, ctrl, bounds)
			if err != nil {
				return err
			}
			sealHead, err = s.BindCandidateSeal(bound, run, expected, ref)
			return err
		})
		if err != nil {
			reason := "Successor verification or receipt not confirmed; no replay."
			var stage is.CandidateRefusal
			if errors.As(err, &stage) {
				reason = stage.Error()
			}
			_ = json.NewEncoder(diag).Encode(map[string]string{"Status": "SUCCESSOR_SPENT", "Reason": reason})
			return 1
		}
		if nextHead != "" {
			return writeRangeContinuation(out, s.Directory, run, nextHead)
		}
		if sealHead != "" {
			_ = json.NewEncoder(out).Encode(map[string]any{"Status": "READY_CANDIDATE_SEAL", "Head": sealHead, "Operations": map[string][]string{"seal": censusOwnerArgv(s.Directory, "seal", run, sealHead)}})
			return 0
		}
		_ = json.NewEncoder(out).Encode(map[string]string{"Status": "CANDIDATE_SUFFIX_EXECUTED"})
		return 0
	}
	var o censusCLIOptions
	if json.Unmarshal(m.Options, &o) != nil {
		return fail(ai.ErrDurableInventory)
	}
	o.durableDeadline = time.Unix(0, m.Deadline)
	end := began.Add(min(o.RequestTimeout, 15*time.Second))
	end = minTimeForFolder(end, o.durableDeadline)
	op, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	mk, service := folderRangeCallbacks(o, run, construct, end)
	if o.RangeDirectCleanup {
		mk = indexedCheckpointRange(mk)
	}
	p, done, e := m.Snapshot.Resume(op, s.Root, x, proof, m.CommittedBytes(), mk, service, c.Transfer)
	if e != nil {
		return folderAcquisitionFailure(diag, run, p, int(p.ConfirmedProgress().Captured), e)
	}
	if f := m.Intermediate(); f != nil {
		if len(done) != 1 {
			return fail(ai.ErrDurableInventory)
		}
		head, e := f.Yield(op, p, done[0], c)
		if e != nil {
			return fail(e)
		}
		if s.FolderVerifyReady(op, run, head) {
			if next == nil {
				return writeVerifyContinuation(out, s.Directory, run, head)
			}
			for more := true; more; {
				if err := parent.Err(); err != nil {
					return fail(err)
				}
				previous := head
				window, stopWindow := context.WithDeadline(parent, minTimeForFolder(time.Now().Add(15*time.Second), o.durableDeadline))
				head, more, e = s.VerifyFolderFinalWindow(window, run, previous)
				stopWindow()
				if e != nil {
					return fail(e)
				}
				if head == "" || head == previous {
					return fail(ai.ErrDurableInventory)
				}
			}
		}
		if next != nil {
			*next = head
			return 0
		}
		return writeRangeContinuation(out, s.Directory, run, head)
	}
	var prepared ai.DurableTask
	var handoff *ai.DurableTask
	if next != nil {
		handoff = &prepared
	}
	if e = partitionController(op, o, s, run, p, done, out, handoff); e != nil {
		return folderSealFailure(diag, run, p, e)
	}
	if prepared.Phase != "" {
		cancel()
		if err := finishLinkedFolderPreparation(parent, s.Directory, run, o.durableDeadline, prepared, out); err != nil {
			return fail(err)
		}
	}
	return 0
}

func minTimeForFolder(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func folderAcquisitionFailure(diag io.Writer, run string, p is.FolderPartitionsV2, n int, e error) int {
	var denominator *is.VerifiedFolderDenominator
	if errors.As(e, &denominator) && denominator.Run == run {
		d := map[string]any{"schema_version": "lsp-trace.folder-denominator.v1", "RunID": run, "Status": "MEMBERSHIP_VERIFIED_NATIVE_PLAN_UNAVAILABLE", "OrderedMembershipDigest": denominator.Ordered, "SegmentTail": denominator.Tail, "RegularFiles": denominator.Regular, "Pages": denominator.Pages, "retry": false}
		if p := denominator.NativePlan; p != nil {
			d["Status"] = "NATIVE_PLAN_STAGED_NO_RANGE_AUTHORITY"
			d["PlanIdentity"] = p.Identity
			d["PlannedRanges"] = p.Ranges
			d["NativeSortDebit"] = p.StageDebit
		}
		_ = json.NewEncoder(diag).Encode(d)
		return 1
	}
	var checkpoint *is.CommittedCursorTransferError
	if errors.As(e, &checkpoint) {
		if phase, next, spent := checkpoint.CursorCheckpoint(); phase == "CANDIDATE_HELD" {
			_ = json.NewEncoder(diag).Encode(map[string]any{"schema_version": "lsp-trace.folder-candidate-hold.v1", "RunID": run, "Status": "CANDIDATE_PREFIX_RETAINED", "Reason": "SINGLE_WINDOW_GRANT_SPENT", "Next": next, "Spent": spent, "Action": "STOP", "retry": false})
			return 1
		}
	}
	if errors.Is(e, ai.ErrRangeCaptureSpent) {
		_ = json.NewEncoder(diag).Encode(map[string]any{"ConfirmedProgress": p.ConfirmedProgress(), "retry": false, "RunID": run, "Operation": "range_capture", "Status": "UNCERTAIN_SPENT", "Action": "STOP"})
		return 1
	}
	if writeRangeCapacityFailure(diag, run, n, e, p.ConfirmedProgress()) {
		return 1
	}
	refusal, known := is.PrivateDiscoveryOperationRefusalV2(e)
	if !known {
		var preclaim *is.RangePreclaimRefusal
		errors.As(e, &preclaim)
		return writeClaimedFolderDiagnostic(diag, run, "range_acquisition", preclaim, p.ConfirmedProgress())
	}
	// Only report validated bounded diagnostics. A partial partition does
	// not contribute a completion or a published evidence denominator.
	_ = json.NewEncoder(diag).Encode(struct {
		Schema, RunID, Status                  string
		CompletedPartitions, PlannedPartitions int
		ConfirmedProgress                      is.ConfirmedRangeProgress
		Refusal                                sessionruntime.PrivateDiscoveryRefusal
	}{"lsp-trace.partition-refusal.v2", run, "PARTIAL", n, p.Count(), p.ConfirmedProgress(), refusal})
	return 1
}
func folderSealFailure(diag io.Writer, run string, p is.FolderPartitionsV2, e error) int {
	var seal *ai.RangeSealCapacityRefusal
	if errors.As(e, &seal) {
		status := "NOT_CLAIMED"
		if seal.JournalSpent {
			status = "SPENT_NO_SUCCESSOR"
		}
		_ = json.NewEncoder(diag).Encode(struct {
			Schema, Operation, RunID, Reason, Status, Action, Scope string
			RunSpent                                                uint64
			Metrics                                                 ai.CapacityMetrics
		}{"lsp-trace.range-seal-refusal.v1", "range_membership_seal", run, "CAPACITY_BYTES", status, "STOP", seal.Scope, seal.RunSpent, seal.Metrics})
		return 1
	}
	if errors.Is(e, ai.ErrRangeSealSpent) {
		_ = json.NewEncoder(diag).Encode(map[string]string{"RunID": run, "Operation": "range_membership_seal", "Status": "UNCERTAIN_SPENT", "Action": "OBSERVE_CURRENT_TASK"})
		return 1
	}
	var quote *ai.CompletionQuoteRefusal
	if errors.As(e, &quote) {
		_ = json.NewEncoder(diag).Encode(struct {
			Schema, Reason, Action string
			Required, Limit        uint64
		}{"lsp-trace.folder-completion-refusal.v1", quote.Error(), "STOP", quote.Required, quote.Limit})
		return 1
	}
	if writeCensusCapacityFailure(diag, e) {
		return 1
	}
	return writeClaimedFolderFailure(diag, run, "range_controller", p.ConfirmedProgress())
}

func writeVerifyContinuation(out io.Writer, dir, run, head string) int {
	if json.NewEncoder(out).Encode(struct {
		RunID, Head, Status string
		Operations          map[string][]string
	}{run, head, "VERIFY_FROZEN_PREFIX", map[string][]string{"verify-ranges": censusOwnerArgv(dir, "verify-ranges", run, head), "status": censusOwnerArgv(dir, "status", run)}}) != nil {
		return 1
	}
	return 0
}
func verifyAdvertisedRanges(ctx context.Context, s ai.DurableStore, run, head string, out io.Writer, fail func(error) int) int {
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	head, more, e := s.VerifyFolderFinalWindow(ctx, run, head)
	if e != nil {
		return fail(e)
	}
	if more {
		return writeVerifyContinuation(out, s.Directory, run, head)
	}
	return writeRangeContinuation(out, s.Directory, run, head)
}

func writePreparedOrdinal(out io.Writer, dir, run, head string) int {
	if e := json.NewEncoder(out).Encode(struct {
		RunID, Head, Status, Qualification string
		Operations                         map[string][]string
	}{run, head, "READY_PREPARED_RANGE", "Exact-head admission; peer effects require funded verification and service. No lookup refund or replay.", map[string][]string{"prepared-range": censusOwnerArgv(dir, "prepared-range", run, head), "status": censusOwnerArgv(dir, "status", run)}}); e != nil {
		return 1
	}
	return 0
}
func consumePreparedOrdinal(ctx context.Context, s ai.DurableStore, run, head string, construct censusInventoryConstruction, out io.Writer, fail func(error) int) int {
	owner, e := s.ClaimPreparedOrdinal(ctx, run, head)
	if e != nil {
		return fail(e)
	}
	raw, end := owner.Options()
	var o censusCLIOptions
	if json.Unmarshal(raw, &o) != nil {
		return fail(ai.ErrDurableInventory)
	}
	o.durableDeadline = end
	mk, svc := folderRangeCallbacks(o, run, construct, end)
	h, ready, e := owner.Execute(mk, svc)
	if e != nil {
		return fail(e)
	}
	if ready {
		return writePreparedOrdinal(out, s.Directory, run, h)
	}
	if action := s.PreparedTerminalAction(ctx, run, h); action != "" {
		return writePreparedTerminal(out, s.Directory, run, h, action)
	}
	if json.NewEncoder(out).Encode(struct {
		RunID, Head, Status string
		Operations          map[string][]string
	}{run, h, "CAPTURED_PREFIX_NO_NEXT_AUTHORITY", map[string][]string{"status": censusOwnerArgv(s.Directory, "status", run)}}) != nil {
		return 1
	}
	return 0
}
