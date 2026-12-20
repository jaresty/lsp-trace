# Final Reviewer publication recovery: partial implementation checkpoint

> Historical primitive-only checkpoint. The subsequent Go owner implementation and current qualification limits are documented in [reviewer-publication-recovery.md](reviewer-publication-recovery.md). Statements below describe this earlier checkpoint, not the current Go API. Native CLI recovery remains pending.

**Not recovery-ready. No `recover-review` operation is implemented or advertised by this checkpoint. Do not use these helpers directly against a retained run.**

This checkpoint adds two internal publication primitives and an end-to-end narrative publication regression guard. It does **not** implement `DurableStore.RecoverReviewerPublication`, the closed request, durable intent/plan/ledger, recovery-specific Result handling, or native CLI integration. It does not reset a claim, renew a lease, or make ordinary Submit replayable. Parent acceptance of these components is not acceptance of a recovery transaction.

## Implemented components

### Distinct recovery completion receipt

`internal/publication/recovery_completion.go` adds `PublishRecoveryCompletion` and `VerifyRecoveryCompletion`.

- Uses only `inventory-recovery-completion-*` candidates and a distinct `lsp-trace.recovery-completion.v1` receipt format.
- Binds exact successor bytes, immutable intent digest, and immutable plan digest.
- Requires a fresh owner-supplied output verifier before acceptance. The owner must verify **all** planned publication artifacts, not just the corrected catalog.
- Can resume an exact existing candidate after interruption. Candidate-only remains unaccepted.
- Refuses wrong candidates and receipts without replacing them. Receipt publication uses absent-only CAS.
- Takes `VerifiedAt` after output verification, exact candidate reopening, and directory synchronization. It contains no original lease deadline.
- Repeated successful calls reverify output but preserve the existing recovery receipt and its verification time.
- Ordinary timed and untimed readers reject the recovery format. `timed_completion.go` is unchanged.
- The binding is bounded to 4 MiB. The owner remains responsible for durable resource accounting and operation serialization; this primitive does not validate an intent or plan and does not grant acquisition authority.

### Stable per-run operation lock

`internal/publication/reviewer_operation_lock.go` adds `LockReviewerOperation`.

- Uses a persistent, private, single-link per-run lock file and nonblocking flock.
- Does not reuse the parent-wide CAS lock; bound-file CAS can execute while it is held.
- Different runs have distinct locks. Same-run contention returns busy.
- Revalidates root pathname identity and canonicality, lock inode identity, type, ownership policy, link count, size, and permissions.
- `Validate` must be called by the future owner before consequential stages; `Close` reports final validation and close errors.
- Lock files are never deleted. This cannot fence old executors and does not authenticate operator quiescence.
- **Neither ordinary final Reviewer Submit nor a recovery owner is wired to this lock yet.**

### Full narrative publication guard

`TestPortableNarrativeFinalPublicationReadback` uses authored in-package source and a seeded exact-description-review precondition. It does not depend on a provider, retained seal, production store, or external source fixture. It does not qualify fresh V4 acquisition.

The test performs real exact-review approval, GroupDecision, Reviewer, Published successor creation, and full `DurableStore.Result` readback. It checks:

- LF, CR, TAB, CRLF, and repeated LF survive in role, behavior, boundary, limitations, proposal/review reasons, and proposed/reviewed grouping descriptions.
- Original raw candidate bytes, including interior JSON whitespace, remain unchanged.
- Immutable catalog evidence remains unchanged.
- Original GroupDecision and Reviewer task identities/sequences remain in exported decision lineage, followed by the normal Published successor.
- Authority remains 0, Accepted remains false, Status remains PROVISIONAL, completeness UNKNOWN, absence PROHIBITED, and feature/consumer UNRESOLVED.

A temporary old-exporter counterfactual reproduced the spent-claim cutpoint: original Reviewer CLAIMED, exact corrected catalog retained, ordinary Submit replay refused. The original parent predicate was then restored and the test passed. `TestPortableNarrativeGroupingRestrictions` additionally exercises rejected controls, private/absolute paths, file URIs, backslashes, and oversized values in projection-level reasons and identifiers.

## Integration work still required

The following are requirements, not implemented behavior:

1. Closed versioned request and read-only native binding inspection, including exact raw head digest and length, state/input/answer/corrected/proposal bindings, resource allowance, identity, and explicit operator quiescence attestation.
2. Supported-profile checks and complete dependency/historical acceptance validation before effects; exact answer reapplication only to verify existing corrected bytes.
3. Immutable intent retaining original claim/state/accounting and exact answer bytes, with unknown-first-failure qualification; append-only bounded recovery spending/history separate from the semantic ledger.
4. Deterministic final-completion preparation and a durable artifact/report/manifest plan before output effects.
5. Wire both ordinary final Reviewer and recovery publication to the same per-run operation lock. Explicitly require legacy executor termination and exclusive-store operator attestation.
6. Conservative destination classification and full verification: absent destination may publish; exact planned output may be adopted; partial, extra, aliased, or mismatched output must stop untouched.
7. Normal Published successor bound to original semantic context and recovery metadata; exact successor-CAS/receipt crash resumption without creating another successor.
8. Recovery-only accepted/Result branch, preserving old semantic accounting and requiring both the recovery receipt and full artifact verification.
9. Native `recover-review` dispatch, closed bounded stdin, exact store argv advertisement, bounded diagnostics, and status-not-replay instructions.
10. Owner-level wrong-binding/no-mutation, resource exhaustion, concurrency convergence, missing-dependency, unknown-output, and crash-cutpoint tests. No such end-to-end recovery acceptance is claimed here.

### Source seams confirmed during this checkpoint

- `durable.go:submitRecordOrTask` claims before catalog interpretation and stores the corrected catalog before projection/publication. It uses the original Reviewer head for `projectFromProposalView`.
- `discovery_proposal_view.go:projectFromProposalView` requires the original GroupDecision task and proposal sequence exactly one before Reviewer. A new Reviewer task is not a recovery identity.
- `durable_semantic_accounting.go:reserveSemantic` requires an accepted READY head. It must not be reused to retry a spent Reviewer.
- `durable.go:Result` currently always reserves against the semantic head before reading output. Recovery needs a distinct bounded accounting/readback branch, not an untimed acceptance fallback.
- `publication_v3.go:publishWithStream` computes accounting and manifest bytes during publication. A durable recovery plan must freeze equivalent bytes and accounting before effects.

These are implementation seams, not a claim that the requirements are incompatible or that a broader redesign is necessary.

## Verification evidence

Every Go invocation used:

```sh
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
```

Named GREEN commands:

```sh
go test ./internal/publication -run '^(TestRecoveryCompletion.*|TestReviewerOperationLock.*|TestTimedCompletionRejectsLateProof|TestTimedCompletionKilledWriter)$' -count=1 -v
go test ./internal/applicationinventory -run '^(TestPortableNarrative.*|TestRecord.*|TestDescriptionReviewTransition)$' -count=1 -v
go test -race ./internal/publication -run '^(TestReviewerOperationLock.*|TestRecoveryCompletion.*)$' -count=1 -v
go vet ./internal/publication ./internal/applicationinventory
git diff --check
```

Observed results:

- Publication named suite: PASS, 6.247 s, including historical timed acceptance after expiry and candidate-only/late-candidate refusal.
- Application named suite: PASS, 1.578 s. `TestRecordNativeCLI` explicitly SKIPPED because `LSP_RECORD_CLI` was not provided; no native integration acceptance is claimed.
- Focused publication race suite: PASS, 2.272 s, including separate-process lock exclusion and path/inode substitution refusals.
- Vet and diff check returned exit 0.

Behavioral RED witnesses, all restored before final GREEN:

- Refusing recovery-completion stub: exact-candidate resume and receipt timestamp tests failed.
- Ignore output verifier error: `P6 invalid recovery completion accepted output`.
- Remove operation flock: `P4 same run not excluded <nil>`.
- Restore old narrative control predicate: `P8 final Reviewer publication failed` after the retained spent-claim/corrected-object cutpoint was verified.

Additional diagnostic, not a behavioral RED claim: the first lock fixture used a macOS temporary-directory alias and was correctly refused. Only the generated fixture was canonicalized; the production alias guard was not weakened.

The first narrative test attempt used an existing optional external-fixture helper and SKIPPED. It was replaced with the wholly in-package authored-source fixture before the final runs. No external fixture was supplied.

Private local raw logs are retained at `/tmp/lsp-trace-review-recovery.2acHCz/` (directory 0700; files 0600). These logs are transient local test evidence, not a production recovery record. No commits, pushes, provider acquisition, retained-store commands, or actual recovery were performed.
