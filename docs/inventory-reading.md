# Retired published-file inventory reader

The `census inventory`, `census durable inventory-context`, and
`census durable inventory-consumer` routes have been removed. They reject before
opening an inventory file or durable store. Use `inventory read SNAPSHOT RUN
[SELECTION_JSON|-]` for the snapshot-native product; see
[inventory-grouped-cli.md](inventory-grouped-cli.md). This is not a converter for
old published inventories. No historical inventory data is changed or migrated.

The ID-bound `census durable consumer-view` and raw record/packet commands remain
separate legacy workflows pending their own retirement. Their terminal escaping
is preserved locally without the old published-file reader dependency.

The remainder records the **retired interface**, not executable instructions.

## Historical published-file reader contract

This reader opens **one local inventory file only**. It does not create a census,
open a durable store, contact an owner/provider, read source URIs, fetch support
objects, or write the inventory. No current-workspace setup is required.

It accepts exactly `lsp-trace.ordinary-discovery-inventory.v1`. It presents retained
claims, not a new semantic analysis, authenticated review, accepted inventory,
runtime call graph, completeness finding, or proof of current source authenticity.
Every successful view includes the global ceiling and retained publication fields.

## Opt-in published V4 consumer contract

For narrow read-only implementation explanation, symbol/source navigation also advertises:

```text
lsp-trace census durable inventory-consumer FILE ANCHOR --store STORE --snapshot HASH
lsp-trace census durable consumer-view RUN TASK SECTION MEMBER OFFSET text|json --store STORE
```

Send the returned **Binding object itself** on stdin for consumer-view, then close stdin. Sections are `context`, `root`, `dependencies` (MEMBER `-`), and `member`, `member-info` (exact NodeID). The versioned consumer contract requires Published/PUBLISHED and actual evidence Schema V4, not the reused manifest version. Attachment requires one exact complete-manifest match and the inventory snapshot; this does not authenticate local inventory prose.

Read context, root and dependencies, following native continuation to the end. Read both body and full member-info for claim-critical targets; disclose unread helpers. Dependencies preserve directed root CALLS order and multiplicity, observation direction, complete relations and associated execution facets, including explicit missing facet coverage. Empty body is not unavailable source. Context preserves all manifest fields except the separately readable root body and includes complete root-member metadata without its body.

Consumer pages contain no authoring assignment, response schema, verdict or submission. JSON is lossless; text is display-safe. Each final encoded page including metadata, argv and newline is at most 32768 bytes. Each invocation internally verifies and accounts for the complete native backing; this is not zero-write access and never renews a semantic lease. The consumer performs no source resolution, acquisition or caching.

Raw record-packet, record-read, record-view and inventory-context remain separate **legacy inspection**, governed by their original V3/V4 reading and authoring rules. They are not prerequisites for narrow consumer interpretation; this new contract imposes no full-manifest human-reading obligation. Unshown evidence and unread helpers must be disclosed. Authority stays 0, Accepted false, Completeness UNKNOWN, Absence PROHIBITED and source ANALYZED_VERSION_UNVERIFIED; feature identity and consumer purpose remain unresolved. No runtime, source authenticity, completeness or acceptance upgrade follows.

## Navigation

Flags come **after the view and its selector**, not before FILE:

```text
lsp-trace census inventory FILE overview [FLAGS]
lsp-trace census inventory FILE group GROUP_ID [FLAGS]
lsp-trace census inventory FILE symbol ANCHOR [FLAGS]
lsp-trace census inventory FILE source ANCHOR [FLAGS]
lsp-trace census inventory FILE rationale [FLAGS]
lsp-trace census inventory FILE scope [FLAGS]
```

Use IDs/anchors verbatim from results. There are no fuzzy selectors. Unknown and
ambiguous identities fail. Default output uses view-specific headings, retained
prose, member selectors, labeled identity/qualification blocks and snapshot-bound
navigation commands. Source is displayed as actual multiline text, before its
supporting metadata. `--json` emits the machine-readable JSON envelope;
it is the lossless interface for exact strings. See **Human display** below for
control-character escaping and display-only source delimiters.

1. `overview` gives counts, scope denominator information and paginated group
   ID/name/description rows. Descriptions are retained text, not new summaries.
2. `group GROUP_ID` gives its retained description and paginated member anchors,
   file labels, evidence identifiers, lexical labels and retained symbol identity
   when available. Use an anchor with `symbol` or `source`.
3. `symbol ANCHOR` gives the exact retained judgment (role, behavior, boundary,
   consumer status and limitations), lexical observation, and available source
   identity: root NodeID, projection SymbolIdentity, RootUnit SymbolID/InputID,
   digest, revision, ranges and position encoding. No full Root.Projection,
   occurrence arrays, execution lists or host machinery are rendered.
4. `source ANCHOR` returns only a page of **embedded RootUnit.Body**, never text
   obtained by opening its URI. It includes the corresponding identity and ranges.
5. `rationale` gives exact proposal/review reasons, affected proposal groups,
   actor labels, file semantics and audit note. Proposed alternatives are paged
   as membership rows, each containing its retained group ID/name/description,
   member count and anchor; an empty proposed group has one row without an anchor.
   This avoids dumping a large proposed group's entire membership list. Human
   output shows each represented proposed group's description once, followed by
   its selected anchors in retained order. Distinct IDs or description variants
   are not merged. JSON retains the original per-membership rows.
6. `scope` makes the remaining retained uncertainty reachable: pages of untouched
   gaps, dispositions, then partition-accounting ranges, in that order. Each row
   is labeled by kind. Scope records are retained evidence, not new conclusions.

## Snapshot and pagination contract

| Flag | Meaning |
|---|---|
| `--json` | Compact JSON instead of the human-readable representation |
| `--snapshot HASH` | Require this exact lowercase, 64-hex whole-file SHA256 |
| `--offset N` | Zero-based position in the selected list/body; default 0 |
| `--limit N` | Explicit maximum rows or source Unicode code points, 1–4096. Lists default to **20**. Omitted source limits use **automatic byte-fit**, not a character default. |

`symbol` does not accept `--offset` or `--limit`. All other views do.

**By default, source returns the entire remaining embedded root body whenever it
fits.** The 48KiB limit includes the selected human or JSON representation, all
identity/qualification metadata, continuation text and the final newline. Human
and JSON escaping have different sizes, so their automatic pages may differ.
There is no default character cutoff. An explicit `--limit 20` or `--limit 4096`
still means that exact maximum number of Unicode code points.

If the complete remainder cannot fit, the reader chooses a deterministic positive
Unicode-safe prefix, preferring a nearby newline in the latter half of a fitting
candidate. It reports exactly what was returned and how to continue; this is
explicit pagination, not silent truncation. Candidate bodies are byte-bounded
and reduced geometrically rather than repeatedly rendering a large full body.
The selected prefix is useful and bounded, not necessarily globally maximal.
Automatic human continuation commands **omit `--limit`** so each next response
fits itself. Explicit-limit continuations preserve the requested limit. JSON
clients likewise omit `--limit` to continue automatic mode.

An offset greater than zero **requires** `--snapshot`. Reuse the snapshot on
all follow-up views, including changing from group to symbol. Initial views may
omit it. Changing even whitespace in the file causes a guarded follow-up to fail;
restart with `overview` instead of mixing snapshots.

Every successful JSON envelope has:

- `schema: lsp-trace.inventory-view.v1`, `snapshot`, `view`, `selector`;
- `selection_scope`, `ceiling`, retained `global` claims, and `navigation`;
- `data`, specific to the view;
- for available paginated selections, `page.total`, `offset`, `returned`,
  `next_offset` (null at the end), and `unit`.

Lists use original retained order, not an inferred semantic rank. There is no
fixed cap on the number of roots. Continue until `next_offset` is null:

```sh
lsp-trace census inventory "$FILE" overview --json --limit 2
# Copy snapshot and next_offset from that result:
lsp-trace census inventory "$FILE" overview --json --limit 2 --offset 2 --snapshot "$HASH"
lsp-trace census inventory "$FILE" group "$GROUP" --json --snapshot "$HASH"
lsp-trace census inventory "$FILE" symbol "$ANCHOR" --json --snapshot "$HASH"
lsp-trace census inventory "$FILE" source "$ANCHOR" --json --snapshot "$HASH"
# Explicit source --limit 20 still selects exactly 20 code points (or the remainder):
lsp-trace census inventory "$FILE" source "$ANCHOR" --limit 20 --snapshot "$HASH"
```

For source, offsets count Unicode code points in decoded embedded Body, **not**
UTF-8 bytes, UTF-16 positions or provider line numbers. Concatenating `data.body`
in page order reconstructs the exact embedded string without splitting Unicode
characters. Provider ranges and PositionEncoding remain unchanged in identity
metadata; the reader does not infer a mapping to current source. `data.complete`
is true only when this response includes the entire embedded body, including a
valid zero-length body. A nonzero-offset final response can contain the complete
remaining suffix and have `next_offset: null` while `data.complete` remains false:
earlier body text is not in that response. **Full embedded root body does not mean
the whole source file, dependencies or source corpus.** No additional source is
opened or fetched. The page describes the embedded string, not completeness of
the file, symbol, acquisition or behavior.

## Human display

Human views retain the selected semantic text, limitations, snapshot, global
qualifications and source identity without presenting the full JSON envelope.
The footer reports the exact offset, returned/total count and unit. If more data
remains, `Continue:` gives a command with the same exact selector, snapshot and
selection mode: an explicit limit is preserved, while automatic source mode omits
`--limit`. Otherwise the end of selection is explicit. Proposed-group membership
pages label their anchors as **page only**, not the whole group.

For example, a source view presents the body before supporting identity metadata
(the abbreviated example below omits the later metadata/qualification blocks,
not the actual reader output):

```text
Offline inventory — source
Snapshot: <whole-file SHA256>
Selection scope: exact retained inventory; pages use retained order
Exact selector: <anchor>

Retained source body
Anchor: <anchor>
File: example.go
Availability: embedded
--- BEGIN RETAINED BODY ---
func demo() {
    return "example"
}
--- END RETAINED BODY ---
Complete embedded body in this response: true
```

Normal source newline and tab characters remain newline and tab characters.
Other Unicode controls, format characters (including bidirectional controls), and
Unicode line/paragraph separators are displayed as visible `\uNNNN` or
`\UNNNNNNNN` escapes; for example ESC becomes `\u001b` and carriage return becomes
`\u000d`. The same safety escaping applies to retained prose and metadata. The
source delimiters and, when needed, the separator newline before the closing
delimiter are display additions, not source bytes. Human output is not a
round-trip encoding: a literal backslash-u sequence can look like a displayed
escape. Decode `--json` and concatenate `data.body` pages for exact embedded text.

Navigation commands normally use POSIX single quoting. If a filename or selector
contains control/format characters, its displayed argument uses Bash/Zsh ANSI-C
`$'...'` quoting instead, without printing executable terminal control bytes.
No displayed command is executed by the reader.

## Availability and reference meanings

Only `lsp-trace.retained-workspace-root-manifest.v3` is interpreted. A missing,
null or unsupported mixed manifest produces an explicit unavailable identity;
unsupported formats are never partially interpreted. Within a supported identity,
`body_state` distinguishes `missing`, `null`, and `embedded`. An embedded empty
string remains available, has total/returned zero, and is complete.

`Observation.Basis` and `Observation.Status` describe **lexical attribution**.
They do not determine whether the separately retained RootUnit.Body is available.
An UNKNOWN lexical observation can therefore coexist with an embedded body.

SharedContext, SharedIndex, Seal and GlobalPartition are typed `reference` entries.
`size_bytes` is an integer byte **SIZE**, not source content. Their IDs and sizes
are reported without opening, resolving or authenticating the referenced objects.
The snapshot binds the local file's bytes, not the truth of its claims.

## Refusals and explicit bounds

- Input must be a regular file of at most **64 MiB**; reads use that same bound.
  Opening precedes the regular-file check: this is not a FIFO-safe opening API or
  a guarantee of finite wall-clock time. This presentation change does not alter IO.
- UTF-8 JSON is strictly parsed: malformed/trailing input, duplicate keys at any
  depth, nesting beyond 128 and more than 1,000,000 JSON values fail.
- Group/member identities, member evidence against EvidenceIDs, and member files
  against Explanation.Items are checked. Supported selected source identities
  require Root.NodeID == RootUnit.InputID. Conflicts fail instead of joining
  unrelated claims. This is consistency checking, not authentication.
- Output is buffered and limited to **48 KiB in either format**, including the
  JSON envelope or human headings/navigation, escaping and newline. For explicitly
  sized/list pages, reduce `--limit` if a page is too large. Automatic source pages
  already fit their body to the remaining response budget. If fixed indivisible
  metadata leaves no room even for one code point, the reader fails actionably
  with no stdout instead of emitting a zero-progress continuation. That metadata
  must be inspected separately; a smaller body limit cannot remove it.
  If a single retained field or scope record cannot fit, the view fails explicitly;
  nothing is silently clipped. Scope records are not recursively paginated.
- Invalid arguments, input, selectors, snapshots and output-size refusals emit no
  partial stdout. Writer errors and short writes are returned as command failures;
  a failing external sink may already have accepted some bytes.

No cache, generic query language, semantic regrouping or external backing-object
resolver is provided. Long indivisible metadata is intentionally unsupported.

## Explicitly attach retained comparison evidence (Darwin/Linux)

Standalone `symbol` and `source` views advertise a companion command in human
output and `navigation.inventory_context.argv` in JSON. It carries the exact local
FILE, ANCHOR and snapshot; **STORE is a placeholder**, never an automatically
selected store. Ordinary offline views still open only the inventory file.

Use an executable built from this source, rather than assuming a previously
installed binary has this endpoint. From the repository root, with cached
dependencies and the Go version required by `go.mod`:

```sh
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
go version
mkdir -p /tmp/lsp-trace-navigation-build
go build -o /tmp/lsp-trace-navigation-build/lsp-trace ./cmd/lsp-trace
go version -m /tmp/lsp-trace-navigation-build/lsp-trace
/tmp/lsp-trace-navigation-build/lsp-trace census inventory
```

The final usage response intentionally fails without arguments; verify that it
mentions `census durable inventory-context`. Use that same executable for the
whole journey (or put its directory first on PATH). This does not install or
replace an existing binary. Inspect build information and source revision/dirty
state together; a version string alone does not establish these changes exist.

1. Read `overview`, then a `group`, then `symbol` or `source`, preserving the
   returned snapshot and exact anchor. Read the provisional qualifications.
2. Supply the **exact existing owned store directory**, not its parent publication
   root. It must satisfy the existing canonical/private-store checks. The store
   environment variable and default discovery are not attachment alternatives.
3. Run the advertised command after replacing STORE:

   ```sh
   lsp-trace census durable inventory-context "$FILE" "$ANCHOR" --store "$STORE" --snapshot "$HASH"
   ```

   Both flags are required exactly once, after FILE and ANCHOR. Unknown flags,
   extras, missing/unsupported manifests and changed snapshots are refused.
4. Read the JSON handoff's task identity/status, exact `Binding`, `NodeID`,
   `Qualification`, `Instructions` and `Operations`. `CanSubmit` is always false.
   Operations are argv arrays pinned to the selected store; do not interpolate
   untrusted arguments as shell code. If saving the handoff locally, extract just
   its Binding, for example `jq '.Binding' handoff.json > binding.json`.
5. For implementation navigation, start with `record_dependencies`, sending
   **Binding itself on stdin** (`< binding.json`), not the handoff and not
   `{Binding: ...}`. Each available target carries concrete `record_member` and
   `record_member_info` argv with its exact NodeID, run, task, format and store;
   follow both for source and qualifiers, without filtering relations/member indexes.
   Follow each result's `NextOperation`, keeping Binding on stdin, until that
   section ends. Also read `record_root`, `record_manifest` and the original
   `Assignment.RetainedInstructions`; historical V3 still requires the complete
   shared context. Compact navigation does not waive these reading obligations.
   `record_relations` and `record_members` remain the fallback for broader evidence;
   their `MEMBER_ID` placeholders require exact retained NodeIDs, never names or
   record order. `record_member_relations`, facets and partition remain available
   for claim-critical context. `current_task`, `work` and `record_packet` are
   observations and do not require Binding stdin.

Attachment searches native verified packets in the local inventory's RunID and
requires **exactly one complete manifest match**, not just the same NodeID. Object
key order is ignored, but missing fields, null, array order and numeric values
are preserved (numbers are not rounded through float64; alternate numeric
spellings are conservatively distinct). The current task must be
`Published`/`PUBLISHED` and is rechecked before emitting the buffered handoff.
Missing/ambiguous matches or a changed task fail without partial stdout. The JSON
handoff is at most 48KiB; external sink errors may still accept partial bytes.

An explicit portable inventory copy may attach: its path need not be inside the
store. **This correspondence does not authenticate arbitrary inventory prose,
verify whole published inventory-byte identity, or confer semantic acceptance.**
It is not current-source resolution. No URI is opened and no provider is started.
The handoff performs no backing extraction: existing `record-view`/`record-read`
operations do that later. Those reads spend accounting, including failed or
repeated reads, but never renew a semantic lease. Observe task changes rather
than silently rebasing. No answers or submissions are offered by this route.
Retain source/custody limitations and actual reading coverage; an index or a hash
check does not establish comprehension or completeness.

### Immediate dependencies view

```sh
lsp-trace census durable record-view "$RUN" "$TASK" dependencies - 0 text --store "$STORE" < binding.json
# Use json instead of text for exact machine-readable strings.
```

Only `-` is accepted for this root-only section. `Content` contains `RootNodeID`,
`Coverage`, `Instructions` and `Relations`. Each row retains the entire original
relation and a compact `Target` containing availability, exact identity, retained
status/execution, URI/symbol, source coordinates/encoding/claim ceiling and read
operations. `Unit.Body` is intentionally absent; read member and member-info.
An empty retained body does not imply missing source. Missing/empty target IDs or
absent members yield `UNAVAILABLE_TARGET_MEMBER`, without fabricated operations.
Ambiguous retained member identities fail rather than selecting a first match.

Selection is exactly retained `Kind == CALLS` and `From == root NodeID`, in
original order. Incoming observations can describe that same directed relation
and are included. Repeated observations and identical names with distinct IDs
are not merged. No recursive traversal or name-based resolution occurs.
Unattributed/unbound-origin rows and broader execution evidence remain in the
legacy `relations` / `all-relations` views. A null relation collection remains
null; an empty collection or zero selected rows is **not evidence of no dependencies**.
Nothing upgrades runtime, feature, source-authenticity, completeness or acceptance
claims.

Every final record-view response is at most **32768 bytes**, including assignment,
identities, accounting, qualifications, escaped display and continuation argv.
Large dependency lists use the existing UTF-8 byte pagination without a top-N
cutoff. Follow `NextOperation` unchanged; offsets and `ContentSHA256` bind the
complete original section content, including store- and format-specific argv.
Changing store or format changes that content identity: do not combine pages
across those changes. JSON is lossless; text uses the existing display escaping.
Fixed metadata that cannot fit still fails rather than silently truncating.

This is a presentation-only path over the existing verified, accounted reader.
Every invocation still reads the full shared backing. Measure invocation count,
final response bytes, backing read calls/decoded bytes, accounting deltas and
elapsed time **separately**; counters are not physical disk I/O measurements and
neither lower output volume nor a compact index proves reading/comprehension.

## Focused offline verification

Run from the repository root with the Go version declared in `go.mod` and
required dependencies already cached. These commands do not download dependencies:

```sh
umask 077
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
go test ./internal/inventoryview -p=1 -count=1 -timeout=120s
go test ./cmd/lsp-trace -run '^(TestCensusOfflineInventoryDispatch|TestInventoryContext.*|TestRecordDependencies.*|TestRecordView.*|TestRecordAssignment.*)$' -p=1 -count=1 -timeout=120s
```

An optional read-only smoke accepts no implicit private fixture path:

```sh
INVENTORY_READER_SMOKE_FILE="$FILE" INVENTORY_READER_SMOKE_SHA256="$HASH" \
  go test ./internal/inventoryview -run '^TestInventoryFrozenSmoke$' -v -p=1 -count=1 -timeout=120s
```

It checks every retained group/member through the reader and verifies the original
file hash again. It is a mechanical smoke, not independent semantic or usability
review. The package imports only the standard library and has no platform build
tags; its command adapter is also platform-independent.
