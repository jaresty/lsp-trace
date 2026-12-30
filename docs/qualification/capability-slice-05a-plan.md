# Slice05a — frozen mixed-edge recursive capture contract

Baseline: `76a85f9ec6b4f8bac0b43a71e95342fe8c9e53b0`, experiment/minimal-inventory. The owner explicitly approved this mixed-edge contract. It supersedes the planner's independent per-channel traversal and deferred depth/compatibility proposals. Parent owns acceptance, ledger, staging and commit/push. This document is not delivery evidence.

## One intent and carrier

One successor query plan requires explicit finite nonnegative `downDepth` and `upDepth`, existing exact source-bound queries and explicit optional exploration roots. No compatibility adapters, parallel old execution, implicit old-plan reinterpretation, or migration of retained evidence. Carrier versions change when their meaning changes; incompatible carriers reject clearly.

Each explicit seed starts independent down and up traversals. Down enables requested definitions and outgoing calls. Up enables requested references and incoming calls. At every admitted reached anchor, all requested available channels in that direction can supply the next hop. Traversal never switches direction. Every relationship step counts one hop; preparation and source loading count none. Depth zero retains an unexpanded seed frontier; depth one queries the seed and retains returned endpoints; depth two also queries first-hop anchors. Preparation is required only for calls when no exact call item is already available. D/R require neither symbols nor call support.

## Exact provenance and finite traversal

Use deterministic finite BFS, per-seed/direction visited depth entitlement, and capture-local exact operation reuse. Distinguish occurrence, position/endpoint, dispatched operation and traversal use. Reuse identity includes provider context, method/direction, exact authorized params (opaque item data, includeDeclaration), encoding and full pinned repository/commit/path/blob/digest/byte-length identity. Reused results contribute to every relevant use. Retain duplicate results/sites, selfloops, cycles, convergence paths, multiple seeds and shallower-depth entitlement.

D/R anchors are validated Location.range.start or LocationLink.targetSelectionRange.start. No invented enclosing symbol. Call-returned endpoints use exact original opaque item bytes and exact originating result locators, never fabricated preparation records. Calls remain caller-to-callee even when traversal moves upward; sites belong to the caller. References do not become calls. Opposite availability is never inferred.

## Admission and resources

Selected scope remains distinct from supporting sources. Without explicit exploration roots, expansion is selected-only. Reached support must be admitted within the same pinned repository/commit, respecting containment, exclusions, pruning and language policy. Exploration enumerates no new seeds. Retention, supply, query permission and causal observed location remain distinct. Foreign, ambiguous, malformed or unbound endpoints remain visible and unexpanded. Missing Git/blob/digest/length is unavailable, never empty. Preserve tracked-clean pre/post checks; changed HEAD/content refuses without refresh, fetch, configuration mutation or workspace fallback.

Preserve applicable existing resource limits, including caller-elected request budgets and transport/time limits; introduce no default dispatch cap. Current source inspection found that capture does not apply the legacy scheduler's node/path/evidence limits. Finite depth alone does not bound total response memory or branching. Report any remaining concrete gap rather than silently claiming a global resource bound or inventing policy.

## Replay and reading

Implement producer and replay together. Replay rederives traffic, exact origins, reuse, traversal uses, depth frontiers, failures/refusals and support admission; altered method/params/opaque item/origin/revision/digest-length or surplus records reject globally. Null, empty, unsupported, unqueried, failed, canceled and interrupted remain distinct. Preserve immutable terminal evidence and cleanup.

Integrate through existing capture inspection, source/symbol/relationship services and shared resumable reading/SplitRecords. Support source readability must not widen ordinary selected selectors. Preserve slice04 subject constraints, original observations, caller-owned site URIs, fresh replay/next reinspection, source-text/provenance/selection identity, cancellation without successful partial output and close-before-output. No standalone graph dump substitutes for this integration.

Retain ANALYZED_VERSION_UNVERIFIED, authority=0, accepted=false, completeness=UNKNOWN, absence=PROHIBITED and CaptureQualification. No complete-graph, semantic acceptance or analyzed-version claim.

## Qualification and scope

First controlled fixture: seed --definition--> B --outgoing--> C and seed --references--> R --incoming--> Q. Assert exact mixed-hop 0/1/2 boundaries, valid channel dispatch, independent directions and natural call orientation. Add cycles/selfloops, diamond/multiseeds exact reuse, asymmetric cross-file endpoint/sites, D/R-only capability controls, selected/support/foreign/excluded admission, replay tampering, outcome/cancellation/cleanup controls and actual recursive source reading after deleted workspace with missing Git/blob and fresh-process continuation.

Use isolated committed fixtures and fake providers. Retain representative RED/GREEN controls, not an exhaustive mutation/performance campaign. Run focused tests first, then affected provider/census/CLI and relevant reader/contracts under the supplied offline Go environment. Distinguish static/unit/public controlled/live proof. No live provider, network, install, worktree, source-writer delegation or history mutation.

Authorized writes are the assignment's provider/census/capture CLI owners, focused sibling tests and documentation. Legacy coordinator/adapter/grouping/programc/graphkernel/inventory/refactoring remain reference-only unless separately approved. Directed Leiden and Jaccard >= .5 with >= 2 neighbors remain unchanged. No slice10 bridge, 06/12 migration, 14 restart, or generic graph/controller/scheduler framework.

Deliver a unique `/private/tmp/lsp-capability-slice05a.XXXXXX` directory containing HANDOFF.md, PROCESS.md, exact command/failure/pass logs, changed-file fingerprints and built binary. Parent independently reviews and commits accepted bytes.

## Parent-authorized narrow repair clarification — after final3

This appended clarification records the post-final3 repair requirements, not retroactive qualification of final3. Preserve that candidate and its evidence; deliver the repair in a unique successor directory under the existing artifact root. Acceptance remains parent-owned.

Recursive producer admission and replay must use the existing capture scope-relative slash-prefix pruning semantics, including directory versus explicitly named file/root distinctions. Do not inherit legacy component-name false positives or bypass slash-delimited prunes; do not alter the legacy admission owner. Shared containment, exclusion, language and explicit-exploration checks remain in force, and the original invocation policy remains retained.

Relationship and symbol reading page verification must follow the actually resolved source correspondence: selected sources retain `VERIFIED_SELECTED_SOURCE_ONLY`; explicitly admitted support uses `VERIFIED_SUPPORT_SOURCE_ONLY`. Initial, Replay and Next pages retain this distinction, naturally bound by the existing metadata revision. Plain source selectors remain selected-only. No cursor compatibility is required for corrected metadata.

Establish actual controlled acquisition/replay and source-reading RED records before production repair. Include forbidden multi-component pruning, nearby and nested-component nonmatches, unchanged selected behavior, and both reading modes across replay/continuation with exact reconstruction and fresh-process controls. Then run focused GREEN, affected provider/census/CLI suites, relevant race checks and build/diff gates under the same offline environment. No ledger or history mutation.
