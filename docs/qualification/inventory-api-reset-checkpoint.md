# Inventory implementation checkpoint before API reset

This local WIP checkpoint preserves the combined implementation before the proposed common API/privacy-custody reset. It is not release acceptance or a claim that the reset is implemented.

## Preserved work

- Optional request-budget representation and coordinated fixtures/schemas; optional budgets are intermediate work, not the final product design.
- Caller-cancellable enumeration, acquisition/preparation and publication verification on the inspected paths.
- Removal of inspected cleanup and handoff lock cutoffs, preserving exact transitions and interruption reporting.
- Common captured-folder handoff for inspected Darwin indexed and prepared routes.
- Linux arm64/amd64 build repair and shared binding validation; a portable selector test.

## Bounded checkpoint verification

Offline checks used GOPROXY=off, GOSUMDB=off, GOTOOLCHAIN=local, GOWORK=off, GOTELEMETRY=off and GORACE unset.

Passing selections included request-budget checks (22 top-level tests), scoped preflight (3), full scopejob (56 passing top-level tests, one metadata-probe skip), context/lifetime units (32), publication/context checks (19), controlled common/prepared handoff (7), context/ownership race checks (12), and common/prepared race checks (3). Subtests also passed. Both tests retaining historical RED names now pass.

Formatting of the 177 candidate Go files, diff whitespace checks, CLI/MCP compile-only checks and shell syntax checks passed. The Linux build script passed affected-package test compilation and CLI/MCP builds for arm64 and amd64; no Linux binary was executed. These counts describe bounded selections, not coverage percentages or a full-repository pass.

## Known limitations

- Linux common-evidence replay remains explicitly unsupported; compilation is not runtime parity.
- Windows builds remain unresolved because of missing preparation types and commit/capability mechanisms; not requalified during checkpoint preparation.
- Numeric quotas and later semantic timers remain unfinished work.
- Historical interoperability, unselected tests and the full prepared matrix are unqualified.
- The previously reported foundation Gonum contract failure was not rerun in this checkpoint gate.
- Controlled reviewer tests establish protocol behavior, not independent semantic acceptance or newly delivered inventory coverage.
- Earlier stage documents describe their own verification boundaries. Their Linux undefined-prefix compile failure is superseded by the build repair, not by runtime qualification.

No live acquisition, installation or push is part of this checkpoint. Existing evidence artifacts remain outside Git. The next API design must be derived from the product goal rather than treating this checkpoint's machinery as a compatibility requirement.
