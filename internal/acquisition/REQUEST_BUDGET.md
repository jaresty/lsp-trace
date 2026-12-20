# Shared request-count stopping semantics

`Limits.MaxRequests` is an optional caller-elected budget (`*int`).

- `nil` / omitted `max_requests`: no request-count veto. Attempts are still recorded.
- A nonnegative integer: stop before attempt `budget + 1`. Zero explicitly permits no attempts.
- A negative integer: invalid request. There is no arbitrary maximum elected budget.
- Cancellation is checked before an effect. An attempt counter at `math.MaxInt` stops with `REQUEST_COUNT_OVERFLOW` before increment or effect; this preserves truthful accounting rather than imposing a product quota.

These semantics are shared by the legacy-backed normal, mixed, qualification, and frozen-folder acquisition entries. They do not depend on owner flags or grouping. Execution and deterministic retained-record replay use the same stop predicate. Result validation checks an elected budget only when present, and still checks request identity, before-usage, capture bytes, graph identities, and replay correspondence.

The manifest retains omission rather than inserting 1000. CLI trace/discovery/census and the MCP census builder do not invent a request budget. Explicit seed-manifest budgets remain available. Request construction/runner setup copy the budget value so subsequent caller mutation cannot change a running budget. Semantic seed-binding admission debits only an elected budget.

Results omit an absent budget and serialize an elected integer, including zero. Native graph serialization must be decoded with `graph.DecodeNativeV3` before acquisition validation, as with existing graph-provenance decoding; plain `json.Unmarshal` of `graph.Result` does not reconstruct its seed projection. No authority is serialized or reconstructed. Historical result bytes are not rewritten: an existing serialized numeric budget remains numeric.

## Stage boundary, not acceptance of remaining limits

This patch migrates the acquisition request-count currency only. Remaining automatic stopping conditions include:

- Acquisition node/evidence/path-work limits and their validation ceilings; global or scoped prepare-probe limits; selector/depth bounds; per-response byte/message bounds.
- Manifest-injected acquisition and request timeouts and other numeric defaults. Parent cancellation/deadlines remain enforced; the injected timeout defaults have not been justified or migrated by this stage.
- Session-runtime discovery/source/retention/work/response framing and lifetime limits, including other request accounting at runtime boundaries. The ordinary frozen owner already treats some runtime counters observationally; this patch does not extend that policy to every runtime entry.
- Explicit execution-boundary owners retain their own reservation/ledger contract; changing that contract is not part of this legacy-backed request-count migration.
- Downstream graph/projection/publication limits and custody/review requirements.

Identity matching, source permission checks, spent-owner handling, and actual I/O failures are not optional budgets and are unchanged. Retention of the numeric limits above is an unmigrated gap, not a claim that they satisfy the one-rule stopping goal. No live census or complete-product qualification is established by the offline tests.
