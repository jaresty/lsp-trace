# Platform-specific Go guard

`platformguard` is a standard-library-only, host-independent discovery guard. It
has **zero exceptions**: no grandfather baseline, directory exemptions, test-file
exemption, or allowlist. It reports source mechanisms, not permission to remove
behavior. Platform independence is a primary architectural invariant, governed
by [CONTRIBUTING.md](../CONTRIBUTING.md). Required CI enforcement must not wait for
cleanup: remaining debt should fail visibly, without baselines or allowed failures.
A wired check does not assert that the tree is clean. Native behavioral evidence
is separately required; see [the capability matrix](platform-independence.md).

## Run

From the worktree root:

```sh
go run ./scripts/platformguard .
```

Default discovery invokes `git ls-files -z` at the specified Git worktree root,
then inspects every returned `.go` path regardless of the host's build selection.
There is no recursive filesystem walk. Non-Go artifacts are outside the contract;
there are no directory-based exemptions for tracked Go code. Untracked files,
`.git` contents, external worktrees, and external stores are not traversed. A
tracked source symlink, unreadable/deleted source, or malformed Go file is an
operational error, not an exemption. Source bytes come from the working tree, not
the index blob: staged membership plus current contents is the inventory boundary.

For explicitly selected files (including new, untracked checker files):

```sh
go run ./scripts/platformguard . scripts/platformguard/main.go scripts/platformguard/main_test.go
```

Explicit file arguments **replace** tracked discovery. They are relative to ROOT
unless absolute, must remain inside ROOT, are deduplicated, and do not recursively
expand directories. A directory with a `.go` name is an error. Non-Go arguments are
ignored by the same extension contract. ROOT may use a symlink alias, but source
files and intermediate source directories may not be symlinks. Invoke the default
mode at the Git top level; a Git subdirectory is rejected to avoid partial inventory.

### Output and status

Each finding is one record, sorted by path, numeric line, numeric column, category,
and detail:

```text
path/file.go:12:9 runtime-goos production runtime.GOOS
path/file_test.go:3:1 build-constraint test-review go:build: linux
```

Locations are physical source positions (1-based), not `//line` remappings.
Filename findings use line 1, column 1 because their evidence is the filename.
Tabs and Unicode follow Go token position conventions (byte columns). Output paths
are root-relative with forward slashes. Git's NUL-delimited discovery preserves
spaces/newlines in filenames; output paths are literal, so a newline-bearing path
will span display lines. Consumers requiring arbitrary-path machine framing must
not treat this human-readable format as a NUL-safe interchange schema.

The checker process exits:

- **0**: no findings or operational errors;
- **1**: one or more prohibited findings;
- **2**: operational errors, possibly alongside findings.

Operational diagnostics go to stderr, findings to stdout. A file error does not
stop other files being inspected. Discovery failure prevents an inventory and
returns 2. Output failure also returns 2. `go run` itself usually returns shell
status 1 for either nonzero child status and prints `exit status N`; build a binary
when automation needs the precise 1-versus-2 status:

```sh
go build -o /tmp/platformguard ./scripts/platformguard
/tmp/platformguard .
```

## Detection contract

| Category | Evidence |
| --- | --- |
| `filename-goos` | A Go-recognized `_GOOS` or `_GOOS_GOARCH` filename suffix |
| `filename-goarch` | A Go-recognized `_GOARCH` or `_GOOS_GOARCH` filename suffix |
| `build-constraint` | Known GOOS/GOARCH, `unix`, or `cgo` tags in parsed modern or legacy constraints |
| `runtime-goos`, `runtime-goarch` | AST references bound to the imported `runtime` package's constants |
| `import-xsys-unix`, `import-xsys-windows`, `import-xsys-plan9` | Exact `golang.org/x/sys/{unix,windows,plan9}` import or its subpackage |
| `import-syscall-js` | Exact `syscall/js` import |
| `import-cgo` | `C` pseudo-import or `runtime/cgo` import |

Filename handling follows Go's underscore convention, strips the optional `_test`
component, and considers the name before its first dot. Thus `linux.go` and
`x_unix.go` are not GOOS suffixes, whereas `x_linux.go`, `x_linux_amd64_test.go`, and
`x_linux.extra.go` are detected. The shared known-name data includes Go's reserved
and historical GOOS/GOARCH names, not only the current host or supported dist
pairs. Revisit that data when Go adds/removes recognized names. It is detection
data, not OS-specialized checker implementation. Even Go source normally ignored
because of a leading underscore/dot remains in the content inventory.

Constraints are parsed with `go/build/constraint`, including each line in legacy
multiline constraint groups. The checker inspects every referenced target tag,
including negated tags and tags in contradictory/redundant expressions; it does
not evaluate only the current host or prove satisfiability. A modern constraint
cannot be continued across comment lines; invalid expressions, duplicate modern
directives, invalid legacy terms, and build directives after `package` fail closed.
Legacy terms are validated separately because the standard legacy parser can
convert malformed terms into an `ignore` tag. The checker does not certify
modern/legacy logical equivalence or all build-directive placement conventions.
Custom tags such as `integration` or `race` alone do not select a platform here.

**cgo policy:** cgo is a native-toolchain/capability split, not a GOOS. This guard
intentionally treats `cgo`, `!cgo`, `C`, and `runtime/cgo` as reviewable platform
mechanisms because they select or require native integration. A cgo finding is not
proof of one-OS behavior, and does not justify deleting the native behavior.

Qualified runtime references use AST lexical binding, including renamed imports;
local variables and parameters shadowing the import are not matches. Dot imports
use a synthetic runtime package for name binding, without loading dependencies or
compiling packages. Struct-field keys are distinguished from constant-valued map
keys. If an otherwise unresolved dot-import constant/key cannot be bound with
opaque dependencies, the checker fails closed with an operational diagnostic.
This is not a full package type checker, and unrelated type errors are not certified
or reported as type-check failures. Go syntax errors always fail closed.

Every `_test.go` mechanism is marked **test-review** and currently fails the guard.
Other files are labeled **production** mechanically, not by semantic intent.
A finding in a test may deliberately exercise other platforms; redesign the test
using shared machinery and literal fixtures rather than exempting it. The label
is diagnostic, not permission to retain a platform-specific test implementation.

## Non-findings and blind spots

- Comments and string literals containing `runtime.GOOS`, plain OS names,
  POSIX paths, Windows drive paths, or CI matrix labels are not mechanisms.
  Actual recognized build-directive comments are the exception.
- Portable cross-path lexical fixtures are not automatically platform-specific.
- A generic `syscall` import is **not** sufficient evidence of OS-specific code.
  Neither that import nor other generic APIs prove which native calls occur.
- The explicit platform-import categories are not an exhaustive classification of
  every third-party or standard-library package's supported platforms.
- Arbitrary shell wrappers, scripts, YAML/CI matrices, assembly, non-Go native
  source, dynamic `runtime.Version()`/string-based detection, environment probes,
  reflection, subprocess behavior, and dependency implementations are not analyzed.
- This is syntactic discovery, not a proof of behavioral portability, reachability,
  build equivalence, or compatibility on every platform. It does not follow
  runtime values across files or reconstruct hidden platform decisions.
- Unknown future GOOS/GOARCH tags require shared-data maintenance; they are not
  inferred from arbitrary OS-looking words.

The cleanup report is exhaustive only for this defined mechanism inventory and
tracked-source snapshot. Findings are leads for preserving or replacing behavior
under later review, never automated deletion authority.

## Focused verification

The synthetic tests create temporary files and Git indexes. They cover suffixes,
modern and multiline legacy constraints, runtime bindings and shadowing, platform
imports, portable negatives, physical locations, malformed inputs, deterministic
all-findings output, tracked/untracked separation, and real subprocess exit codes.
No application providers, network access, or repository-wide suites are required.

```sh
env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off \
  GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly \
  go test ./scripts/platformguard \
  -run '^(TestMechanisms|TestPortable|TestFailures|TestTrackedAndStable|TestCLIProcess)$' -count=1
```

Use the same command with `-race` before `./scripts/platformguard` for the focused
race check. This verifies the checker, not the repository's platform cleanup.
