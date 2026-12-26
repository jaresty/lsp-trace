# Offline inventory relationship reader

Use the existing inventory directory and normal user TOML `artifact_store`. No provider/profile, workspace, SQL, schema inspection, Structure download, or endpoint joins are required. This reader supports the provider-reference carrier; other carriers return explicit `UNAVAILABLE` without fallback or reconstruction.

## Ask a question (normal CLI)

```sh
lsp-trace inspect INVENTORY callers referenceReader --file inventory/reference.go
lsp-trace inspect INVENTORY callees referenceReader --file inventory/reference.go --size 5
lsp-trace inspect INVENTORY callers New --file internal/sourceobject/store.go
```

This is **offline**. The command resolves the saved run from directory metadata and resolves the exact case-sensitive name through the canonical Discovery reader. It never starts a provider, acquires new evidence, requires a human run/node ID, or falls back to a workspace lookup. The existing `inspect INPUT [--json]` saved-native grammar is unchanged: the new grammar is selected only by the second positional word `callers` or `callees`.

Optional `--file` is an exact retained URI, absolute path, or workspace-relative path, not a basename pattern. `--at LINE:COLUMN` requires `--file`; coordinates are one-based in the returned retained position encoding. Ambiguous names print every candidate's location and return nonzero without choosing. Refine with `--file` and `--at`; indistinguishable candidates remain ambiguous. Missing names/files return nonzero with **not found in retained capture**, never a dead-code conclusion. Unsupported evidence returns `UNAVAILABLE`, not an empty successful query.

Default output starts with the selected symbol/location, recorded run status and roots, retained source-binding qualification, and a warning that current-checkout correspondence has not been checked. Retained dates, revisions and source-object references are not freshness proof. Direction status and operation denominators remain visible even with no rows. In particular, `FRONTIER` with zero operations is **no recorded provider query**, not `SUCCESSFUL_EMPTY`.

The two labeled sections are:

1. **Retained graph relations** — readable caller → callee locations and every retained call site.
2. **Provider-reported observations (graph/source binding UNKNOWN; may overlap graph relations)** — separately reported endpoints and every site. These are not called “additional,” filtered by matching names, merged into graph edges, or treated as independent corroboration. Reused consumers remain attribution of one execution entry rather than duplicate raw rows.

Each row remains separate even when display names/locations are identical. Site multiplicities remain intact. The default omits opaque relation IDs and global dependency dumps, not qualifications.

### Navigation and opt-in detail

`--size N` defaults to 20 rows **per section**; zero means one row, negatives are refused. It is navigation, not a quota or truncation limit. Both sections advance together through the copyable **Next (both sections)** command. Its `--graph-after TOKEN` and `--observations-after TOKEN` independently bind existing state, node, direction and evidence kind. A finished section retains a validated end-offset cursor so it stays empty while the other continues. There is no persistent query session, authentication token or new storage. Changing size is allowed; stale or mismatched cursors fail rather than resetting a section. Copy the entire command, including both cursors and selection qualifiers. Continuations use POSIX-shell single-quote escaping, including paths/names with spaces, quotes and shell metacharacters.

- `--details`: show relation/execution identities and full retained dependency/provenance views. Raw entry payloads remain omitted unless `--raw` is also selected.
- `--raw`: show original provider entry JSON values alongside readable rows.
- `--json`: emit `Question`, `Warning`, `Outcome`, `Discovery`, `Graph`, `Observations`, and optional copyable `Next`. `Discovery`, `Graph`, and `Observations` are full underlying reader views for the selected pages, including IDs, raw entries, consumer attribution, directional summaries, global dependencies and validation status, with no metadata cap. Not-found/ambiguous/unavailable answers retain discovery and warning but omit relationship views and exit nonzero. Ambiguous discovery candidates are fully enumerated. This is a derived question report, not a new versioned evidence carrier or authority.

Unknown/duplicate flags, missing values, invalid coordinates, and negative sizes are refused before directory admission. `--artifact-store` is not accepted; the normal user TOML remains authoritative. Reads share the common directory lock and reference owner. As with other inventory reads, reopening an interrupted acquiring snapshot may record interruption; ready retained trials do not change snapshot bytes. No source body hydration or freshness check is implied.

## Low-level reader: discover, choose an exact identity, read callers

The existing structured reader remains available for integrations; ordinary question use does not require these JSON selectors or ID-copy steps.

Discover the run if necessary:

```sh
lsp-trace inventory read DIRECTORY
```

Discover a symbol by exact, case-sensitive name:

```sh
printf '%s\n' '{"Discovery":{"Name":"Handle","Page":{"Size":20}}}' |
  lsp-trace inventory read DIRECTORY RUN -
```

`Discovery.Candidates` contains self-contained identities: `NodeID`, name, kind, detail, URI, retained range, selection range and qualified source-reference status. `Matches` counts all matches, not just this page; `Ambiguous` is true whenever more than one matches. The reader never chooses a candidate automatically. An empty result is `Matches: 0`, not an error. Empty `Name` enumerates all retained graph identities.

Optional `File` matches an exact URI or workspace-relative slash path (not a basename search). Optional `Position` requires `File` and is zero-based in the returned `PositionEncoding`; it matches the retained symbol range, half-open except a point range. Example:

```json
{"Discovery":{"Name":"Handle","File":"internal/server/handler.go","Position":{"line":42,"character":3},"Page":{"Size":20}}}
```

After inspecting the candidates, copy the selected `NodeID`:

```sh
printf '%s\n' '{"Relations":{"NodeIDs":["EXACT_DISCOVERY_NODE_ID"],"Direction":"incoming","Kind":"graph","Page":{"Size":20}}}' |
  lsp-trace inventory read DIRECTORY RUN -
```

Every `Relations.Rows[].Graph` is directly readable: `Caller` and `Callee` contain complete retained identity/location, `RelationID` is unchanged, `OccurrenceOrdinal` identifies its zero-based position in the retained graph, `CallSites` retains its ranges, and `SiteURI` is the caller URI. Execution evidence links are carried when retained. Equal-looking endpoints do not cause row merging; a self-loop appears once, including for `both` or multi-node selections. No new relation identity is manufactured.

`Direction` is required: `incoming`, `outgoing`, or `both`. `NodeIDs` is a required nonempty set of exact IDs. Duplicate IDs are normalized away, never duplicate relationships. Unknown IDs fail the complete request deterministically (`ErrInvalid`); there is no partial silent selection.

## Provider-reported observations are a different evidence kind

Change only `Kind` to `observations` and clear any old cursor:

```json
{"Relations":{"NodeIDs":["EXACT_DISCOVERY_NODE_ID"],"Direction":"incoming","Kind":"observations","Page":{"Size":20}}}
```

Each `Rows[].Observation` is one original call-hierarchy result entry **per retained execution**, not a graph edge. Its identity within the selected run is `(ExecutionID, EntryOrdinal)`; retained validation makes execution IDs unique across methods/queries in that run. Distinct executions never merge even when their payloads are identical.

- `ExecutionID`, `Method` and `Direction` identify the execution. `Consumers` contains every matching selected operation use, with exact `UseID`, `OperationOrdinal`, `TargetID`, `Method`, `Disposition`, `State`, and selected graph symbol `Query`. The old singular use/target/disposition/state fields are not emitted on the observation.
- A `REUSED` consumer adds attribution, not raw rows. It still selects the execution's entries when the `ISSUED` consumer is outside the selection. Unselected consumers are not included.
- Observation `Query` is the provider-reported item decoded from retained request params, without inferred graph binding; `Consumers[].Query` is the selected retained graph symbol. For incoming calls, the reported `Endpoint` calls observation `Query`; for outgoing calls, observation `Query` calls `Endpoint`.
- `EntryOrdinal` and `Sites[].Ordinal` are zero-based original ordinals. Duplicate sites and entries remain distinct; zero-site entries remain visible.
- `Sites[].URI` is the caller URI, so outside-capture caller locations are readable without another join.
- `RawEntry` retains the original JSON entry value, including opaque/unknown endpoint fields. This is result-payload JSON, not byte-identical native wire custody.
- Observation `Query.NodeID` and `Endpoint.NodeID` are absent and their `SourceBinding`/`RelationBinding` remain `UNKNOWN`: display-field matches are not a binding proof. Outside-capture endpoints are not dropped or invented as graph nodes.

Only supported typed call-hierarchy observations are projected. This is not a general D/R query engine. Unavailable/missing call results produce no invented entry rows; consult the summary rather than interpreting zero rows as successful empty.

## What does the evidence establish?

`Relations.Summary` covers the **entire selection**, independently of pagination. `MatchingRows` and `Page.Total` count unique matching rows (in observation mode, execution ID × original entry ordinal), not consumer uses. `Directions` is selected retained nodes × requested directions, not all functions or files in a repository. A shared execution may contribute to each selected node's direction summary; these per-node counts must not be summed to obtain the global row count. Existing top-level `Coverage` remains the run-wide source-accounting summary; there are no new completeness percentages.

Each selected-node/direction summary contains:

- retained edge count (including self-loops in their applicable directions);
- operation-use count, separately attributed local-cache-use count, and unique nonempty execution-ID count;
- `ObservationEntries`: original entries counted once per execution within that node/direction, never once per reused consumer;
- successful-empty, observed-nonempty, partial, unavailable and unknown operation-use counts;
- exact use IDs, outcomes, capture-complete flags and nullable entry counts;
- target-specific expansion/method states, reasons, frontier and cached qualifications.

`State` conservatively summarizes that selected direction: `OBSERVED_NONEMPTY`, `SUCCESSFUL_EMPTY`, `UNAVAILABLE`, `PARTIAL`, `FRONTIER`, or `UNKNOWN`. Partial/frontier qualifications take precedence over apparent success. Missing operations do not become successful-empty. Successful-empty describes the reported call result, not proof that no calls exist. A nonempty graph count can coexist with unavailable or unknown query evidence; these are different observations.

Local cache consumers remain separately identified summary uses, not operation `Consumers` or synthetic additional raw observations. Per-use `Uses[].EntryCount` describes the result available to that use; it is not an additive observation denominator. No matching names, relation counts or provider labels establish source binding, analyzed version, runtime behavior, authenticated authority, feature identity, or repository completeness.

## Pagination and validation

`Page.Size` is a navigation size, not a quota; zero means one row and negative is invalid. Every matching row can be enumerated. Follow returned `Page.Next` as `Discovery.Page.After` or `Relations.Page.After` with the same run and normalized selection. Page size may change. Cursor binding includes run/state revision, mode, selected identity set, direction, and evidence kind. Changed/cross-selection tokens fail (`ErrStale`); malformed tokens fail (`ErrInvalid`). Cursors are navigation positions, not signed authorization capabilities. Observation rows are ordered by execution ID, then original entry ordinal. Each row's `Consumers` is ordered by original operation ordinal and is gathered from the entire selected set before pagination; page size does not alter attribution.

Selection modes are mutually exclusive. Unknown JSON fields and invalid closed values are rejected. Source content is not requested or hydrated, and grouping is not invoked. Fresh reference replay validates global semantic correspondence before projecting rows; missing/corrupt global evidence fails rather than returning misleading empty output. `ReferenceValidation` retains the existing global/partial distinction; `ReferenceContentVerified` remains empty because no source bodies were selected. The reader reports the same run state and source qualifications as other inventory reads and honors cancellation.

## Focused offline verification

`TestInventoryRelationshipsOfflineCLI` imports an already retained controlled record into a temporary directory/store, deletes every source object, and exercises discovery → exact ID → graph/observation pages through the production CLI dispatcher. It never starts a provider. `TestInventoryRelationshipsReferenceBoundary` checks exact global-only object access and corrupt-global refusal. Pure projection tests cover ambiguity, self-loops, duplicate-looking relations, outside-capture observations, entry/site multiplicity, direction states and selection-bound pagination. These tests do not establish repository-wide or live-provider completeness.
