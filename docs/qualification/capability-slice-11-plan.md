# Slice 11 — native nonempty semantic grouping qualification

Frozen before implementation against clean `062e60ad70563ea40a9703b4e685d4cf99bd12d5`, branch `experiment/minimal-inventory`.

## Scope and ownership

Test-only writer: new `cmd/lsp-trace/inventory_capture_semantic_process_test.go`; a necessary small shared test-helper adjustment may add command snapshot hashes without changing slice07/09 assertions. No production changes, new commands, stores, live providers, network, installs, agents, parent ledger, staging, commits or pushes. Parent owns acceptance and publication. Existing fixture-local Git initialization is retained capture-fixture setup, not repository publication.

## Native contracts

- `inventory/grouping.go`: proposal members are current nonpending reviewed description candidate IDs, not evidence/community IDs. Review is independently fenced by actor/assignment and exact candidate/revision. Grouping delivery is unpaginated: consume the complete view, or stop with an explicit limit.
- `GroupingView.History` contains approved revisions only; latest rejected exact proposal and decision live in `Rejection`. Persisted submission history retains both. Do not claim rejected proposals are approved history.
- `group_index.go`: metadata rows are separate from full grouping delivery; no invented grouping pagination.
- Existing `TestAssignmentTargetedGroupingLifecycle`, `TestAssignmentTargetedGroupingHistory`, `TestInventoryTargetedGroupingCLI`, and slice07 own detailed assignment tamper/self-review/request replay guards. Existing targeted CLI uses empty groups. New process leaves close the nonempty capture-backed loop, not every existing guard again.
- Slice09 acceptance receipt `20261230215120-6126` owns correction/invalidation and immutable historical description bindings. Reuse its prefix and exact-description tuple oracles; do not repeat correction/invalidation matrix.

## Acceptance matrix

1. `TestCaptureInventorySemanticProcesses/approve`: capture-backed independently reviewed descriptions through ordinary executable, exact complete native packets, nonempty proposal with explicit unassigned contribution; reject evidence/community IDs and unknown candidate membership; review exact bytes and initial-approval tuples; approve; fresh-process exact current membership and history; duplicate/withheld-ack recovery, conflict refusal and completed claim recovery once.
2. `TestCaptureInventorySemanticProcesses/reject-repropose`: disjoint capture fixture; reject exact first proposal; inspect latest rejection and empty approved history; use current full Task (ID, Kind, Revision, Evidence) for new proposal; reject old proposal candidate/stale review identity; independently approve replacement; prove exact approved history, retained rejected proposal/decision, and immutable submissions.
3. Small oracle counterexamples for nonempty member/description bijection, explicit unassigned membership and exact proposal/history bindings. Existing correction tuple oracle is reused rather than replaced.

Prefer three reviewed records only if the existing capture fixture provides them without expanding resources. Otherwise retain the existing two-record fixture, one meaningful singleton group plus one explicitly unassigned reviewed contribution. No fabricated all-covered outcome. Each initial approval tuple records Evidence, Candidate, Revision and exact submitted bytes independently of group output.

Proposal JSON contains intentional whitespace. Candidate identity binds the native exact submission; hash and length are checked where exposed, and computed exact proposal digest/length are retained otherwise (Candidate itself has no digest/length fields). Readable Content is semantically compared; Description bytes remain exact.

Wrong candidate/member IDs, actor, assignment and stale revision refusals must name the native error domain and leave persisted bytes unchanged. Pending-membership coverage may remain with directly inspected existing owner guards when reaching it would duplicate slice09 correction/invalidation.

## Execution and evidence

Build unique `/private/tmp/lsp-slice11.XXXXXX/lsp-trace`, set `CAPTURE_INVENTORY_BINARY` to that exact executable, retain every ordinary CLI argv/stdout/stderr plus pre/post snapshot hashes and binary fingerprints. Snapshot access is control/oracle only, never worker input. Remove fixture workspace source before worker reading; no fallback.

Offline environment: unset GORACE GOOS GOARCH MINIMAL_LIVE_GOPLS; GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly.

Run disjoint named leaves with `-count=1 -timeout=5m`; preserve failures. If measured setup plus execution exceeds five minutes, split explicit retained-fixture preparation/execution phases, each bounded, rather than hiding increased timeouts. Avoid broad inventory suites. Run focused owner lifecycle/history/refusal tests, necessary oracle/race checks, compile, vet and diff checks. No changed concurrency path means no repository-wide race campaign.

## Qualification limits

Procedural independent actor eligibility is not semantic judgment or model independence. Selected fixture sources are read exactly; global evidence remains unread and completeness UNKNOWN. Structural communities are nominations, not semantic groups. This slice does not qualify all-revisions browsing, correction invalidation again, stakeholder acceptance, or live providers.

## Stop conditions

Stop and request exact parent authorization for a demonstrated production defect. Preserve failing logs and report missing observations honestly. Relinquish custody after source/command/fingerprint handoff; parent performs reviewer/reruns/acceptance/commit/push.
