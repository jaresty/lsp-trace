# Foreground direct-child lifecycle

The supported provider contract is **FOREGROUND_DIRECT_CHILD_ONLY**. A provider
must remain foreground and manage its own descendants. lsp-trace owns the exact
`os.Process` returned by its `exec.CommandContext` start, its parent-side pipes,
and its reader/Wait joins. This is not process-tree containment and does not
promise cleanup after the parent crashes or is terminated by the operating system.

## Lifecycle

- Pre-canceled contexts refuse before launch. Existing caller deadlines and
  explicit budgets remain authoritative; zero work deadlines mean no deadline.
- Normal managed shutdown retains the LSP shutdown/exit exchange, then closes
  stdin for cooperative exit. `Teardown` uses the established configured grace.
- Cancellation and forced resource retirement kill the exact directly owned child,
  close owned pipes to release blocked IO, and join the single Wait and stderr
  reader. The transport owner closes and joins its protocol readers separately.
- `Close` is immediate resource retirement, not another grace period after an
  expired caller deadline. `Stop`/`Teardown`/`Close` are repeat-safe.
- `server.Stop(grace)` retains its explicit caller-provided grace semantics,
  including immediate cleanup for `Stop(0)`; that is not a work deadline.
- Bounded diagnostic retention is independent of lifetime. Normal cooperative
  exit joins final stderr before returning. Forced closure can truncate pending
  diagnostics and is reported as forced rather than successful graceful shutdown.
- `StartWithStdout` retains its caller-writer contract: Go cannot preempt arbitrary
  code blocked inside a caller's `Write`. Such writers must cooperate with their
  owner; `WaitDelay` is not a guarantee for arbitrary blocking Go callbacks.

Both stdin endpoints are explicitly owned, including pre-start allocation rollback.
First stdin-close, diagnostic-read/close and non-benign kill errors are retained.
The legacy JSON-RPC connection exposes `Done`; all current `server.Start` CLI consumers
stop/close first and join that exact reader before retiring trace output.

Managed teardown exposes `DirectChildJoined`, `StderrJoined` and `Forced`. Lifecycle
completion distinguishes foreground-owned retirement, checked containment, and explicit
no-OS-process fixtures. Foreground completion requires the owned join, reap, closed
resources and observed reader/stderr outcomes; neither a bare reap nor an assumed
stderr drain is sufficient. Compatibility census
records remain `NotChecked`: neither zero-valued members nor a successful direct
reap is proof of an empty process group. Controlled io.Pipe-only fixtures retain
separate, explicit evidence that they created no OS process.

## Signals — deliberate compatibility change

CLI entrypoints register **only `os.Interrupt`**, where the OS supports its delivery.
Caller-context cancellation and protocol shutdown remain supported. The previous
graceful SIGTERM promise is retired: **SIGTERM uses OS-default behavior and has no
application cleanup guarantee**. There is no numeric SIGTERM alias, all-signal
subscription, or platform-specific signal dispatcher. Windows callers should use
context/protocol shutdown rather than relying on Unix signal delivery.

Cancellation cannot undo completed IO, retract output already delivered, or release
persistent admission locks through invented crash-recovery behavior. Configured
storage accounting, privacy/CAS contracts and O_EXCL inventory admission are unchanged.

## Compatibility boundaries

The Darwin-named constructor has been removed after its current test callers were
migrated. The historical evidence spelling remains data compatibility only, not a
Darwin supervisor. No
process groups, PID rediscovery, `/proc`, or `ps` participate in current launch or
cleanup. Legacy V1 census/export policy records remain accounting/decoder data;
they do not install an OS backend or establish descendant custody.

Cross-compilation demonstrates build compatibility only. Native Linux and Windows
execution, hosted CI qualification, and arbitrary provider behavior require their
own evidence; a host test or a controlled fixture cannot establish them.
