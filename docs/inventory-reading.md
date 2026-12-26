# Reading retained inventory and native evidence

## Common directory inventory

Use the existing common owner, not a published-file or legacy durable reader:

```sh
lsp-trace inventory read DIRECTORY
lsp-trace inventory read DIRECTORY RUN [SELECTION_JSON|-]
```

The second line is usage syntax: copy the real Run and selection from returned
metadata, omitting the optional selection or providing its JSON file/stdin as
appropriate. Follow returned `Page.Next`; a final page for one selection does not
establish whole-run completion. Assignments, responses and browsing use the same
directory. See [inventory-directory-cli.md](inventory-directory-cli.md) for exact
configuration and continuation examples, and
[census-semantic-cli.md](census-semantic-cli.md) for semantic obligations.

Continuation is provider-free. It resolves retained objects from the configured
global artifact store rather than opening source URIs or reacquiring from the
workspace. Missing/corrupt required objects fail. Moving `inventory.json` without
its referenced objects is not evidence portability. Directory operations retain
the common writer guard and exact task/revision checks; they are not a separate
read-only storage implementation.

## Saved native Trace inspection

With the global artifact store configured in the normal user TOML:

```sh
lsp-trace inspect saved-native.json --json
lsp-trace render saved-native.json --format tree
```

Saved native inspection is offline: it needs neither a selected provider nor the
source workspace. The output is derived from retained native evidence, not an
exact copy of the saved parent or proof of runtime behavior. Trace's
`INDEPENDENT_ROOTS_V1` / `REQUEST_SCOPE_V1` intent remains distinct from Census's
`CENSUS_FRONTIERS_V1` / `CENSUS_EVIDENCE_V1` intent.

Native selected-source reading binds each requested binding and observation to an
admitted manifest and parent. Caller-authored source identities cannot replace
those selections. Semantic validation checks retained protocol evidence; reading
selected bodies additionally requires their exact retained source objects. No
current-workspace fallback, compatibility conversion or provider acquisition is
permitted. Selecting one source does not imply that other sources were read.

## Interpretation and coverage

Read the complete selected assignment and root, then all context critical to the
claim. Preserve exact parent/manifest/source identity, ranges and position encoding.
Distinguish observed-empty evidence, unavailable content and content not selected
or not yet read. Disclose actual coverage and unread limitations.

Source bytes and structural relations do not establish feature identity, consumer
purpose, authenticated analyzed-source identity, independent semantic review or
completeness. Hash verification establishes byte correspondence, not comprehension.
Descriptions remain provisional; absence inference is prohibited when evidence is
incomplete. A source/body read is not a whole-inventory acceptance decision.

Legacy published-file inventory reading and durable consumer/record operations
are discontinued. No historical inventory or store is migrated or advanced by
these commands. Old route and flag recipes are intentionally not advertised.
Native post-traversal capture no longer rejects valid sources solely for the old
file-count, per-file or aggregate capture caps; this is not a claim that every
reachable Trace/runtime resource policy has been removed.

Capture assumes a trusted local workspace of ordinary regular files. Shared
standard-library `os.Root` access enforces its documented containment and permits
contained symlinks. Pre-open and handle checks reject observed nonregular files
and detect ordinary identity changes; hashes bind the actual bytes read. These
checks are not atomic no-follow, protection against malicious concurrent
replacement, or a stable filesystem snapshot. Cancellation is checked before open,
between reads and after reading, but cannot interrupt a blocked open or filesystem
syscall. In particular, prompt cancellation and nonblocking opening are not
promised if a regular file is concurrently replaced by a FIFO.
