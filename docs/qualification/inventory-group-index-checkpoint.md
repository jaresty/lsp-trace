# Paged group discovery checkpoint

`GroupIndex` is an additive exclusive read selection: approved group headers,
member bindings and unassigned bindings form a flat row stream. Every member
carries its group ID. Bindings feed `Reviewed` without aggregate Grouping reads.
Existing grouping replay determines staleness; stale membership is suppressed,
not exposed as current. Full-state, mode-specific continuations reject changes.
Discovery issues no next task and does not change CLI writer admission.

## Verification

Parent inspected production changes, all new tests and README changes, reran
focused GroupIndex/Reviewed API and CLI tests, built a separate binary, and ran
the full inventory suite offline (passed, 3.362s). Tests cover multiple groups,
a 39-member group, varying row sizes, exact binding follow-through, corrections,
unassigned results, stale/invalid cursors, duplicate/reopen stability, isolation,
payload exclusion and production CLI writer admission. Existing vet diagnostics
for unkeyed literals in unchanged tests remain unresolved.

Fresh consumer 5fde2d43-7477-4ec used only supported GroupIndex and Reviewed reads:
seven two-row discovery pages, then two artifact-input-loading descriptions.
Thirteen rows contained five group headers and eight uniquely mapped members.
Revision and last-approved grouping identity remained stable. Pages 2 through 7
began with member rows; explicit group IDs preserved cross-page association.
No aggregate Grouping, deep Evidence, source checkout, historical feedback,
acquisition or storage restoration was used. No failures or retries occurred.

Native discovery page sizes: 2743, 2756, 2936, 2752, 2761, 2755, 2507 bytes;
total 19210. Reviewed responses: 7731 and 8115 bytes. Nine calls returned 35056
encoded bytes altogether. Both complete decoded descriptions (2909 and 3196 bytes)
and source locators were read; bindings, lengths and digests were checked.
The consumer distinguished the forwarding adapter from the richer loader based
on retained descriptions, not independent source verification.

## Limits

This is a bounded consumer exercise, not a timing or scale benchmark. Cursor/group
context handling and base64 decoding remain caller work. Labels, description bytes
and shared envelope fields have no new byte cap. Replay, state hashing and history
processing are not memory-bounded by row pagination. Discovery plus Reviewed is
not an atomic membership snapshot. Full Grouping remains aggregate/unpaginated.
Qualifications remain provisional, authority=0, accepted=false,
completeness=UNKNOWN, absence=PROHIBITED and analyzed-version unverified.

The historical evidence directory was deleted before this exercise and was not
recreated. Only these executed workflows are demonstrated independent of it.
Native exercise outputs were disposable parent-verification material, not a new
durable evidence store. Retained session identity:
01a1070d-1392-7797-8214-2c7836f6d572.
