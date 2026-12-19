# Synthetic description-review fixture

`mixed-collection.json` is a deterministic, repository-owned synthetic fixture:

- SHA-256: `ff57d28796109713b5d234ad905fcadd725a64a065db10bbf8894a0504aee748`
- Length: 147811 bytes (canonical JSON plus LF).
- Two independent roots: `file:///synthetic/description-review/a.go` and `b.go`.
- Source, wire payloads, frame metadata, session identity and operation responses are invented from safe literals. No historical/private artifact, provider, LSP process, network, or actual execution receipt supplies any bytes.

The tagged test-only producer uses `DiscoveryAdapter.Discover`, `planWorkspace`, `AcquireMixedWithBoundary`, and the existing private projection serializer. It records synthetic exchanges and reuse/local-use accounting, then requires the actual `OpenMixedSeal` canonical/schema/digest/denominator/replay checks to pass before writing. These are self-consistent supplied bytes, **not provider authentication, an analyzed revision, live capabilities, actual provider execution, accepted features, or genuine semantic review**. The synthetic `LSP_SUPPLIED` and native-attempt fields describe the invented scenario only.

The ordinary CLI tests read this file, compute its exact pin digest/length, copy it into private temporary input, and use actual `start-retained` admission. They do not generate repository files or depend on `LSP_TRACE_RETAINED_REFERENCE_CASE`. The optional historical pinned-capture tests remain separate.

## Regeneration

From the repository root, deliberately run:

```sh
env GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off \
  go test -tags fixturegen ./internal/censusacquisition \
  -run '^TestGenerateDescriptionReviewFixture$' -count=1 -v \
  -args -description-fixture-output "$PWD/cmd/lsp-trace/testdata/description-review/mixed-collection.json"
```

The explicit output argument is mandatory. The generator is excluded from ordinary builds/tests; the output's parent must already exist. To check determinism without overwriting the repository fixture, supply a temporary output filename and compare it with `cmp`.

## Offline lifecycle verification

```sh
env -u LSP_TRACE_RETAINED_REFERENCE_CASE \
  GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off \
  go test ./cmd/lsp-trace \
  -run '^TestDescriptionReview(CLIFreshRevision|CLIProcesses)$' -count=1 -v
```

Both tests must PASS, not SKIP. They preserve rejection, identical-byte and changed revisions, exact candidates, approval, stale/duplicate refusal, noncursor selection and interleaved records. Native advertised task/work `record_packet` operations are executed after author submission, with original reviewer identity/contract and exact candidate bytes checked. Judgments remain scripted transport/custody qualification, not semantic acceptance.
