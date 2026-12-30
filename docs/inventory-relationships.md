# Offline relationship inspection

For source-selected questions use an inventory initialized by
`inventory start CENSUS_DIRECTORY INVENTORY_DIRECTORY [--structure STRUCTURE_DIRECTORY]`.
Capture itself writes no inventory. Use the retained inventory directory, not a live
source directory:

```sh
lsp-trace inspect DIRECTORY callers NAME
lsp-trace inspect DIRECTORY callees NAME --file relative/path.go --size 5
```

Names are exact. Same-name candidates require refinement; the CLI does not choose one implicitly. `--at LINE:COLUMN` uses one-based input; discovery selections expose zero-based positions with their position encoding. Use `inspect --help` for complete arguments.

Graph relations and provider observations are separate evidence, not additive caller counts. Observations may report endpoints outside the captured graph. Follow the complete returned Next command for continuation. Changing the selection or inventory state invalidates its cursor.

Successful empty, unavailable, partial/frontier and unknown are distinct outcomes. Default census up-depth zero does not establish successful-empty incoming provider observations. An absent retained name does not establish dead code or repository-wide absence.

For structured reads:

```sh
lsp-trace inventory read DIRECTORY RUN '{"Discovery":{"Name":"Handle","Page":{"Size":20}}}'
lsp-trace inventory read DIRECTORY RUN '{"Relations":{"NodeIDs":["EXACT_DISCOVERY_NODE_ID"],"Direction":"incoming","Kind":"graph","Page":{"Size":20}}}'
```

Use `Kind: "observations"` to read provider observations separately. Preserve the selector and run when passing `Page.Next` back as `Page.After`.

These operations validate retained global reference evidence. They do not start a provider or hydrate unavailable source bodies. Source packet reading is a separate, digest-validated operation. Evidence remains provider-reported rather than a proof of runtime behavior or repository completeness.

An authorized `census --explore-root REPOSITORY SCOPE CENSUS_DIRECTORY` may retain
depth-bounded execution observations for reached repository dependencies. Only the
contained initial scope seeds discovery and inventory targets; dependencies remain
context. Default capture remains selected-only. Inventory and refactor use the same
retained census and never independently recapture, broaden its policy or turn absent
incoming observations into reversed outgoing evidence. Qualifications remain
ANALYZED_VERSION_UNVERIFIED, authority=0, accepted=false, completeness=UNKNOWN and
absence=PROHIBITED.

## Read-only overlap before inventory

`refactor CAPTURE_DIRECTORY --direction outgoing|incoming [--structure-capture STRUCTURE_JSON]`
consumes exact retained capture-v3 observations before semantic work exists. JSON reports all
eligible pairs without structure, or cross-community comparisons with verified
structure. Same-community pairs remain `NOT_COMPARED`; unavailable, absent, failed,
partial, contradictory and observed-empty states are distinct. Incoming is never
inferred from reversed outgoing edges. The Jaccard >= 0.5 plus >=2 shared-neighbor
rule creates connected families, not cliques or abstractions; isolates and all
within-family gaps remain visible. See [eligibility and evidence policy](retained-owners.md).
No model, source mutation, scoring cache or hidden numerical partition is invoked.

Version-2 reports retain every candidate and neighbor occurrence and distinct extent.
Candidates are qualified selected-file functions/methods, not inventory seed-root
eligibility; support-only subjects are never candidates. Optional structure must be
freshly revalidated capture-community context with the same exact reference and unique
candidate memberships. Legacy report/census/structure inputs are refused, not migrated.
`refactor read REPORT_JSON --occurrence TOKEN [--after TOKEN] [--size N]` freshly
revalidates the entire report, then reads only a reported candidate/neighbor occurrence
through the shared committed-Git pager. It does not reopen capture.json or fall back to
workspace/network source. Report-content triage remains separate from fresh source verification.

## Reviewed-content source attribution

Reference-origin `Reviewed.Source` is populated from admitted retained metadata: the exact evidence task selects its root ID, member, URI and source-object binding. `ID` is the evidence reference; `InputID` and `SymbolID` are the root ID. `SourceDigest` and `Revision` identify the **whole retained file object**, not the selected fragment or reviewed description. Display and selection ranges remain distinct, in the acquisition context's position encoding; workspace, session and generation also come from that context. Document version is `NOT_REPORTED`; privacy remains unreported (empty). Missing, ambiguous or inconsistent selected bindings are invalid rather than zero attribution.

Reviewed reading still performs no source/global-object reads or provider calls. Ordinary reopen acquisition-metadata admission remains required. The locator is metadata attribution, **not** source-content verification or a fresh server observation; `ReferenceValidation` remains metadata-bound with semantic/content validation deferred. Exact approved description bytes, candidate/revision, current task and `AdditionalReading` remain available during pending correction. Use explicit packet/source reading for digest-validated content. Focused controlled Go tests and the tiny external CLI workflow exercise this distinction, including fresh Reviewed reopen with source and global objects removed.
