# lsp-trace

[Program C qualification policy](qualification/program-c/ACTIVE-POLICY.md): candidate process-tree RSS is not an acceptance, CI, or release requirement. The frozen Gonum modules and their recorded commands are historical evidence, not run instructions.

## Start a common inventory

```sh
lsp-trace census SCOPE DIRECTORY
lsp-trace inventory read DIRECTORY
```

Use the [canonical directory workflow](docs/inventory-directory-cli.md) for shared
TOML configuration, actual tasks/content and offline continuation/recovery.
`default_profile` selects the configured provider; explicit runtime overrides win.
Census requires acquisition authorization and creates only `inventory.json` in a
new directory, using the existing source acquisition and common reference owners. One absolute `artifact_store` in normal user
TOML selects an existing ordinary store shared by trace, saved inspect/render and
inventory continuation. Workspace store overrides, hidden defaults and normal CLI
store selectors are rejected. Moving an inventory alone does not move its evidence.
With `default_profile` configured, use `trace --at main.go:12:8` (cwd workspace),
then `inspect saved.json --json` or `render saved.json --format tree` offline.
Exact reading, independent review and correction remain required; preparation does
not produce accepted feature truth.

Bare `census FOLDER` inventory creation is retired. Metadata-only scope jobs
(`--scope-job-candidate`, `--scope-job-budget`, and `census job-status`) are
discontinued, not redirected or equivalently replaced. Public source-start,
retained-start, snapshot-file operands and manual artifact-root selection are also
removed. Source-owner directory preparation and distinct provider-free enumeration
remain available. All `census durable` operations are discontinued, including
pinned retained startup and existing-store observation, continuation, reading,
submission, review and recovery. `LSP_TRACE_CENSUS_STORE` no longer activates a
legacy Describe fallback. Existing stores are not deleted, opened or migrated;
common inventory is not an equivalent replacement for these retired contracts.
The compiled private-source/private-host CLI orchestration was already removed.
STEP2 removes the authorized legacy internal owner implementations and their
exclusive fixtures, following the earlier CLI retirement. Ordinary acquisition
diagnostics, provider probes, enumeration flags, OS primitives, shared parsing
and publication contracts remain, as do common directory lifecycle, review,
grouping and browse. Internal acquisition/import APIs are not alternate public starts. The separate default-off ADR0011
[private-final synthetic experiment is discontinued](docs/qualification/adr0011-private-synthetic-final-retirement.md),
not repinned or promoted to production; historical source-pin manifests and reviews
remain unchanged. See the
[retirement boundary and remaining gaps](docs/inventory-skill-reconciliation.md).

## Other common tasks

```sh
# Trace callers or request transient context at a one-based source position.
lsp-trace trace --workspace . --server gopls --at main.go:12:8 --format tree
lsp-trace context --machine --workspace . --server gopls --at main.go:12:8

# Read a retained graph; replace LEFT and RIGHT with its seed labels.
lsp-trace inspect graph.json --all-seeds --json > inspection.json
lsp-trace render graph.json --format tree
lsp-trace filter inspection.json --compare-seeds LEFT --compare-seeds RIGHT
```

Run `lsp-trace advanced` for specialist syntax and `lsp-trace legacy` for
compatibility guidance. Both are help listings, not command prefixes.

## Offline bounded retained analysis

Use `lsp-trace bounded-retained-analysis --operation PROJECT|PATH|COMPONENTS` on
validated retained CALLS exports for directed unit-group projection, shortest paths,
and explicit weak/strong components. The separate versioned contract preserves
unverified, incomplete historical scope; it does not admit normative Program B.
See [syntax, authority, bounds and validation](docs/bounded-retained-analysis.md).

Use `lsp-trace bounded-retained-metrics retained.json` for group degrees,
neighbor cardinalities, degree histograms and exact directed density. This is a
separate historical, incomplete-scope family, not source completeness or ranking.
See [metrics formulas, CLI/MCP routes and validation](docs/bounded-retained-metrics.md).

The additive [bounded retained analytics v2](docs/bounded-retained-analytics-v2.md)
surface exposes local synthetic analysis, metrics, and ranking through explicit v2
CLI and MCP routes. It is source-ready and unshipped, not permission or production
authority, and does not admit Program B.

## Build and test

```sh
go test ./...
go vet ./...
go build ./...
```

## Usage

For a deterministic offline summary of this binary's registered surface, run:

```sh
lsp-trace info
```

The JSON result reports bounded binary version/build revision, registered schema
family/version aliases, the default MCP tool-advertisement profile and its
advertised/dispatchable counts, and the inline byte limit. It does not inspect or
report bootstrap configuration, paths, environment, sessions, providers, or host
authority. A source build may report `"build_revision":"UNKNOWN"` when neither
release injection nor Go build metadata supplies a revision.

```sh
go run ./cmd/lsp-trace incoming \
  --workspace /path/to/workspace \
  --server typescript-language-server \
  --server-arg --stdio \
  --at src/example.ts:12:8 \
  --pretty
```

Line and column values are one-based. Graph JSON is written to stdout (or `--output`), while diagnostics are written to stderr. Exit code `0` means complete traversal, `2` means a structured but incomplete traversal, `1` means invocation or unrecoverable server failure, and `130` means interruption.

### Exact-target trace presentation

Use `trace` for one exact managed symbol or repeated exact positions:

```text
lsp-trace trace --workspace PATH \
  (--server COMMAND | --profile NAME [--config PATH]) \
  (--file PATH --symbol NAME | --at PATH:LINE:COLUMN...) \
  [--format json|tree]
```

The default `json` format, including a bare invocation with no `--format`, writes the canonical Graph Provenance V5 bytes exactly as before. `--format tree` renders a deterministic presentation-only view from those already-acquired V5 bytes; it does not reread source, inspect Git or `PATH`, issue extra LSP requests, or change retained evidence. The tree preserves `PARTIAL`, bounded-zero, `UNKNOWN`, diagnostics, and other completeness limits and is not authoritative evidence. Tree output is written only after acquisition and renderer admission succeed. `--format tree` conflicts with the JSON-only `--pretty` and `--output` controls. Unknown, missing, or repeated format values are invocation errors before server start. Values passed through `--server-arg`, including `--format`, remain server arguments.

### Accountable source-symbol census

Use `census` for accountable source-symbol enumeration and batched acquisition; use `trace` for one exact symbol or repeated exact positions. The executable syntax is:

```text
lsp-trace census SCOPE DIRECTORY \
  [--profile NAME | --server COMMAND] [--config PATH] \
  [--source PATH...] [--include PATTERN...] [--exclude PATTERN...] \
  [--prune-dir DIR...] [--server-arg VALUE...] [--down-depth N] [--up-depth N]
```

Provider-free preflight syntax is `lsp-trace census --workspace PATH [--source PATH...] [--include PATTERN...] [--exclude PATTERN...] [--prune-dir DIR...] --enumeration-preflight --machine`.

The default source is `.`, `down-depth` is `1`, and `up-depth` is `0`. Sources are workspace-relative. Use repeatable `--prune-dir DIR` to reject canonical workspace-relative directory subtrees before admission and enumeration-work charging. Use `--enumeration-preflight` for provider-free, runtime-free bounded enumeration; it cannot be combined with server, profile, publication, or resume controls. See [Census enumeration preflight and pruning semantics](docs/census-enumeration-preflight.md).

Includes select candidates and exclusions win. The existing source owner sends the
whole selected scope through provider.Acquire and AcquireMixedScopeWithBoundary.
Internal resolution groups use the same coordinator and preserve cross-group
relations, frontiers, facets and occurrence weights. Canonical census accepts no
node, batch-target, total-time or request-time quota controls. Caller cancellation
and real failures remain; this is not product-wide trace/runtime quota removal.
The common reference owner saves state before acquisition and records its terminal
status after cleanup under the same writer admission.
The result is the actual common View: Run, Status, Index/Next/Page, Coverage and
directory locators, not a capture-set receipt or completed inventory.

Provider result-payload/reference evidence is not relabeled as native wire frames.
Exact source and session/context bindings remain, with CENSUS_FRONTIERS_V1 /
CENSUS_EVIDENCE_V1 rather than TRACE independent-root/request-scope semantics.
The census evidence ceiling is authority `0` and source-graph completeness `UNKNOWN`.
These are evidence qualifications, not additional serialized fields in the common View.
Structural nominations are provisional, not source authentication or accepted
feature identity. Failures retain their directory and common state; inspect it
offline. There is no preparation.json/import step. Do not overwrite, erase another
guard or automatically reacquire after uncertain output.

Legacy `slice` and `incoming` remain visible and callable; removal is `UNSCHEDULED`. `context` is AVAILABLE for bounded transient live structural analysis; it remains authority-zero, non-retained, non-replayable, non-publishable, and source-graph completeness remains `UNKNOWN`.

### Git churn sidecar

`context-churn` augments one exact Structural Context V2 artifact with file-level Git churn over an explicit revision range:

```sh
lsp-trace context-churn --input context-v2.json --workspace /absolute/repository/root --from BASE --to HEAD --machine
```

The command resolves both revisions to exact commit identities, disables rename inference, and reports commit counts, added/deleted lines, binary changes, and the most recent changing revision for every admitted graph node. The join is explicitly `FILE_PATH_ONLY`: symbols sharing a file receive the same file metric. The result binds the exact input bytes by SHA-256, accounts every node including zero-churn nodes, keeps `authority=0` and `source_graph_complete=UNKNOWN`, and never adds, removes, or reinterprets graph nodes or server-reported `CALLS`. Churn nominates navigation hotspots; it does not prove defects, ownership, semantic instability, or repository completeness.

`context-churn-symbols` is the opt-in V3 symbol-range refinement. It materializes both exact revisions in disposable detached worktrees, starts one caller-selected language server per revision, requests standard LSP document symbols for the artifact's deduplicated paths, and attributes each zero-context changed line to the unique narrowest enclosing server-returned range:

```sh
lsp-trace context-churn-symbols --input context-v2.json --workspace /absolute/repository/root --from BASE --to HEAD --server /absolute/path/to/gopls --server-arg serve --language-id go --machine
```

Its schema is `lsp-trace.vcs-symbol-churn-sidecar.v3` (`lsp-trace schema get --family vcs-symbol-churn-sidecar --version v3`); immutable V2 bytes remain registered at version `v2`. V3 keeps historical and current symbol metrics in separate containers. Each exact symbol record reports distinct attributed changed lines, the number of source lines intersected by its zero-based end-exclusive LSP range, and integer churn density in basis points. Density answers how concentrated changed lines are within that one symbol range. It is not a normalized probability, cross-symbol rank, PageRank/HITS/coupling/Leiden input, or evidence of rename, extraction, split, merge, or any other cross-revision identity.

MCP operation 39, `lsp_trace_v1_context_symbol_churn`, exposes the same builder using a host-configured language-server profile; `profile` may name either the bootstrap alias (for example `project`) or its configured server profile (for example `gopls`), and unavailable-profile errors list only those non-sensitive configured names in sorted order. Callers cannot provide executable paths, arguments, environments, working directories, publication selectors, or retained inputs. Current V3-artifact successes emit `envelope-context-symbol-churn-result.v4` for operation 39 and `envelope-context-symbol-churn-capture-result.v3` for operation 40; all predecessor envelope schemas remain registered. The deterministic `summary` includes line accounting, integer attribution basis points, aggregate `COMPLETE`/`EMPTY`/`FAILED` file outcomes, and independent historical/current metric presentations of at most ten exact rows while retaining the complete canonical result. Metric presentation rows are ordered by changed-line count, density, path, exact range, name, and kind solely to support bounded navigation; this ordering is not a graph score, risk score, probability, or identity claim and cannot establish risk, importance, identity, continuity, defects, ownership, runtime behavior, source completeness, or `CALLS`. A successful result with `line_count: 0` means none of the admitted paths changed in the requested interval; it is distinct from Git, worktree, or LSP acquisition failure. Every changed-line observation remains `ATTRIBUTED`, `AMBIGUOUS`, or `UNMATCHED`; ambiguous and unmatched lines remain visible and outside symbol counts. Every requested file has a `COMPLETE`, `EMPTY`, or `FAILED` acquisition row on each revision. The result retains `authority=0`, `source_graph_complete=UNKNOWN`, and `cross_revision_identity=NOT_EVALUATED`. Names, ranges, and density do not establish symbol continuity, ownership, defects, features, runtime behavior, graph authority, or `CALLS`; density cannot manufacture a call relation. V1, V2, and MCP operation 38 remain unchanged.

MCP operation 40, `lsp_trace_v1_context_symbol_churn_capture`, is the preferred lossless Structural Context→symbol-churn path. It first acquires bounded CALLS-only Structural Context V2 from an exact host-managed session generation, then passes those exact internally serialized bytes to the operation-39 host-profile symbol-churn builder and returns the same V3 result. Its input exposes the structural locator and bounded limits/timeouts plus revisions, profile, and language ID; callers cannot submit structural JSON, workspace paths, commands, arguments, or environments. Structural acquisition, workspace resolution, profile selection, historical symbol acquisition, and delivery validation fail through the existing closed phase-specific states. Direct and canonical-gateway routes preserve the same delegated typed diagnosis. Client schema rejection occurs before dispatch; session/target/profile checks are preflight; call-hierarchy work is traversal; historical acquisition is symbol-churn acquisition; result validation is delivery check; envelope validation is the final transport guard. Operations 36 and 38 remain unchanged; operation 39 retains its input and typed failures while advancing only through the declared V3 success boundary.

Manual two-call composition through operation 39 requires the **exact native Structural Context V2 artifact serialized as JSON text**. A host presentation wrapper such as `{"preservedFields":...,"summary":...}`, an MCP `content` wrapper, or any extracted/repaired summary is not a native artifact and is rejected. Obtain the raw/full native operation result from the host, or use operation 40 so the server performs the in-process byte-preserving handoff. The `input` member is a string, not an object. Generic serialization example: if `nativeArtifact` is the complete native JSON object, construct arguments with `{"input": JSON.stringify(nativeArtifact), ...}`; on a shell, serialize the complete artifact once with a JSON encoder rather than hand-escaping selected fields. The operation-39/40 acquisition path currently deduplicates and sorts only paths present on Structural Context graph nodes; it performs no package-level path expansion. Thus every historical source acquisition currently has endpoint origin. If a future provider adds package-level acquisition, those bytes are extra acquisition evidence, not irrelevant source, and must be explicitly qualified while preserving `PARTIAL` and `source_graph_complete=UNKNOWN`.

The existing content-addressed ingress can verify an immutable reference carrying schema ID, digest, byte length, and generation, but Structural Context currently publishes no such reference and is explicitly transient/non-publication-eligible. An additive cross-call handoff therefore requires a separately registered producer/result contract that stores the exact native V2 bytes in the existing artifact store and returns that path-free reference; operation 39's closed `input` schema must not be broadened and existing schema identities must not change.

MCP operation `lsp_trace_v1_context_churn` accepts the exact Structural Context V2 JSON bytes as the `input` string together with `workspace`, `from_revision`, `to_revision`, and optional `timeout_ms`. It is available in default/full discovery, hidden-but-dispatchable in compact discovery, and reachable through `lsp_trace_v1_execute`. MCP input cannot select publication, custody, providers, environment, commands, retained inputs, hydration, or output selectors.

### Coordinate conventions

CLI `--at PATH:LINE:COLUMN` positions are one-based. MCP `line` and `character` inputs, LSP requests and responses, and retained graph ranges are zero-based. Columns and LSP characters count code units in the managed session's negotiated position encoding: `utf-8` counts bytes, `utf-16` counts UTF-16 code units, and `utf-32` counts Unicode code points. They are not visual columns; tabs, combining characters, and wide glyphs do not each imply one unit.

The language server owns this encoding through its initialize response's `capabilities.positionEncoding`. If it omits that capability, LSP's `utf-16` default applies. The managed session records the resulting encoding and uses it for every caller position and server-returned range in that generation; MCP callers cannot override it. The CLI converts its one-based line and column to the corresponding zero-based LSP position without changing the negotiated code-unit meaning.

## Bounded call-graph slices

Use `slice` to enumerate document symbols, prepare every server-accepted callable, walk outgoing calls to an exact depth, and reuse the incoming traversal from the deterministic union of that frontier plus server-reported outgoing leaves reached before it:

```sh
lsp-trace slice \
  --workspace /path/to/workspace \
  --server language-server \
  --from-file src/example.ts \
  --down-depth 2 \
  --up-depth 8
```

Choose exactly one starting mode. Legacy `--from-file PATH` is an all-symbol census. As a precursor to the intent-oriented interface proposed by [ADR 0004](docs/adr/0004-intent-oriented-cli-and-mcp.md), the existing Production V5 slice path accepts repeatable `--from-file PATH` file or directory scopes plus repeatable `--include PATTERN` and `--exclude PATTERN`. This is a workspace-relative gitignore-style **glob subset**, not a `.gitignore` parser: it supports `*`, `?`, character classes, path segments, `**`, an optional leading `/` workspace anchor, and a trailing `/` directory form. Empty or malformed patterns and leading `!` negation are rejected before source enumeration or server start; no includes means all enumerated regular files, and exclusions always take precedence. Every returned document symbol is a candidate regardless of language or symbol kind, and a candidate is callable only when its exact `selectionRange.start` `textDocument/prepareCallHierarchy` request succeeds with a non-empty result. The canonical path order, prepared-seed order/IDs, 64-seed fail-closed limit, server-only CALLS evidence, and retained canonical `lsp-trace.seeds.v2` custody remain unchanged. Production discovery writes bounded path/name-free exact operational counts to stderr for enumerated/selected/excluded/unsupported/document-supply-failed/document-symbol-failed/processed/incomplete file dispositions and enumerated/selected/excluded/unsupported/preparation-failed/prepared/incomplete symbol dispositions. The denominators reconcile exactly; file-local failures do not suppress later safe census work, and any incomplete census fails closed after accounting. These counts do not claim endpoint or source completeness. Symbols in files excluded before LSP requests are not enumerated, so `symbols_excluded` is exactly zero. Managed `--at PATH:LINE:COLUMN` and managed `--from-file PATH --symbol NAME` are exact target selectors. Outside managed mode, repeatable `--at PATH:LINE:COLUMN` values receive automatic `seed-1`, `seed-2`, … labels, and `--seed-file FILE` uses the existing labeled seed JSON format. ADR 0004's `trace` and `discover` commands remain proposed and are not implemented by this legacy-path policy.

`--down-depth` and `--up-depth` count call edges. Zero means no traversal in that direction. Slice output is v3-only and includes `slice.start_mode` plus metadata whose layers, frontier, outgoing terminals, upward starts, and outgoing relations reference the native graph's canonical node and relation IDs. `frontier_node_ids` is only the exact-depth layer. `outgoing_terminal_node_ids` contains successful empty `outgoingCalls` responses reached before that layer. `upward_start_node_ids` is their native-ID-sorted union. Each upward start is depth zero for its own incoming walk, so `--up-depth` is measured independently from every node in that union; it is not measured from the original seed or from every outgoing-discovered node. Null, failed, timed-out, canceled, or node-budget-truncated outgoing expansion is not a server-reported leaf. Hitting the node budget while an outgoing expansion remains unresolved is a conservative hard boundary: it makes traversal incomplete even if the request that was not completed might have returned no calls. Retained advisory range or normalization warnings may coexist with `traversal_complete: true`; that flag means the requested walks completed within their declared bounds, not that warnings are absent or that the graph proves runtime execution, complete feature coverage, source truth, or unreported dynamic, reflective, generated, configuration, template, or framework relationships.

## Inspect retained seeds

Inspect an existing v3 `artifact.json` or publication selector without constructing a replacement graph. Choose exactly one mode:

```sh
lsp-trace inspect SELECTOR_OR_ARTIFACT --seed LABEL --json
lsp-trace inspect SELECTOR_OR_ARTIFACT --all-seeds --json
```

Single-seed output is a `SEED_INSPECTION`; aggregate output is `ALL_SEEDS`. Both identify `lsp-trace.inspect.v1` and authority `NON_AUTHORITATIVE_DERIVED_VIEW`. The aggregate preserves stored invocation-seed order and failures, copies admitted native records once, and emits normalized per-seed reference collections plus mechanical accounting.

Selector inspection verifies complete-generation exact-byte custody before structural and semantic artifact validation. Direct artifacts receive structural and semantic validation, but their computed exact-byte digest makes no custody claim. Unknown labels, missing or duplicate same-label aggregate results, and invalid inputs fail without inspection JSON.

Inspection is deterministic and read-only. Global boundaries and diagnostics remain global; reached-node diagnostic indexes are correlations rather than per-seed custody or causation. Record and reference counts do not establish feature coverage, evidence sufficiency, runtime execution, domain meaning, or acceptance. Standalone `verify` remains an explicit selector custody audit.

### Verify an exact retained passage

`lsp-trace verify passage` applies the offline retained-passage verification core to one exact node range and expected passage digest. It emits `lsp-trace.passage-verification.v1` JSON and validates that JSON against the committed output schema before writing it. The result keeps artifact admission/digest, selector custody, inspection, seed, membership, node, URI, range, source receipt/digest, passage bytes/digest, and body completeness separate; `body_completeness` is always `NOT_EVALUATED`. It does not acquire source, start an LSP server, read Git, use the network, reacquire missing bytes, authenticate evidence, publish output, or establish feature, runtime, domain, acceptance, or source-authority claims.

A direct artifact must be a nonsymlink regular file no larger than 192 MiB and establishes no selector custody. Large immutable ingress reuses the hydration CLI's exactly-one-mode contract: a verified publication selector (`--publication-root`), a canonical sha256 content ID (`--artifact-store`), or an explicitly enabled root-confined private selector (`--private-root --enable-private-paths`), each with exact schema, digest, generation, and byte-length bindings. Only verified publication-selector ingress can produce `selector_custody: VERIFIED`; content-addressed and private-root ingress retain their narrower custody evidence without upgrading that check.

```sh
lsp-trace verify passage \
  --artifact-digest sha256:HEX --inspection-id ID --seed LABEL --node ID --uri URI \
  --range-mode EXACT --position-encoding utf-16 \
  --start-line 0 --start-character 0 --end-line 0 --end-character 4 \
  --passage-digest sha256:HEX artifact.json
```

Graph v3 can verify attribution but reports `SOURCE_BYTES_UNAVAILABLE`. Graph Provenance V5 and validated `lsp-trace.graph-v5-source-snapshot.v1` carriers can verify retained passage bytes when their existing source receipts and bindings admit them.

## Compare retained seed evidence

After producing an `ALL_SEEDS` inspection document, compare exactly two stored seed labels without starting a language server or changing the input:

```sh
lsp-trace filter evidence-inspection.json --compare-seeds LEFT_LABEL --compare-seeds RIGHT_LABEL --json
```

The input must be a path to a structurally and semantically valid `lsp-trace.inspect.v1` `ALL_SEEDS` document. Exactly two distinct, known `--compare-seeds` values are required. The output is a `lsp-trace.filter.v1` `SEED_EVIDENCE_COMPARISON` containing typed references partitioned into `shared`, `left_only`, and `right_only`, plus selected-seed state, global completeness boundaries, and mechanical accounting. It does not copy native records; join references back to the admitted inspection input.

Comparison is deterministic, read-only, and limited to explicit per-seed references. Shared references do not prove shared purpose, and exclusive references do not prove distinct purpose. Failed or successful-empty seeds remain valid operands, so an empty partition is not a feature or workflow conclusion. The projection does not recover selector custody, authenticate its producer or source, establish runtime behavior, rank evidence, measure coverage, or decide identity, merge, split, confidence, or acceptance. See [ADR 0002](docs/adr/0002-deterministic-seed-evidence-filtering.md) for the versioned contract and deferred operations.

## MCP offline evidence server

`lsp-trace-mcp` is a local-development-only stdio MCP server. Configure an MCP client to start the executable directly; it accepts MCP JSON-RPC on stdin and writes MCP JSON-RPC to stdout. Its current product surface has exactly 41 canonical tools. The authoritative sorted list is: `lsp_session_v1_derive_workspace`, `lsp_session_v1_list`, `lsp_session_v1_restart`, `lsp_session_v1_status`, `lsp_session_v1_stop`, `lsp_trace_v1_bounded_retained_analysis`, `lsp_trace_v1_bounded_retained_metrics`, `lsp_trace_v1_bounded_retained_ranking`, `lsp_trace_v1_capabilities`, `lsp_trace_v1_census`, `lsp_trace_v1_context_churn`, `lsp_trace_v1_context_symbol_churn`, `lsp_trace_v1_context_symbol_churn_capture`, `lsp_trace_v1_custody_execute`, `lsp_trace_v1_execute`, `lsp_trace_v1_export_retained_calls`, `lsp_trace_v1_filter`, `lsp_trace_v1_incoming`, `lsp_trace_v1_inspect`, `lsp_trace_v1_inspect_hydrated`, `lsp_trace_v1_program_c_compose`, `lsp_trace_v1_program_c_instability`, `lsp_trace_v1_program_c_leiden`, `lsp_trace_v1_schema_get`, `lsp_trace_v1_slice`, `lsp_trace_v1_structural_context`, `lsp_trace_v1_structural_delta`, `lsp_trace_v1_trace`, `lsp_trace_v1_validate`, `lsp_trace_v1_verify`, `lsp_trace_v2_bounded_retained_analysis`, `lsp_trace_v2_bounded_retained_metrics`, `lsp_trace_v2_bounded_retained_ranking`, `lsp_trace_v2_export_retained_calls`, `lsp_trace_v2_incoming`, `lsp_trace_v2_slice`, `lsp_trace_v2_structural_context`, `lsp_trace_v2_verify`, `lsp_trace_v2_verify_retained_calls`, `lsp_trace_v3_incoming`, and `lsp_trace_v3_slice`. Launch it without filesystem publication, or pin selector publication beneath one private root:

> **WARNING:** Local LSP child processes run with the developer's permissions, are not sandboxed, may access local files and network, and must be trusted. Run only developer-configured commands you trust.

```sh
lsp-trace-mcp
lsp-trace-mcp --publication-root /absolute/private/root
lsp-trace-mcp --bootstrap-config /absolute/path/bootstrap.json --bootstrap-timeout 15m
lsp-trace-mcp --print-bootstrap-example
lsp-trace-mcp --version
```

Traversal requires a READY session. The host—not the MCP caller—provisions trusted sessions before stdio serving with a strict bootstrap file; MCP callers cannot select executable commands. The config path, executable path, workspace, and execution directory may be absolute or relative. The host resolves a relative config path from its startup working directory, then resolves every relative process/provider executable, workspace, and execution directory against the bootstrap file's directory. Executables are never searched through `PATH`. Unknown fields, trailing JSON values, duplicate session identities, spawn failures, and readiness failures fail closed before MCP stdio is served; partial startup is rolled back within bounded shutdown.

Bootstrap readiness uses the process object's optional `"bootstrap_timeout"` Go-duration string first, then the host's `--bootstrap-timeout` Go-duration value, then the historical 10-second default. Values must be greater than zero and at most the hard maximum of one hour; malformed and overflowing durations fail startup. This timeout applies only to startup readiness and is independent of request and operation timeouts. Expiry remains a typed readiness/startup failure and never makes a session READY. Private prewarmed analyzer caches may be optional host-owned prerequisites configured outside MCP; MCP neither prewarms nor records cache contents, and cache state is not readiness evidence, production authority, or an ADR 0007 prerequisite. Timeout/config changes take effect only after restarting the owning `lsp-trace-mcp` process; existing running sessions are unchanged.

`--print-bootstrap-example` prints the exact safe template committed at [`cmd/lsp-trace-mcp/bootstrap.example.v1.json`](cmd/lsp-trace-mcp/bootstrap.example.v1.json) and exits without starting a process. The template shows both `gopls` and `csharp-ls`, including ordered `execution.arguments`. Its paths are intentionally relative, use JSON forward slashes, and are portable placeholders rather than claims about an installed layout. Replace them with independently trusted local values: for example, `/opt/tools/gopls` on POSIX or `C:/Tools/gopls.exe` on Windows. Forward slashes avoid JSON backslash escaping; if backslashes are used, each must be escaped as `\\`. Include the platform's executable suffix where required. Absolute values are also accepted, but executables are never resolved through `PATH`. The template is not an active configuration: pass the chosen file with `--bootstrap-config`, and restart the owning `lsp-trace-mcp` process after changing it because bootstrap is read only at startup.

Bootstrap files are host-authored execution authority. `environment_reference` contributes profile identity but does not supply environment values. Omit `execution.environment` unless a selected server independently requires specific entries; private diagnostics, retained prestart freezes, transcripts, and observed parent-process environments are not configuration authority and must not be copied by inference.

Provisioning follows this order:

```text
host writes --bootstrap-config
→ lsp-trace-mcp starts trusted processes
→ caller invokes lsp_session_v1_list
→ caller binds an exact READY session_id and generation
→ caller invokes traversal
```

The `compact` and `full` tool profiles change discovery only. Compact already exposes list, status, restart, and stop; full does not add caller-controlled create or start operations. After startup, call `lsp_session_v1_list` to discover the exact READY `session_id` and `generation`; pass that selector to `lsp_trace_v1_incoming` or `lsp_trace_v1_slice`. Process configuration never enters MCP input schemas or session identity. For explicit provider-backed non-CALLS relations, add host-owned `providers` declarations as documented in [Host-provisioned relation providers](docs/PROVIDERS.md); callers select only registered identities, `auto`, or `none`.

The historical Stage 1 offline tools are extended by the separately registered [retained CALLS export](docs/retained-calls.md); each accepts one unadvertised compatibility alias:

| Canonical tool | Alias |
|---|---|
| `lsp_trace_v1_capabilities` | `lsp_trace_capabilities` |
| `lsp_trace_v1_custody_execute` | `lsp_trace_custody_execute` |
| `lsp_trace_v1_execute` | `lsp_trace_execute` |
| `lsp_trace_v1_schema_get` | `lsp_trace_schema_get` |
| `lsp_trace_v1_validate` | `lsp_trace_validate` |
| `lsp_trace_v1_verify` | `lsp_trace_verify` |
| `lsp_trace_v1_inspect` | `lsp_trace_inspect` |
| `lsp_trace_v1_filter` | `lsp_trace_filter` |
| `lsp_trace_v1_export_retained_calls` | `lsp_trace_export_retained_calls` |

Call `lsp_trace_v1_capabilities` with `{}` to discover the process-lifetime tool availability, canonical names and aliases, immutable input/envelope/artifact schema IDs, publication support, and effective limits. The embedded `internal/mcpcontract/testdata/stage1-manifest.v1.json` plus its registered schemas are authoritative for tool/schema compatibility; each operation returns exactly one versioned envelope selected by `envelope_schema_id` in `structuredContent`, with empty non-mirroring MCP `content`.

Artifact-producing tools return exact bytes inline when they fit the 1,048,576-byte limit. A request whose result may exceed that limit should provide an `output_selector`; selector publication is available only when the process was started with `--publication-root`, and the selector must resolve beneath that pinned root. Publication uses exclusive no-replace owner-only files and returns a path-free receipt. The server never chooses or returns a private path. `list_page_max` is 100.

Incoming and slice also accept `detail: "compact"` only with a caller-chosen `output_selector`. The selected file receives the complete immutable graph bytes; the response contains a path-free publication receipt and bounded summary instead of inline graph content. Omitting `detail`, or setting `detail: "full"`, preserves the legacy inline/default or full publication behavior. For example:

```text
lsp_trace_v1_incoming {"session_id":"SESSION_FROM_LIST","generation":1,"uri":"file:///absolute/workspace/file.go","line":0,"character":0,"detail":"compact","output_selector":"traces/callers.json"}
```

The `--tool-profile full` profile publishes exactly 41 canonical tools. For normal MCP clients, prefer `lsp-trace-mcp --tool-profile compact`: it advertises twelve curated lifecycle, capability, gateway, incoming, hydrated-inspection, schema, slice, and unified structural-context tools. Hidden canonical operations remain reachable through `lsp_trace_v1_execute`; the removed legacy symbol-operation names do not resolve through either transport. Here, **MCP tool-advertisement profile** means only the set returned by `tools/list`; it does not change dispatch, operation behavior, authority, or managed sessions, and it is unrelated to the CLI's `--profile NAME` server launch configuration.

Operation 42, `lsp_session_v1_derive_workspace`, derives a new READY session only for an exact canonical local `file:` URI already registered by Git as a distinct worktree in the READY parent's repository. The caller cannot supply process authority: executable, arguments, environment, profile/provider configuration, and manager limits are inherited privately, and working-directory rebasing is allowed only when the parent working directory exactly equals its workspace. Git discovery is bounded to five seconds, 1 MiB of stdout, and 1,024 records; malformed, truncated, ambiguous, symlinked, unregistered, repository-mismatched, or concurrently invalidated targets fail closed. Failed readiness completes bounded cleanup before returning.

`lsp_trace_v2_structural_context` accepts exactly one target: either a known exact symbol whose document URI is unknown, or an exact URI/line/character position. Symbol targets resolve exactly one confined server-reported workspace-symbol document as locator-only control flow before delegating to the same source-bearing Structural Context V2 core used by position targets. The operation is advertised in compact discovery, callable directly or through `lsp_trace_v1_execute`, preserves authority `0` and source-graph completeness `UNKNOWN`, and never infers `CALLS` from text or workspace-symbol evidence.

For multiple exact symbols, call `lsp_trace_v2_structural_context` independently once per symbol and retain every typed envelope, including absent, ambiguous, partial, truncated, or failed results. Do not combine symbol names into a textual search: text can locate declarations or tests, but it cannot establish `CALLS`.

MCP `tools/list` describes only advertised tools. To discover a hidden canonical operation without changing the tool-advertisement profile, call `lsp_trace_v1_capabilities` with `{"operation":"lsp_trace_v3_slice"}`. The result contains registry-owned static input, envelope, and artifact schema metadata, whether the operation is advertised and dispatchable, its direct tool name and `lsp_trace_v1_execute` invocation route, compact visibility, schema-declared required arguments and selector alternatives, and registered output schema IDs. An output destination is a caller-provided publication location. An artifact selector is the product-generated reference to an immutable artifact written there; neither is a schema identity, so never infer a schema from either value. V3 acquisition descriptions explicitly distinguish the acquisition route from Graph Provenance V5 selected output, and traversal descriptions state that MCP positions are zero-based while CLI `--at` positions are one-based. Calling capabilities with `{}` preserves the complete capability summary and now points agents to operation-specific discovery. It also reports `server_instance`, an immutable process-start identity containing the binary/version string, source revision, dirty marker, random instance ID, explicit `SELF_MEASURED` custody, and an executable SHA-256 only when the process verifies stable bytes for its own canonical regular executable. Session list and status expose the same identity in compact and full views so a restarted process is distinguishable even when its build is unchanged. Neither surface exposes a PID or executable path. The digest measures executing bytes and is not recursively embedded build identity; `SELF_MEASURED` establishes local measurement custody only, not producer authentication, source completeness, runtime authority, permission, or production authority. Operation description remains static: it does not inspect sessions, disclose bootstrap configuration or private paths, or add create/start authority.

Canonical execute input is exactly `{"request":{"operation":"<canonical operation>","arguments":{...}}}`. Operation-specific fields belong only in `request.arguments`; legacy `request.tool` and outer execute selectors are rejected.

Operation 31 is `lsp_trace_v1_program_c_compose`; CLI parity is `lsp-trace program-c compose PATH|-`. It deterministically composes 2–16 compatible Graph Provenance V5 captures, retaining each exact constituent byte string, digest, length, and identity. It unions only native constituent nodes and CALLS records, never infers cross-capture CALLS, and labels the result as a multi-capture composite rather than native single-capture custody. Incompatible coordinates, conflicting identities, invalid requested input schemas, and non-replayable composites fail closed. The compact profile now exposes twelve direct tools after the additive operation 42; operation 31 stays hidden-but-dispatchable through canonical execute.

Composite-to-Leiden admission is intentionally blocked. The existing Leiden contract authorizes only a native `lsp-trace.graph-provenance.v5` envelope and provides no schema, custody, or projection rule that could promote a multi-capture composite to that native identity. `program-c leiden` therefore rejects composite bytes. Admission requires a separately approved composite projection and custody contract; structural similarity, preserved constituent V5 bytes, or a successful recomposition is insufficient authority.

A complete hydrated-inspection call embeds the retained artifact as JSON text and selects a focus. Direct:

```json
{"input":"{\"schema_version\":\"lsp-trace.graph.v3\",\"invocation\":{},\"capabilities\":{},\"targets\":[],\"nodes\":[],\"edges\":[],\"terminals\":[],\"frontier\":[],\"diagnostics\":[],\"summary\":{}}","node_ids":["node-1"],"endpoint_context":true,"include_bodies":false}
```

Equivalent canonical execute request:

```json
{"request":{"operation":"lsp_trace_v1_inspect_hydrated","arguments":{"input":"{\"schema_version\":\"lsp-trace.graph.v3\",\"invocation\":{},\"capabilities\":{},\"targets\":[],\"nodes\":[],\"edges\":[],\"terminals\":[],\"frontier\":[],\"diagnostics\":[],\"summary\":{}}","node_ids":["node-1"],"endpoint_context":true,"include_bodies":false}}}
```

Potentially broad or full-detail acquisition should be selector-first: start the server with `--publication-root` and set `output_selector` before traversal. For a direct operation, place it in that operation's arguments. For a hidden operation invoked through `lsp_trace_v1_execute`, place it inside the delegated request at `request.arguments.output_selector`; the gateway's own outer `output_selector` publishes the execution artifact and does not satisfy the delegated graph producer. A selector-free result larger than 1,048,576 bytes fails with `OUTPUT_REQUIRES_SELECTOR` after acquisition, reports the observed size and remedy without paths, and retrying reacquires the operation.

### Graph Provenance producer migration

Graph Provenance V2 and V3 **producer** surfaces are deprecated now that Graph Provenance V5 provides source-qualified production. New acquisition and publication integrations must produce V5 by using `--acquisition-version v3 --output-version lsp-trace.graph-provenance.v5` with `expansion.topmost_siblings=true` in the seed manifest. For CLI `slice` and `incoming`, `--production-v5` is an exact shorthand for those two version selectors: conflicting explicit selectors are rejected, matching selectors normalize away, and the manifest must still set `expansion.topmost_siblings=true`. In compact MCP discovery, describe `lsp_trace_v3_slice` or `lsp_trace_v3_incoming` through capabilities to obtain the corresponding V5 request recipe before invoking it through `lsp_trace_v1_execute`. CLI use of `slice|incoming --acquisition-version v2|v3` without that V5 output selector writes a migration notice to stderr only; graph JSON on stdout is unchanged. MCP `lsp_trace_v2_slice`, `lsp_trace_v2_incoming`, `lsp_trace_v3_slice`, and `lsp_trace_v3_incoming` remain callable with their existing names, aliases, schemas, executor dispatch, and result payloads, but their discovery descriptions identify the deprecation and V5 destination.

This deprecation does not remove historical V2/V3 readers, replay, schema retrieval, validation, retained-input admission, or immutable-publication verification. It does not change full/compact discovery counts, custody authority, privacy boundaries, digest/tamper checks, or the machine-local `.mcp.json` contract.

MCP transport, envelopes, inline delivery, publication receipts, validation, inspection, filtering, and slice traversal do not upgrade graph authority, custody, authenticity, source truth, execution proof, feature identity, coverage, or acceptance. Stage 2 lifecycle tools (`lsp_session_v1_list`, `lsp_session_v1_status`, `lsp_session_v1_stop`, and `lsp_session_v1_restart`) plus bounded `lsp_trace_v1_incoming` and `lsp_trace_v1_slice` traversal are enabled by default and route to one process-local runtime. Both traversal tools require an exact READY session generation with retained call-hierarchy and position-encoding evidence. Slice performs exact-depth outgoing discovery, starts incoming traversal from the sorted deduplicated union of exact-depth frontier nodes and genuine successful empty outgoing leaves, and reports failed/null outgoing responses as incomplete rather than leaves. Its `max_messages` and `max_bytes` inputs bound each individual prepare, outgoing, and incoming LSP wire request; they are not aggregate budgets across the whole slice. Darwin uses local process-group supervision; unsupported platforms retain the 29-tool surface but process-start-dependent behavior fails explicitly without starting a child. Child processes run with the developer's permissions, are not sandboxed, may access local files and network, and must be trusted. This design makes no hostile-code safety, native containment, remote execution, or privileged-isolation claim. See [ADR 0003](docs/adr/0003-always-local-stage2.md).

## Pi direct tools with pi-mcp-adapter

Use the standard adapter rather than maintaining a repository-specific tool bridge:

```sh
pi install npm:pi-mcp-adapter
```

Restart Pi after installation. Preferred project config: `.mcp.json`. This file is machine-local and ignored by this repository. Preserve the host's existing command, bootstrap, publication, working-directory, lifecycle, timeout, `directTools`, and `searchKeywords` configuration; add only `"--tool-profile", "compact"` to the server's existing `args`. The host writes this file and the referenced bootstrap file; they are trusted configuration, not MCP call arguments.

```json
{
  "mcpServers": {
    "lsp-trace": {
      "command": "/absolute/path/to/lsp-trace-mcp",
      "args": [
        "--tool-profile",
        "compact",
        "--bootstrap-config",
        "/absolute/path/to/bootstrap.json"
      ],
      "directTools": [
        "lsp_trace_v1_capabilities",
        "lsp_trace_v1_schema_get",
        "lsp_trace_v1_validate",
        "lsp_trace_v1_verify",
        "lsp_trace_v1_inspect",
        "lsp_trace_v1_filter",
        "lsp_trace_v1_execute",
        "lsp_session_v1_list",
        "lsp_session_v1_restart",
        "lsp_session_v1_status",
        "lsp_session_v1_stop",
        "lsp_trace_v1_incoming",
        "lsp_trace_v1_slice"
      ],
      "searchKeywords": {
        "lsp_session_v1_list": ["discover sessions", "available language servers"],
        "lsp_session_v1_status": ["current session state", "is the server ready"],
        "lsp_session_v1_stop": ["stop language server"],
        "lsp_session_v1_restart": ["restart language server"],
        "lsp_trace_v1_incoming": ["who calls this callee", "find callers", "incoming calls"],
        "lsp_trace_v1_slice": ["explore call graph", "outgoing then incoming"],
        "lsp_trace_v1_inspect": ["inspect retained seed evidence"],
        "lsp_trace_v1_filter": ["compare two seeds"],
        "lsp_trace_v1_execute": ["execute approved custody operation"],
        "lsp_trace_v1_validate": ["validate evidence schema"],
        "lsp_trace_v1_verify": ["verify custody digest"],
        "lsp_trace_v1_schema_get": ["retrieve schema contract"],
        "lsp_trace_v1_capabilities": ["discover tools and limits"]
      },
      "toolPrefix": "none"
    }
  }
}
```

The recommended compact tool-advertisement profile advertises exactly twelve canonical MCP names. Hidden canonical tools remain dispatchable through the gateway, but removed legacy operation names are not. The additive `lsp_trace_v1_export_retained_calls` remains available through MCP discovery/proxy unless explicitly added to a client whitelist. `toolPrefix: "none"` keeps names unchanged in Pi. `searchKeywords` is adapter-only routing metadata: it improves proxy search without changing MCP names, descriptions, schemas, direct-tool registration, runtime behavior, or authority. Do not add a repository-local Pi extension or a second MCP bridge. Only the host-authored `.mcp.json` command, arguments, and bootstrap file choose executable, environment, or working directory. MCP callers cannot override process configuration.

Natural-language routing examples:

- “who calls this callee” or “find callers of this exact position” routes to `lsp_trace_v1_incoming`.
- “explore outward, then find callers from the boundary” routes to `lsp_trace_v1_slice`.
- “what sessions did the host provision?” routes to `lsp_session_v1_list`; “is this exact generation ready?” routes to `lsp_session_v1_status`.
- “compare these two retained seeds” routes to `lsp_trace_v1_filter`, after `lsp_trace_v1_inspect` produces an all-seeds inspection.
- Do not route source-edit requests, arbitrary shell execution, server-command selection, environment changes, or working-directory changes to these tools. Those intents are outside the MCP surface and remain host-controlled.

The warning above still applies: the adapter starts `lsp-trace-mcp`, which starts trusted local language-server children with the developer's permissions. They are not sandboxed and may access local files and network.

### Pi self-check

From the repository root, reconnect once so the adapter refreshes cached metadata, then inspect its direct tool list:

```text
/mcp reconnect lsp-trace
/mcp tools
```

Confirm that `lsp-trace` is connected and that the compact tool-advertisement profile advertises ten canonical names once each. On the first run the adapter may initially expose only its proxy while metadata is cached; reconnecting refreshes and hot-loads the configured direct tools. A missing configured name is compatibility drift: stop and run the repository checks before using the integration. The separately registered retained CALLS export is an intentional addition, not historical-manifest drift.

```sh
./scripts/check-docs.sh
go test ./internal/mcp -run TestLifecycleExecutorFamilyIsEnabledAndAdvertisedByDefault -count=1
```

### Pi lifecycle examples

First discover the host-provisioned selector; do not invent or assume a generation:

```text
lsp_session_v1_list {}
lsp_session_v1_status {"session_id":"SESSION_FROM_LIST","generation":1}
lsp_trace_v1_incoming {"session_id":"SESSION_FROM_LIST","generation":1,"uri":"file:///absolute/workspace/file.go","line":0,"character":0,"max_depth":8,"max_nodes":1000,"request_timeout_ms":30000,"timeout_ms":60000}
```

Use the exact current generation returned by list/status. List and status expose the negotiated `position_encoding` when runtime metadata knows it and the explicit value `UNKNOWN` otherwise; callers must not infer an encoding. A stale-generation diagnostic names the authoritative current generation; query status with that exact selector before retrying. Successful lifecycle guidance is categorical and comes only from the returned `result`: report the observed state and terminal facts present there, never invented phases, percentages, elapsed estimates, or inferred completion. Stop and restart are host-managed lifecycle intents:

`lsp_trace_v2_structural_context` keeps malformed workspace-symbol results fail-closed while returning bounded `target_diagnostic` normalization provenance and recovery templates. Symbol lookup covers LSP symbols; use `regex_locator` with an explicit document `uri`, `pattern`, `match_index`, and bounded limits for fields or literals. Recovery is advisory only: the server never auto-falls back, guesses a URI, returns a raw provider item/error, or enters projection after target normalization fails.

```text
lsp_session_v1_stop {"session_id":"SESSION_FROM_LIST","generation":1,"caller_id":"pi-session"}
lsp_session_v1_restart {"session_id":"SESSION_FROM_LIST","generation":1,"caller_id":"pi-session"}
```

Cancellation stops the caller observation; an already accepted lifecycle intent may continue. Query current-generation status before retrying. A reap failure requires host-operator inspection and reaping rather than caller-supplied executable, environment, or directory controls. Partial or truncated traversal results remain honest bounded outcomes. Increase only the documented bounded parameter responsible for a reported frontier; never reinterpret partial evidence as complete.

## Named server launch profiles

Server launch profiles are selected explicitly with `--profile NAME` on both `incoming` and `slice`; `language_ids` never selects a profile automatically. Without `--profile`, configuration files are not read and all legacy flags retain their existing behavior. `--server` may be combined with `--profile` and overrides the profile command.

Default discovery reads the user file at `$XDG_CONFIG_HOME/lsp-trace/config.toml` (or `~/.config/lsp-trace/config.toml`) and then the project file at `--workspace/.lsp-trace.toml`. `--config PATH` replaces both default files and requires `--profile`. Malformed TOML and unknown fields fail closed. Values merge by field: command-related CLI flags override the project profile field, which overrides the user profile field.

```toml
[profiles.typescript]
command = "typescript-language-server"
args = ["--stdio"]
env = ["NPM_TOKEN", "AUTH_TOKEN=${AUTH_TOKEN}"]
language_ids = ["typescript", "typescriptreact"]
```

Profile `env` entries are variable names or `KEY=${VAR}` exact references only. Values are read from the lsp-trace process environment at runtime; missing variables fail before server startup. Plaintext values are rejected. Graph invocation output records environment names/references, never values. For an explicitly selected profile, the first `language_ids` entry is the default document language ID; `--language-id` overrides it.

## Flags

Required flags:

- `--workspace PATH`: workspace root used for the LSP workspace URI and relative target resolution.
- `--server COMMAND`: language-server executable, started directly without a shell.
- `--at PATH:LINE:COLUMN`: target selector identifying a source position; line and column are one-based.

Optional flags:

- `--server-arg VALUE`: append one server argument; repeat for multiple arguments.
- `--server-env KEY=VALUE`: append or replace one server environment entry; repeat for multiple entries.
- `--language-id VALUE`: override the language ID inferred from the target extension.
- `--max-depth N`: maximum caller depth (default `100`); `0` is unlimited and negative values are rejected.
- `--max-nodes N`: maximum graph nodes (default `10000`); `0` is unlimited and negative values are rejected.
- `--timeout DURATION`: global command deadline as a Go duration (default `5m`); `0` is unlimited and negative values are rejected.
- `--request-timeout DURATION`: per-request deadline (default `30s`); it must be greater than zero.
- `--concurrency N`: request concurrency; the sequential MVP accepts only `1`.
- `--log-level LEVEL`: human diagnostic level: `error`, `warn`, `info`, or `debug` (default `warn`).
- `--trace-lsp PATH`: opt-in JSON Lines transcript of sent and received JSON-RPC messages with deterministic sequence numbers.
- `--expand-dispatch-family`: use LSP Type Hierarchy to emit implementation-family relationships separately from call edges.
- `--expand-topmost-siblings`: use hierarchical document symbols to emit top-level sibling candidates without call, visibility, or equivalence claims.
- `--provenance-invocation-id`, `--provenance-caller`, `--provenance-source`, `--provenance-source-revision`, `--provenance-server-version`, `--provenance-timestamp`, and `--provenance-tool-version`: attach caller-supplied receipt metadata; omitted values remain `UNKNOWN` and are never inferred.
- `--output PATH`: caller-provided output destination for publication through owner-only custody files. On POSIX, the artifact selector and generation files use mode `0600` and v3 generation directories use `0700`; on Windows, privacy follows native account access controls and no POSIX mode-bit guarantee is asserted. V3 writes at `PATH` a replaceable atomic artifact selector containing a generation basename, not the graph bytes; the referenced immutable private generation directory contains the graph and receipt. Pass that artifact selector to selector-aware `verify` or `inspect`, which resolves the referenced generation. The artifact selector and filenames remain visible to principals that can list the destination directory.
- `--schema v1|v2|v3`: select output schema; v3 is the default, while explicit v1/v2 retain their historical projections.
- `--pretty`: indent JSON output; default is compact JSON.

In v3, every original `invocation.seeds` entry has exactly one `seeds` result with the same label, including failures. Each result's `reached_node_ids` and `reached_relation_ids` are the deterministic causal closure for that exact seed occurrence. For slices, that closure follows bounded outgoing paths from the seed and bounded incoming paths only from upward-start nodes reached by those outgoing paths. Shared nodes and relations may belong to multiple seeds; failed seeds have empty membership; the global graph remains deduplicated and equals the union of successful memberships.

Retrieve the committed Draft 2020-12 contracts with `lsp-trace schema get --schema v1|v2|v3`. The command writes the exact schema bytes embedded in the binary. Validate a graph file or stdin with `lsp-trace validate [--schema v1|v2|v3] PATH|-`; the version is auto-detected from `schema_version` unless an explicit matching version is required. Structural schema validation runs first. V3 then runs the existing deeper semantic checks for graph references, digests, receipts, and evidence rules. Validation does not rewrite or canonicalize input.

Verify a published v3 bundle offline with `lsp-trace verify PATH`. Success prints only `verified integrity and custody` and exits 0; malformed selectors or missing, malformed, semantically inconsistent, or byte-mismatched selected generations print a concise error to stderr and exit 1. Verification recomputes the role-named `semantic_commitment_digest` and `exact_serialized_bytes_digest`. Schema validation and verification establish only their documented structural, semantic, and exact-byte properties; neither establishes authenticity, a signature, producer identity, source truth, or independent confirmation of hidden process inputs.

Publication marshals the complete graph before writing and syncs private staged data in the destination directory. V3 validates the semantic bundle, writes artifact and receipt into one immutable generation, re-reads the artifact, opens and syncs the complete generation directory, and atomically replaces only `PATH`, the generation selector. Generation directory basenames are opaque publication coordinates, not content identities and not part of the determinism contract. It then opens and syncs the destination directory; an open or sync failure is returned even if the selector rename has already made the generation visible. Verification resolves the selector once and rejects malformed selectors plus incomplete, malformed, or mismatched selected generations. Explicit v1/v2 output remains a private atomic graph file without a v3 generation. On POSIX, published files are mode `0600` and generation directories are `0700`; on Windows, the tool relies on native account access controls and does not claim POSIX mode semantics. If publication fails after traversal, the complete marshaled graph is retained on stdout when writable, and the tool attempts a private strict-JSON failure record in the nearest existing target ancestor. It reports that record as retained only after syncing both the record and its containing directory. The record exposes the target path, error text, and `exact_serialized_bytes_digest`, which may be sensitive; its location and the publication error are reported on stderr, and the command fails.

Language servers run with the invoking user's permissions and may execute project build logic, restore dependencies, access the network, or emit sensitive data. V3 embeds no environment values or working-directory path, but records domain-separated identities for the effective inherited-plus-override environment and cwd; these hashes can confirm guesses and are not independently authenticated. The cwd digest uses the cleaned absolute process path and does not resolve symlink aliases, so lexical aliases of the same directory may produce different identities.

Field authority is bounded: provenance and requested invocation fields are caller-supplied; normalized identities, digests, memberships, counters, and receipts are tool-derived; capabilities, prepared targets, edges, discovery responses, diagnostics, and opaque data are server-reported; publication receipts establish only the documented integrity/custody commitments. Use only trusted servers and workspaces.

Seed-bound CLI bootstrap supports two explicit custody modes in the additive `lsp-trace.seed-binding.v3` manifest. `VERIFIED_HOST` uses the existing signed host-receipt path. `CALLER_ASSERTED_LOCAL` permits bounded local execution only when revision, source digest, canonical workspace-contained target, complete provider identity, symbol/file/range, and both `prepared_manifest_path` and `prepared_manifest_sha256` are pinned. The prepared path is a canonical workspace-relative selector opened beneath the workspace descriptor without symlink traversal; its regular-file bytes are read once within the manifest bound, checked for path/descriptor identity changes, hashed before parsing, required to be exact closed canonical JSON, and then interpreted. Its existing `PreparedModificationManifest` fields bind the finder, source archive/tree, prepared tree, allowed source changes, source commit, adaptation identifiers, and policy/assessment/context identifiers; `TargetPath` and `TargetUnchangedSHA256` must bind the unchanged seed target, which may not appear in `AllowedChanges`. This adds no authentication: successful diagnostics and acquisition receipts report `CALLER_ASSERTED_LOCAL` with `authenticated:false`, never `VERIFIED_HOST` or authenticated. Matching digests cannot upgrade authority, and failed host verification never silently downgrades. Graph V1/V2/V3 artifact bytes remain unchanged; provenance travels in the separate acquisition envelope receipt. MCP request schemas do not expose caller-asserted seed mode.

Validate exact local V3 custody without constructing a runtime or starting a provider process:

```sh
lsp-trace-mcp seed validate-local --workspace /absolute/prepared/workspace --seed-manifest /absolute/path/seed-manifest.v3.json
```

The command emits only the bounded `lsp-trace.seed-local-validation-receipt.v1` status/code/provenance/authenticated receipt and uses the same `SEED_LOCATOR_INVALID`, `SEED_SOURCE_MISMATCH`, `SEED_BINDING_MISMATCH`, and `SEED_BINDING_UNAVAILABLE` taxonomy. To validate a retained D01 receipt privately, construct the exact canonical prepared manifest and V3 seed manifest from that receipt, place the prepared manifest at its workspace-rooted selector, then substitute the two absolute paths above. This template is not D01 authorization or qualification and does not read product data by itself.

The current implementation includes deterministic graph normalization, bounded slice composition, read-only seed inspection, sequential reverse-BFS traversal, explicit terminals/frontiers, stdio JSON-RPC framing, LSP lifecycle handling, and the `incoming` CLI.

## Read-only presentation

Render a direct V3 artifact or an existing immutable-generation selector without changing the retained evidence or selector custody:

```bash
lsp-trace render evidence.selector.json --format summary --detail compact
lsp-trace render graph.v3.json --format tree --detail full
lsp-trace render graph.v3.json --format mermaid
```

Formats are `summary`, `tree`, and `mermaid`; detail is `compact` or `full`. Output is a deterministic, non-authoritative presentation view. File URIs beneath the recorded workspace are displayed relatively; external and non-file URIs remain unchanged. Retained terminal/frontier causes are shown, with limit guidance only when the cause maps to a caller-controlled option.

## Embedded skill

Retrieve the binary's static agent skill without network access or installation:

```bash
lsp-trace skill get
```

Dynamic skill discovery, listing, and installation are deferred. The embedded skill also documents labeled seed files and a bounded recipe for turning trace JSON into provisional feature-inventory candidates.

## Qualification and release

TypeScript, C#, and Elixir fixtures and the PASS/BLOCKED/FAIL evidence contract are documented in [qualification/README.md](qualification/README.md). Server support is claimed only from retained PASS evidence containing the server version, capability result, command, graph, stderr, and assertions. A BLOCKED or FAIL external-server run blocks only a release that claims support for that provider; fixture presence alone is not interoperability evidence.

- [Graph semantics](docs/SEMANTICS.md)
- [Security and trust boundaries](docs/SECURITY.md)
- [Schema compatibility policy](docs/SCHEMA_POLICY.md)
- [Release checklist](docs/RELEASING.md)
- [Pi direct-tool setup](#pi-direct-tools-with-pi-mcp-adapter)
- [Host-provisioned relation providers](docs/PROVIDERS.md)

Run `./scripts/release-check.sh` for hermetic release-asset checks. Retained TypeScript and C# qualification runs pass. The strengthened ElixirLS cross-module qualification is retained as BLOCKED because the required aliased and fully qualified caller edges were not reported. The hermetic real-stdio fake-server suite runs in normal Go tests.
