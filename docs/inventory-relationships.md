# Offline relationship inspection

Use a retained inventory directory, not a live source directory:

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

## Reviewed-content source attribution

Reference-origin `Reviewed.Source` is populated from admitted retained metadata: the exact evidence task selects its root ID, member, URI and source-object binding. `ID` is the evidence reference; `InputID` and `SymbolID` are the root ID. `SourceDigest` and `Revision` identify the **whole retained file object**, not the selected fragment or reviewed description. Display and selection ranges remain distinct, in the acquisition context's position encoding; workspace, session and generation also come from that context. Document version is `NOT_REPORTED`; privacy remains unreported (empty). Missing, ambiguous or inconsistent selected bindings are invalid rather than zero attribution.

Reviewed reading still performs no source/global-object reads or provider calls. Ordinary reopen acquisition-metadata admission remains required. The locator is metadata attribution, **not** source-content verification or a fresh server observation; `ReferenceValidation` remains metadata-bound with semantic/content validation deferred. Exact approved description bytes, candidate/revision, current task and `AdditionalReading` remain available during pending correction. Use explicit packet/source reading for digest-validated content. Focused controlled Go tests and the tiny external CLI workflow exercise this distinction, including fresh Reviewed reopen with source and global objects removed.
