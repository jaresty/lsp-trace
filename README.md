# Experimental census → retained inventory slice

This additive experiment now runs the real two-command workflow. It is
**provisional, not a replacement product or semantic feature inventory**.

```sh
lsp-trace census SCOPE DIRECTORY
lsp-trace inventory read DIRECTORY
lsp-trace inventory read DIRECTORY '{"Index":{"Size":8}}'
lsp-trace inventory read DIRECTORY '{"Export":{}}'
```

Census uses the existing provider discovery/scheduler, records exact result
payloads, stores the existing source/reference objects, and starts the common
inventory owner. Its default roots/depths remain `["."]`, down=1, up=0.
The destination must be new. There is no overwrite or automatic retry.

Read exposes only metadata/index and validated reference export. Export replays
global provider observations; it does **not** validate every source body.
`ContentValidation: DEFERRED_NOT_READ` is intentional. No Describe, review,
grouping, MCP or Trace command is exposed. Source/packet reading is not exposed
in this slice. Non-reference snapshot origins are unsupported.

## Configuration

Use a session-local `XDG_CONFIG_HOME`; the ordinary user configuration is
`$XDG_CONFIG_HOME/lsp-trace/config.toml`. For example, with your own isolated
absolute paths:

```toml
artifact_store = "/absolute/existing/ordinary/store"
default_profile = "go"
[profiles.go]
command = "/Users/schwa/.local/bin/gopls"
```

The store must already exist. Only the normal user TOML selects it; workspace
and explicit provider-file store settings are rejected. No artifact-store flag
exists. Shared provider profile resolution remains the baseline implementation.
Reopening needs the store configuration, not a provider profile or workspace.

## Repeat the acceptance gate

```sh
cd /tmp/lsp-minimal-inventory
MINIMAL_LIVE_GOPLS=/Users/schwa/.local/bin/gopls python3 scripts/check_checkpoint.py
```

This builds offline, verifies local dependency custody, runs the unchanged guard
over every Go file (including untracked/evidence helpers), runs inspected named
tests, executes the real gopls workflow test, and invokes the built CLI in
independent processes through `scripts/workflow_cli.py`. Without the explicit
environment variable, only offline checks run. No downloads or installation.

Both live harnesses create disposable two-function modules outside the candidate,
with isolated config/store/cache. They remove provider configuration, make the
source path unavailable, empty PATH, and verify offline global replay. They
remove/corrupt actual metadata and referenced global objects and require failure
at the correct read boundary. The Go harness additionally observes a successfully
waited provider and joined transport while the snapshot is still acquiring, and
injects a cleanup error through actual acquisition to require failed—not ready.

Generated receipts and the executable are in ignored `evidence/`.
`ADMISSION.tsv` lists exact declarations/files and baseline correspondence;
`ADMISSION.md` explains the adaptations and known excess.

## Storage and cleanup contract

Reserved-name comparison is NFC then lowercase on every platform, **only for
admission comparisons**. This intentionally tightens prior Linux-like acceptance
of mixed-case reserved spellings. Allowed filename bytes/case, object IDs,
digests, URIs and prompt fingerprints are not normalized or rewritten.

Explicit marker checks still use ordinary exact-spelling filesystem lookups.
Case-insensitive string comparison is not a claim that Lstat detects every
filesystem alias. Tests qualify the observed filesystem behavior.

The shared root/object implementation uses standard Go filesystem APIs and
checked owned closes/staging cleanup. It does not promise private UID ownership,
native exact-FD installation, hostile-namespace containment, accounting quotas,
CAS/journal semantics, or crash durability. Snapshot persistence remains the
existing canonical envelope plus same-directory temporary-file rename, now with
checked cleanup. The cooperating CLI writer guard is preserved.

The ordinary provider owner manages one foreground child, not a process tree.
Successful protocol shutdown gets one second of cooperative cleanup grace;
failure/cancellation interrupts immediately. Stop errors and caller cancellation
are propagated before acquisition returns to the common owner.

All runtime evidence so far is one-host evidence. Three-OS qualification,
broader fixtures, hostile-filesystem behavior and any semantic delivery remain
follow-up. No globally minimal implementation claim is made.
