# Metadata enumeration lifetime

Fresh `scopejob.Start` / `OpenEnumeration` and application-inventory metadata
`Create` / `Enumerate` use caller cancellation, not a product timeout policy.
`operation_timeout_ns` must be zero, `job_deadline` must be null, and the
metadata owner's `OperationWindow` must be zero. Nonzero obsolete settings are
rejected before fresh execution, not silently ignored or translated into a
larger allowance.

Enumeration adds no timer and does not copy an external context deadline into
claims or the indexed handoff. An externally timed context still cancels the
work naturally. New claim deadline fields retain their existing zero/absent
encoding. Cancellation after a committed claim leaves an uncertain, spent
operation; absence of expiry never grants retry or reconstruction authority.
Readback uses the context supplied to that readback call. Cancellation does not
trigger an unbounded internal background readback.

Historical artifacts are not rewritten or upgraded. Their frozen positive
operation durations and deadlines remain subject to historical structural,
identity and digest checks and are reported as stored, including expiry.
Reading them does not restart their timeout. Historical timeout settings are
not accepted for new execution.

This is a bounded metadata-stage change, not complete one-rule stopping for
inventory. Non-time enumeration quotas and subsequent native acquisition,
preparation and semantic-task windows remain unmigrated. Their continued
presence is not an endorsement of those stopping policies. Existing native
lease authority, independent review, paid accounting and spent claims remain
separate from metadata enumeration lifetime.
