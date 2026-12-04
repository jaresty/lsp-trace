# Darwin-2/3 execution evidence

The two matrix rows do not wait for each other. After the existing checkout, package validation and compiler-context checks each prepares and validates the two logical plans in its own store (`authority/darwin-{2,3}`). This duplicates native CLI listing/build work. Darwin-2 remains the canonical inventory authority; Darwin-3's observations must agree semantically (revision, compiler context, selected source digests and exact rows), not byte-for-byte on host-local raw receipts. Both jobs revalidate selected files after the last command. Ordinary invocation IDs stay scoped to their logical shard. No packages change inventory owners.

`sequence.jsonl` records dispatch before calling the capture routine and return after it finishes. It is not inferred from the order of files in a directory. Only a complete producer emits the final binding. Quarantined capture stops subsequent launches and prevents final binding. The aggregate uses the current run's upload IDs exported by the two matrix rows, not names selected from past runs. Missing/identical IDs, failed downloads, stale attempt metadata, disagreement and unjoined execution cannot qualify. This relies on GitHub's workflow, matrix and artifact service as the trust boundary; it is not remote attestation, a proof of descendant cleanup or protection against a malicious workflow. Local fixtures exercise capture and joining, not the hosted transport.

## Skip policy at the base revision

`reconcile_invocation` and `test_go_examples_fuzz_seeds_and_explicit_skip` accept one explicit run followed by one skip terminal for a batched root. A missing run or terminal is an error. `summarize_manifest` retains skips and their explanations; the strict required-test postchecks have separate pass/no-skip gates. The assignment join reports selected pass count and the identity of each skip, not a pass for each dispatched root. No new name-based waiver is introduced.

Both retained runs (47361809262 and 47284830926) reported the same reasons in their CLI invocation JSONL. The following is evidence, **not** an allowlist:

| Root(s) | Reason emitted by the test |
|---|---|
| `TestApplicationOriginalFailureProvider`, `TestHostApplicationBindingPublishChild`, `TestHostApplicationBindingReadChild`, `TestHostApplicationOwnedServer` | Controlled child only |
| `TestHostProductCLIOwnedServer` | Controlled stdio child only |
| `TestCensusDurableInputChild` | Subprocess only |
| `TestCensusPrivateConfigIOWorker`, `TestInventoryOwnedLSPProcessPrivate` | Owned subprocess only |
| `TestCohortOriginalPublicationObservationPrivate` | Explicit original report path required |
| `TestQualifiedSerialization114RealCanonical`, `TestQualifiedSerialization114RealInitialize`, `TestQualifiedSerialization114RealStore` | Opt-in pinned real fixture absent; standing self-contained guards are separate |
| `TestAutomaticDiscoveryRetainedSeedReplayQualification` | Opt-in discovery replay not enabled; skip reports blocked seed-file admission |
| `TestRealCSharpLSSiblingCorrespondence` | Real C# server, workspace and location not configured |

These observations do not establish that an indirect child, real fixture or provider was exercised. Reproduce the offline producer and archive checks with `python3 scripts/test-darwin-execution.py` and `python3 scripts/test-darwin-assignment.py /tmp/model-{47361809262,47284830926}`. The archive adapter supplies test-only runner attribution; it is not producer evidence.
