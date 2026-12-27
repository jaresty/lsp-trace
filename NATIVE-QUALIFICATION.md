# Native qualification (experimental)

This is qualification wiring, not a claim that hosted Linux, macOS, or Windows
has passed. The workflow has not been pushed or deployed. MCP is excluded. Require
all three `minimal-contracts / native (...)` results through repository policy;
this change does not configure branch protection.

## Same local and CI commands

Prerequisites: Python 3.12+, Git, Go 1.27.4, cached candidate module dependencies,
and installed gopls v0.23.0. Set `MINIMAL_LIVE_GOPLS` to its absolute executable path.
From the candidate checkout, all three operating systems run:

```
python -m unittest discover -s scripts -p test_native_contracts.py -v
python -m unittest discover -s tests/e2e -p "test_*.py" -v
python scripts/check_native_contracts.py
```

The compatibility command `python scripts/check_checkpoint.py` calls the same
owner with the same arguments; it is not another test implementation. The main
owner holds `PACKAGES`, `TEST_NAMES`, `TEST_PATTERN`, and `LIVE_TEST` explicitly;
it does not parse another runner's source. Local commands never install/download.
Hosted prerequisite setup explicitly installs the pinned toolchain/provider and
module dependencies before crossing the offline qualification boundary.

Default mode requires the exact `golang.org/x/tools/gopls v0.23.0` version output,
the instrumented live Go test, and the external CLI workflow. Missing providers,
nonzero exits, absent/extra selected test roots, zero roots, missing package passes,
malformed JSON/events, and any skipped or failed test/subtest fail qualification.

`--offline-only` is a deliberate local partial check: custody, guard, build and
named non-live tests run, but neither live workflow runs. Its status is
`offline-only-passed-NOT-FULL-QUALIFICATION`, never a full pass. An optional local
`--include-untracked-go` flag passes every on-disk Go file to the guard, including
ignored Go; a live result with this flag is labeled development-only, not tracked
qualification. GitHub Actions rejects either flag. No CI case becomes compile-only.

## Custody, target and executable

Default platformguard uses the complete Git-tracked Go set without explicit-file
bypass. A separate disk-versus-index comparison rejects all untracked Go,
including ignored extraction/evidence Go. Stage admitted files and move generated
Go outside the checkout before the final default gate. Source links, replacement
modules/directives, wrong GOMOD and local dependencies escaping the checkout fail.
`go list -deps -test -json` includes the named test consumers.

Build/runtime use GOPROXY=off, GOSUMDB=off, GOTOOLCHAIN=local, GOWORK=off,
GOTELEMETRY=off, GOPACKAGESDRIVER=off, GOFLAGS=-mod=readonly, and GOENV=off.
Inherited GOOS/GOARCH are retained and compared to GOHOSTOS/GOHOSTARCH: mismatches
fail, rather than being silently erased or accepted as cross-compilation.

`tests/e2e/workflow_binary.py` is the single resolver/fresh-build helper. It queries
GOEXE, checks target/host agreement, and chooses the absolute
`evidence/('lsp-trace' + GOEXE)` path outside the evidence run directory. Stale
output is removed before build. The owner ignores inherited binary overrides,
exports its selected `MINIMAL_CLI_BINARY`, and passes it unchanged to the e2e
harness and actors before PATH becomes empty. Direct harness use resolves a native
path unless explicitly given an absolute already-built binary. Suffix unit tests
are contracts, not three-OS runtime qualification.

## Raw evidence and fixture limits

Every runner attempt creates a unique `evidence/native/run-*` directory, including
failed attempts; repeated invocations do not require deleting old evidence. Status
records revision, dirty diff/status, qualification-file hashes, native toolchain,
provider identity, mode, binary digest and selected roots. Numbered command
receipts retain argv, cwd, status, stdout and stderr. CI always uploads
`evidence/native/`, even after failure; the built executable is not uploaded.

The owner launches the real `tests/e2e/workflow_cli.py` with `sys.executable` as a
subprocess. No runpy or subprocess monkeypatch is used. The harness and each actor
use `workflow_receipts.py` to preserve their own raw child stdout/stderr bytes,
stdin when present, argv, cwd and status, including expected failures. The parent's
capture covers only its immediate Python child. Actor receipts are separately
attributable; they are not inferred from a parent's stdout log. Assertions and
actor evidence summaries remain in `workflow/workflow-cli.txt`.

The sole e2e implementation uses isolated disposable Go fixtures outside the
checkout, real census, provider/source-free replay, exact selected bytes, paging,
relationship distinctions, rejection/correction/grouping, and missing/corrupt
object controls. Separate deterministic actor processes read their own packets.
Their claims/approvals are controlled examples, **not genuine semantic acceptance
of arbitrary repositories**, completeness, or arbitrary-LSP support.

Historical native reports in a separate qualification worktree, and earlier
expansion logs, qualify only their recorded artifacts. They are not current
candidate evidence and are not copied or rewritten here. Combined staged/live
qualification is deferred to the parent's final gate; hosted results remain
pending. This consolidation does not run a full suite, race suite, stress test,
provider installation, or another live loop.
