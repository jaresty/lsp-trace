# Read a standalone published inventory offline

This reader opens **one local inventory file only**. It does not create a census,
open a durable store, contact an owner/provider, read source URIs, fetch support
objects, or write the inventory. No current-workspace setup is required.

It accepts exactly `lsp-trace.ordinary-discovery-inventory.v1`. It presents retained
claims, not a new semantic analysis, authenticated review, accepted inventory,
runtime call graph, completeness finding, or proof of current source authenticity.
Every successful view includes the global ceiling and retained publication fields.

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
supporting metadata. `--json` emits the unchanged machine-readable JSON envelope;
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

## Focused offline verification

Run from the repository root with the Go version declared in `go.mod` and
required dependencies already cached. These commands do not download dependencies:

```sh
umask 077
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
go test ./internal/inventoryview -p=1 -count=1 -timeout=120s
go test ./cmd/lsp-trace -run '^TestCensusOfflineInventoryDispatch$' -p=1 -count=1 -timeout=120s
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
