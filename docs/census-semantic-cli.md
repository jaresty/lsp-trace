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
partial JSON output.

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
