# Reading the Darwin first-acquire qualification receipt

`TestHostedRetainedOrdinaryOriginalsAcrossFiles` builds the same CLI sources on Darwin with `lsp_trace_retained_stage`. Only the first advertised acquire gets a qualification descriptor. The parent binds a fresh random 32-byte challenge to an unlinked, mode-0600 file. Before provider startup the acquisition child consumes the binding switch and validates an owned, close-on-exec duplicate: type, ownership, unlink count, permissions, size, access mode, and the challenge bound to the parent-held device/inode. It writes only through that handle, never through a remembered descriptor number. A missing or mismatched recipient receives no observation. Its outer PID/Wait/exit receipt and original success gate still apply. The child returns two fixed bytes at a retained-batch return boundary; neither a write failure nor a missing receipt can make the acquire pass. There is no second acquire, store traversal, status call, added funding or deadline extension for diagnosis. Untagged binaries have no writer. The diagnostic is not a provider qualification, evidence of cleanup, or an authorization to retry.

| `retained_batch` | What the owner observed on that attempt |
| --- | --- |
| `unobserved` | No usable complete record. Includes failures before entering the retained batch, interruption before return, and diagnostic channel failure. Not proof of no launch. |
| `input-refused` | Retained batch rejected its inputs or parent claim before calling funded discovery Execute. |
| `execute-before-query-callback/<stage>` | Execute returned an error without entering the synchronous retained query callback. Does not distinguish all preflight, launch and readiness failures. |
| `execute-query-callback-entered/<stage>` | The callback ran, but its query function did not return nil. No claim about which individual LSP method succeeded. |
| `execute-after-queries-returned/<stage>` | The query function returned nil, but Execute returned an error. Nil does not mean all families were observed. |
| `discovery-completion-refused` | Execute returned nil; the existing funded discovery Complete returned an error. |
| `retained-materialization-refused` | Both returned nil; collecting, checking or transferring the retained batch then failed. |
| `batch-result-returned` | A retained result was returned to the caller. This does not prove durable parent completion or preparation. If the child exits successfully the existing owner-view and original-byte assertions still decide success. |

`<stage>` is the existing validated private discovery refusal enum, or `refusal-unavailable` if none was conveyed. `unknown` is a real enum value, not a process observation. No stage reports provider stderr, paths, environment, requests, responses or inferred cleanup. On failure `public_status` projects only the existing recognized public refusal status from bounded stderr. The original public refusal contract is unchanged.

Mock-only regression (Darwin, installed Go 1.27.4 and prepopulated offline caches): `go test -tags=lsp_trace_retained_native ./cmd/lsp-trace -run '^(TestRetainedFirstAcquireStageMock|TestRetainedQualificationClosedProjection)$' -count=1 -timeout=2m`. This selector does not invoke a real provider or the hosted qualification root.
