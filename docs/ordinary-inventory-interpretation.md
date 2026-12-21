# Historical interpretation of an ordinary inventory run

**Superseded workflow:** cleanup batches 1–2 retired the preview, ordinary owner
and connected folder producer discussed below. The source-bounded account at
`5aaadfdad` is historical, including its retirement recommendation; it does not
instruct current callers to retain or invoke those routes. See
`census-owned-command.md` for the current boundary.

Running ordinary inventory authorizes the current LLM and its subagents to interpret that run’s results. They need no second approval of the exact bytes to do so. The handoff must still verify integrity and bind the interpreter’s inputs to the originating run; a valid artifact from another run is not a substitute.

This authorization does not extend to external recipients, acceptance of a proposed feature inventory, or publication. The contract is host-neutral: the CLI need not discover an LLM or push data into a particular agent session. Authorization defines what the caller may interpret, not whether the default command already exposes interpretation-ready inputs.

## Why the private preview stays (source at `5aaadfdad`)

- **Ordinary `census .`:** Without a caller FD or durable caller override, `cmd/lsp-trace/census_runner.go` dispatches to `runCensusOwnerStart`. The supported ordinary gopls profile creates a retained acquisition job. `CompleteRetainedAcquisition` (`internal/applicationinventory/durable_retained_commit.go`) commits a prefix and leaves the job `PARTIAL`. In `cmd/lsp-trace/census_owned_inventory.go`, `censusOwnerStatus` returns from the retained-schema branch before the semantic `task` branch. After acquisition, funded inspection can reopen originals; it does not issue an interpreter task. The `--interpreter` and `--reviewer` values are declared identities, not recipients.
- **Connected folder caller:** `TestCensusFolderGoHost` and `TestCensusFolderManagedHostProcess` (`cmd/lsp-trace/census_folder_{go_host,caller}_test.go`) exercise a real command child and socket. The positive route supplies `LSP_TRACE_CALLER_FD=3`, not `--caller-host`; the latter is a separate catalog/config route. `serveFolderCallerFixture` binds frames and authors scripted replies. The no-connection case tests owner start, not semantic delivery. This socket fixture is not evidence that an ordinary caller can obtain the same inputs from the default retained job.
- **Stored tasks and retained reads:** `TestCensusHistoricalDurableInventoryProcesses` (`cmd/lsp-trace/census_durable_inventory_test.go`) pages task artifacts and submits controlled replies for an already task-producing historical fixture. `TestHostedRetainedOrdinaryOriginalsAcrossFiles` (`cmd/lsp-trace/census_retained_native_qualification_test.go`) follows advertised acquire/status/inspection commands and checks run identity, prefix lineage and exact original bytes. Neither observation proves that the default job handed those bytes to the calling interpreter.

Retire `--private-inventory-scope-preview` only after a default-run consumer can record the same run’s verified interpreter inputs without separate consent. Preserve or explicitly replace the drift refusals and nonspending fresh preview in `cmd/lsp-trace/census_terminal_preview_repair_private_test.go`, and the receipt-driven nonspending advance in `cmd/lsp-trace/census_cohort_observation_private_test.go`. A simulated task, a connected caller substituted for the default, or publication of a fixture report is not that witness.
