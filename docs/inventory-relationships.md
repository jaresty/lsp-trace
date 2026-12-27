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

## Reviewed-content attribution limitation

In this experimental checkpoint, reference-origin `Reviewed.Source` is zero-valued. Do not interpret its blank URI/digest or zero ranges as verified source attribution. Reviewed description bytes, their digest, and `AdditionalReading` remain available; consult the retained packet/reference evidence for source attribution. A reviewed record alone is not a self-contained source-attribution export. Populating or explicitly representing unavailable source metadata remains follow-up work.
