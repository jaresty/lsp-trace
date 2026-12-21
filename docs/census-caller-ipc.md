# Folder census caller IPC — retired

The ordinary/folder inventory controller and its inherited UNIX-stream caller
protocol have been removed. `LSP_TRACE_CALLER_FD` and `LSP_TRACE_CENSUS_CALLER`
do not activate a folder inventory creation route. Bare/positional `census` and
`--durable-describe` creation reject before provider or store effects.

The former hello/message/reply DTOs, framing, caller service loop, folder request
builder and controller grant handoff had no independent retained production
caller after creation retirement; none was kept as a compatibility wrapper.
The controller-exclusive process/socket fixtures were removed with them.

Use the separate snapshot-native `inventory source-start`, `read`, `submit` and
`cancel` contracts for inventory. This is a different workflow, not an automatic
migration or reinterpretation of the removed IPC protocol. Existing durable
read/submit operations and the private source/host owner remain separate later
cleanup families; they do not restore this folder IPC entry.

The earlier IPC implementation and qualification account are retained in Git
history. See `qualification/inventory-cleanup-checkpoint.md` for this removal's
bounded verification and remaining dependencies.
