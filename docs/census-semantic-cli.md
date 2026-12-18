# Native census semantic I/O

After `lsp-trace census FOLDER` returns a pending semantic task, use the exact
`packet` and `answer` argv arrays in `Contract.Operations`. They include the run,
task, and store selection. No Python decoder, numbered state files, or adapter
construction is required.

```sh
lsp-trace census durable packet RUN_ID TASK_ID --publication-root STORE_PARENT
lsp-trace census durable answer RUN_ID TASK_ID --publication-root STORE_PARENT < answer.json
```

`packet` fetches all input pages internally and prints one complete JSON value.
It checks run/task/artifact identity, offsets, total length, and the advertised
input digest when present, before printing. It does not resume at a previously
read offset: each invocation returns the complete packet. Reads remain accounted
by the existing store. A failed page read stops the command without retry or
partial JSON output. A final exact pending-task/input observation follows assembly;
this is not a lease preventing a subsequent transition.

## Bounded aggregate reading

Pending **GroupDecision** and **Reviewer** tasks advertise `aggregate_view`.
Execute its argv unchanged, then follow each response's `NextOperation`:

```text
lsp-trace census durable aggregate-view RUN TASK INPUT_SHA256 - 0 --store STORE
```

The initial `-` requests the representation fingerprint; subsequent operations
pin it explicitly. Each JSON response is at most 32,768 bytes including newline.
Decode `Content` as a JSON string and concatenate in offset order without added
separators. Offsets and `Total` count original UTF-8 representation bytes, not
JSON escape characters. Read all pages, including the complete dictionaries,
schemas, prompt references and data; a page may split a JSON token. `Next == Total`
means transport coverage only, never comprehension or semantic completion.

The `lsp-trace.aggregate-readable.v1` representation contains its grammar.
Zero-based dictionary references retain repeated identifiers, ordered schemas
retain object keys, and tagged containers distinguish arrays from objects and
literals. A `prompts` entry restores the named evidence record's empty prompt
placeholder using its exact prefix plus ordered compact Go-escaped JSON of that
record's `MixedTrace`. Factoring happens only after exact suffix equality.
Unique prose and source remain visible JSON strings. Before delivery, the CLI
reconstructs the original input and requires byte-for-byte equality. Duplicate
keys and unsupported noncanonical serialization are refused, not normalized.
Both the original JSON and the encoded representation have a 256-level nesting
guard. Tagging adds nesting: for example, 127 nested arrays around a scalar fit,
while 128 do not. This is not a promise to support original inputs 256 levels deep.
The original `packet` operation remains available.

Each page reassembles the **whole input using native accounted reads**; this
first implementation is not a cache or an accounting/performance optimization.
`InputSHA256`, `InputBytes`, `RepresentationSHA256`, run and exact task ID bind
the presentation. A stale task, wrong pin or canceled read is refused without
submission. Output contains retained untrusted text, not executable instructions.
Publication, acceptance and source-authentication qualifications are unchanged.
No Python process, model service, external preparation script or acquisition is
required. This endpoint is unavailable for Describe and terminal tasks.

For **Describe**, `answer.json` contains the caller-authored semantic v2 object:
`verdict`, `target_role`, `consumer_need`, `provided_behavior`,
`boundary_contribution`, and `limitations` (plus supported optional fields).
The CLI validates and canonicalizes that object, wraps it with the supplied
adapter envelope, and includes the exact task's route header when required.
It does not write semantic content or infer consumers.

For **GroupDecision** and **Reviewer**, provide the task's decision JSON directly,
including its exact predecessor revision. The CLI passes it unchanged to the
existing validator. Review remains a separate task; this command does not make
same-thread review independent.

`answer` returns the successor task with its own `packet` and `answer` operations.
Retain that response or retrieve the current task with `census durable task RUN_ID`;
always bind an answer to the task whose evidence was read. The exact task ID is
mandatory. Stale task IDs are refused; there is no automatic substitution with
the current task and no automatic retry after an uncertain submission.

The low-level `read` and `submit` operations remain available. `packet` and
`answer` use the same durable read and submit implementation, not a second
acquisition, validation, or publication policy.
