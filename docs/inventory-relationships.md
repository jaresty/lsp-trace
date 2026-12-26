# Offline inventory relationship reader

Use the existing inventory directory and normal user TOML `artifact_store`. No provider/profile, workspace, SQL, schema inspection, Structure download, or endpoint joins are required. This reader supports the provider-reference carrier; other carriers return explicit `UNAVAILABLE` without fallback or reconstruction.

## Discover, choose an exact identity, read callers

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
