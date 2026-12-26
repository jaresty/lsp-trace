# Portable provider replay fixtures

`inventory-provider-posix-record.json` and `inventory-provider-drive-record.json`
are synthetic retained records, not production captures or Windows execution
qualification. Both describe the same small Unicode Go document at their own
recorded address (`/portable-provider` or `C:\portable-provider`).

The deterministic `portableProviderRecord` test helper in
`internal/acquisition/provider/portable_replay_test.go` constructs these records
from the existing controlled document model. Discovery responses are produced
for the exact recorded URI and positions; the shared discovery engine and real
mixed scheduler derive the discovery, operations and graph. Request-dependent
controlled responses preserve two identical A-to-B calls. No sealed record is
relabeled or repaired by string substitution. `TestPortableRetainedProviderRecord`
regenerates both in memory and compares their complete serialized bytes to these
files before checking retained replay without source bodies.

The provider replay boundary accepts only `censusacquisition.RetainedDiscovery`
data. It binds its own supplier/client internally, verifies ordered exact request
consumption, and invokes the existing lexical discovery engine. Content hashes,
lengths, protocol bytes, namespace, explicit policies and semantic correspondence
remain checked by provider record/retained validation. The exported live discovery
adapter still performs host canonical-absolute-root admission before dispatch;
retained data is never authority to access a local path.

`TestPortableProviderReplayCLI` builds the current dev CLI and runs:

```
lsp-trace inspect INVENTORY callers B --file main.go
lsp-trace inspect INVENTORY callees A --file main.go
lsp-trace inventory read INVENTORY RUN SELECTION
```

The existing offline relationship fixture publishes retained objects, deletes
all source bodies, and configures an unusable provider. The process checks both
root families and exact JSON identity; relative file matching uses shared lexical
retained comparison rather than host `filepath.Rel`. Human output displays URI
paths, not rewritten retained IDs. Inventory bytes must remain unchanged.

Run the named tests with the repository's offline Go environment. These tests
exercise both spelling families on whichever host runs them; a macOS pass is not
proof of Windows runtime execution. Native Windows CI remains a separate
qualification. No platform-specific implementation or build-tag test variants
are required.
