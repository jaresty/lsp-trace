# Slice 12 — frozen exact-capture refactoring plan

Baseline: experiment/minimal-inventory at f725109c0fbc12901ada7943c5e284d8a071e319, initially clean. Sole writer; parent owns independent acceptance, ledger, commit and push. Source plan: ROOT 01a1070d-1392-7797-8214-2c7836f6d572, agent a82e7e76-dfb3-459. This plan is prospective; it is not a test receipt.

## Contract

1. Extend census.ProjectCaptureReference with attempt-level call observations, including exact originating query occurrence, attempt locator/outcome/error/stop/raw shape and relationship references. Extract the existing Preparation/Component/Item/result-path attribution into a shared helper; no native/name/containment identity joins. Preserve malformed wrapper/query/endpoint qualification, independently valid endpoints beside bad individual sites, and independent directions.
2. Replace refactoring's legacy Outcome/Open/GroupingInput path with the shared capture projection. Canonical qualified selected-source function/method subjects form candidates; selected-file eligibility is not inventory seed-root eligibility. Preserve every occurrence and distinct extent without choosing conflicting extents. Support-only subjects may be neighbors, never candidates. Empty/null/absent/failed/partial/contradictory states remain distinct. Preserve unweighted Jaccard >= 0.5, >= 2 shared neighbors, connected families and missing gaps. Only completed captures score.
3. Version the report and policy. Bind canonical JSON with zero Revision using sourceobject.Identity digest and length. Strictly reject unknown/duplicate interpreted keys and incompatible old inputs. RevalidateReport freshly recomputes the entire exact-reference report. Optional structure is explicitly supplied capture-community context, same exact capture, freshly validated, unique candidate membership; never implicitly derive a partition.
4. CLI reads capture.json once for its exact reference. Add refactor read REPORT_JSON --occurrence TOKEN [--after TOKEN] [--size N]. Only reported candidate/neighbor occurrences can be read. Freshly revalidate the report, infer role from validated evidence, then use a factored ReadCaptureReadingReference shared pager. Preserve source metadata, size-independent cursor identity, cancellation, strict digest/length and pinned local Git source; no mutable-manifest/workspace/network fallback.
5. Keep report-content StartTriage/Read workflow, coordination, fences, retry, persistence and dispositions unchanged. Strictly admit only new self-bound completed reports. Do not rewrite historical reports/jobs. No slice13 independent review here.

All output retains authority=0, accepted=false, completeness=UNKNOWN, absence=PROHIBITED, ANALYZED_VERSION_UNVERIFIED; source readability is not provider availability or custody authentication.

## Authorized files

Production: census/capture_reference.go, capture_relationships_decode.go, capture_reading.go; refactoring/model.go, analyze.go, comparisons.go (terminal gate only), triage.go (strict admission only), new report.go; cmd/lsp-trace/refactoring.go. Minimal colocated helpers/tests permitted. main.go only for a demonstrated routing blocker. No inventory, acquisition, numerical kernel, shared coordination or parent ledger changes.

## Verification

Retain baseline and meaningful first REDs; focused GREEN and race checks; affected packages in bounded disjoint cases (<5m per command), not broad inventory suites. Genuine controlled capture/Git fixtures, no legacy fake carriers. Cover candidate/support reading, independent availability directions, ambiguous/contradictory evidence, invalid sites versus endpoints, manifest independence, missing Git/object, stale/foreign token/cursor, cancellation, conflicting extents, existing comparison math, optional structure match/mismatch/tamper/membership, triage claim/read/submit/retry and legacy refusal without rewriting jobs. Report whitespace may vary; original retained raw-result differences must remain bound.

Offline environment: unset GORACE GOOS GOARCH MINIMAL_LIVE_GOPLS; GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly.

Use unique /private/tmp/lsp-slice12.XXXXXX for command logs and HANDOFF/PROCESS with failures, coverage, file fingerprints and binary identity. No agents, network, live/MCP, installation, worktrees, config/history/jobs mutation, staging, commits or pushes. Isolated fixture Git commits only. Stop and name the exact blocker if required work exceeds ownership; otherwise complete the connected path.
