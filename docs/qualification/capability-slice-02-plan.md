# Slice 02 — Git-backed capture and exact source ranges

Status: parent-frozen implementation contract, revision 3 (owner-approved reset: no configuration subsystem); not an implementation or qualification claim.
Baseline: `a9c43c5d28d0192fc002835a5bf9d17e8897b8c5` on `experiment/minimal-inventory`, accepted and pushed slice 01.
Engineering checkout: `/private/tmp/lsp-minimal-inventory`. Protected `/Users/schwa/dev/lsp-trace` and historical evidence remain untouched.

## Explicit boundary revision

The owner approved tracked-clean existing-checkout capture, committed Git source references instead of per-capture source copies, no configuration resolver or extra configuration storage. Slice 02 combines this capture/storage revision with the exact range reader. This is an explicit successor to frozen slice 01, not a retroactive change to its acceptance.

One repository per invocation initially. The workspace may be a subdirectory of that repository. Reject selected cross-repository/symlink/gitlink traversal explicitly; do not silently acquire dependency repositories. External workspace modules do not acquire implicit source authority. Multi-module projects within the repository and untracked go.work files must work. Existing linked worktrees may be used; never create one or switch revisions.

One implementation writer. Parent owns this plan, ledger, acceptance, staging, commits and pushes. No nested agents, new worktrees, install/download, real provider, managed MCP or manual hosted run. The owner separately authorized pushing each accepted commit; resulting existing CI may run normally. Local qualification remains offline and controlled.

## User-visible commands

Keep:

```text
lsp-trace census capture SCOPE DIRECTORY [--queries PLAN.json]
lsp-trace census inspect DIRECTORY
```

Add:

```text
lsp-trace census source DIRECTORY --path src/file.go --start 0:0 --end 3:0 --encoding utf-16
```

Require one exact selected workspace-relative canonical path, explicit start/end and encoding. Coordinates are zero-based, half-open, using `utf-8`, `utf-16` or `utf-32` as supported by `internal/sourceposition`. No clipping, guessed encoding, implicit whole-file default, symbols, graph, inventory task, cursor or resume. Empty ranges are valid when both coordinates are valid. Reject negative/overflow/malformed coordinates, mid-code-unit endpoints, inverted/out-of-document ranges and invalid UTF-8. Return JSON containing exact text (no normalization), requested range/encoding, resolved byte offsets, returned byte length, full source digest/length and repository/commit/path/blob identity, capture status and existing qualification labels.

## P1 — tracked-clean admission and publication checks

1. Bind the existing repository root/Git directory, object format and exact HEAD commit before provider startup. Reject unborn/missing HEAD, nonrepository or unsupported layout explicitly.
2. Reject staged and unstaged changes to tracked files repository-wide. Allow all untracked and ignored files to exist; no exception list. Do not include them in SOURCE merely because they exist.
3. Do not trust masking index flags to prove cleanliness: detect unsupported assume-unchanged/skip-worktree masking or independently verify the affected tracked content. Do not refresh or rewrite the index to obtain a clean observation.
4. Reobserve the same repository, HEAD and tracked cleanliness after owned transport cleanup and before terminal publication. Changed HEAD, dirty tracked files, changed repository identity or unavailable postcheck makes capture failed/canceled, never completed. A canceled context may yield unavailable postcheck; do not invent a passing observation.
5. Preserve observation records and precise failure dispositions. Before/after checks do not prove continuous isolation or what the provider analyzed.
6. No checkout/worktree creation, stash/reset/clean, automatic refs, GC changes, index writes, fetch, auto-maintenance or other repository mutation. Git operations must be context-cancelable and offline: sanitize inherited Git routing/override environment, disable optional locks/lazy fetch/replacement interpretation and external diff/textconv execution; explicitly handle unsupported unsafe repository configurations rather than silently invoking acquisition helpers. No shell interpolation of paths or object IDs.

## P2 — committed source custody and local resolution

Introduce a narrow capture-owned Git helper (presumed `internal/capturegit`) and versioned locator, not another general workflow engine. Enumerate the pinned commit tree and apply existing selected roots, pruning, language and include/exclude policy. Worktree enumeration is not source authority. Preserve path/file identity and source-before-DidOpen ordering. Regular committed files only; unsupported symlink/gitlink modes do not grant traversal. Explicitly selecting an unsupported mode must fail, not silently produce an empty selection.

Each selected source binds repository identity/locator, repository-relative path, commit OID, blob OID, mode, SHA-256 content digest AND byte length. Validate identifiers according to the recorded Git object format, not an assumed fixed SHA-1 length. Reject duplicate/conflicting repositories, paths or source identities. Separate local locator from immutable content identity.

Read Git blobs transiently for digest/length, query-position validation and DidOpen. Do not publish committed source into the sourceobject store merely to retain it. The existing store still retains invocation/state/original protocol objects; no extra configuration-file storage is introduced. Do not duplicate source snippets or clone/copy the object database.

The range resolver freshly checks commit type, committed path-to-blob/mode correspondence, blob type and exact bytes/digest/length. Do not trust a rehashed self-consistent locator that contradicts its commit tree. Missing repository/commit/tree/blob, wrong object type, changed locator binding, unavailable Git and cancellation are explicit failures. No working-tree source, network, provider or recapture fallback; disable replacement objects and lazy fetching. A dirty/deleted/changed worktree after capture need not prevent reading when the recorded Git objects remain available. Reader access is read-only and source-selected; unrelated source objects are not dependencies.

Object retention/GC belongs to the repository owner. A capture does not pin Git objects with hidden refs or guarantee their continued existence. Document that local objects must remain available. Local repository relocation/export support must not silently guess substitutes. Self-contained export (required blobs once) is explicitly future work, not implemented here.

## P3 — language-agnostic core; no configuration subsystem

The owner-approved reset supersedes BOTH revision 1's Go-specific resolver and revision 2's explicit-input replacement. Do not add a configuration resolver, `--analysis-input` flag, configuration-file storage, environment recorder, language adapter registry or reproducibility subsystem. Remove slice02-only configuration code/tests/docs while preserving independent Git/range work and historical reports. Keep existing provider identity and initialization evidence already available; do not expand their scope.

The Git/capture/range core must not discover or parse language configuration, invoke language tooling for configuration, or vary source custody by language. Existing configurable language selection and LSP language IDs remain supported. Go is the implementation/test language, not a requirement on captured repositories; non-Go fixtures must exercise the same capture/read path.

Untracked/ignored workspace configuration is allowed to exist without being interpreted or copied as configuration evidence. Files, environment, dependencies, caches and provider behavior may influence analysis; retain `ANALYZED_VERSION_UNVERIFIED`. Committed files selected as source follow the ordinary source policy regardless of filename.

This slice promises exact retained-source identity and observable LSP evidence, not reproducibility or complete explanation of the analysis. Configuration handling is deferred until a concrete separate need justifies it.

## P4 — lifecycle, failed evidence and preserved semantics

Keep one owned child LSP lifetime per invocation, many selected files/queries, shutdown/stop/reap before final publication. Existing optional-method and nonrecursive authority behavior remains. Retain original initialization/params/results, exact-key authority, opaque extensions, strict decoding, typed execution/final causes, cancellation and immutable manifest semantics.

Parent correction to the planner: a failed or unavailable postcheck must not discard collected LSP observations. Retain a valid failed/canceled diagnostic carrier when publication is possible, with explicit Git admission/postcheck state. `inspect` remains read-only and can explain the failure without reading Git source. It must not present the result as successful or source-admitted. The source reader refuses failed/unavailable Git admission or postcheck. Provider/method failure alone does not prevent source reading when Git admission/postcheck and the selected source identity are valid. Interrupted acquiring state has no implicit completion or retry.

Pre-admission failure prevents provider startup. Source/blob retention failure is not method unavailability. Global original-object integrity and publication errors remain fatal. Keep `ANALYZED_VERSION_UNVERIFIED`, `authority=0`, `accepted=false`, `completeness=UNKNOWN`, `absence=PROHIBITED`; source verification never implies semantic/grouping readiness.

## P5 — independent exact range reader

Freshly inspect global capture/original references, confirm Git admission/postcheck and select exactly one retained source. Resolve/verify its committed blob under P2; validate whole-body UTF-8 before coordinate projection; reuse `internal/sourceposition.Offsets`. Do not reuse `sourceprojection.Project`'s graph/citation prerequisites or inventory task scaffolding. No LSP launch/configuration or current workspace-source dependency for reads. Return exact range and explicit identity/extent. Empty capability sets and failed initialization can still leave readable source under P4.

## P6 — explicit experimental version cut

Bump provider and census experimental capture schemas together to v2 and explicitly reject v1 on new capture/inspect/source paths with a recognizable unsupported-version disposition. No automatic upgrade, alternate decoder or old source-object fallback. Preserve legacy noncapture census/inventory/structure/refactoring validators and publication owners. Adapt new capture fixtures to local committed repositories without weakening their governing semantic assertions. Do not reinterpret historical v1 evidence as v2 qualification.

## P7 — witnesses, verification and ownership

New or changed predicates require compiling behavioral RED and final-byte GREEN. Maintain an assertion-to-property map with exact named test/receipt references. Reuse older RED only when predicate, fixture and applicability are genuinely unchanged; changed Git fixtures need explicit applicability review. No wholesale remutation of all slice01 assertions. Source/process prohibitions require accurate source/process evidence, not fabricated runtime assertions. Never count compile errors, panics or skipped successors as predicate RED.

Controlled witnesses include:

- staged/unstaged edit, deletion, HEAD movement, masking flags, clean controls, untracked and ignored .go/go.work/cache controls;
- selection from commit tree, untracked exclusion, nested module support, outside-repository/mode refusal, source publication-count absence;
- source/commit/tree/blob/type/digest-only/length-only corruption and missing-object refusal despite matching workspace content;
- no replacement/lazy-fetch/workspace/provider fallback or Git writes; cancellation;
- fake-provider tracked edit/HEAD change during acquisition, postcheck after cleanup, failed retained diagnostics and source-read refusal;
- no slice02 configuration subsystem or analysis-input flag; untracked/ignored configuration remains allowed and is neither parsed nor copied as extra evidence; no special treatment for Go-named files;
- committed non-Go source (for example TypeScript or Python) exercises the same Git/range path as Go fixtures; no dependency on Go tooling to capture/read those files;
- exact UTF-8/16/32, emoji, CRLF, empty range, invalid UTF-8, inverted/out-of-bounds ranges and selected-scope refusal;
- source reading with no symbols/zero capabilities/failed initialization, workspace-source removal, and explicit v1 rejection;
- original object corruption, exclusive destination and legacy consumer regressions.

Named tests first; then affected Go packages/direct consumers, focused race, vet, Python native/e2e contracts, formatting and diff checks; finally native offline. Add native selection roots/packages without removing existing coverage. Use the ledger's offline environment, Go `-timeout 5m` and adequate outer timeout (~650 seconds). No real gopls, install/download or live/hosted qualification run by the writer. Parent independently verifies exact final bytes, accepts, commits and pushes.

Writer-owned files: new `internal/capturegit/*.go`; capture-owned `internal/acquisition/provider/capture*.go`, `census/capture*.go`, `cmd/lsp-trace/census_capture*.go` plus source-command files/tests; minimal CLI dispatch/help edits; native selector/tests and `NATIVE-QUALIFICATION.md`, `docs/retained-owners.md`. New source-reader user documentation is allowed. Parent-owned ledger, this plan and slice01/seam plans are not writer targets. Shared validators, unrelated discovery, legacy source APIs, dependencies and transport owners are unchanged unless a demonstrated necessary seam is returned for parent review first.

## Plan acceptance and assumptions

Planning agent `c9284f87-79ef-490` inspected source read-only. Parent directly checked capture lifecycle, publication/inspection, sourceposition and launch environment seams. Source inspection is not execution qualification. Parent partially adopts the plan: preserve failed evidence rather than removing its reference. Revision 3 follows the owner's accepted reset and removes configuration handling entirely. Revision 1's Go resolver and revision 2's explicit-input alternative are both superseded; neither is part of final acceptance.

The specification domain is delivery contracts; its acceptance condition is P1 AND P2 AND P3 AND P4 AND P5 AND P6 AND P7. These correspond to the owner's tracked-clean, commit-source, language-agnostic/no-config-subsystem, custody, exact-reading, compatibility-cut and qualification requirements. Removing respectively the final clean check, no-workspace-fallback rule, no-config-subsystem boundary, failed-evidence preservation, exact range validation, version rejection or precommit qualification violates one independently named contract obligation. This specification fit is not proof of implementation correctness.

Presumed: `internal/capturegit` placement and `census source` spelling. Revised if: a collision or narrower existing generic owner is established. P3 now requires a language-agnostic core without added configuration handling. Earlier configuration-specific tests are historical evidence only, not qualification of revision 3. Parent decisions above are frozen; the writer must report a conflict rather than silently weakening them. Deferred: export, multi-repository source expansion, persistent daemon, recursion, acquisition restart, paging/resume and semantic consumers. These remain later work, not blockers to the declared slice.
