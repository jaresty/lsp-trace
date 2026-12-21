# Explicit readable inventory browse checkpoint

`inventory browse SNAPSHOT RUN [list] [--size N] [--after TOKEN]` presents one
GroupIndex page (default 20 rows). `inventory browse SNAPSHOT RUN show EVIDENCE
CANDIDATE REV` presents one exact last-approved description. Existing read JSON
and its Grouping default are unchanged. No group filtering or automatic page,
history, feedback or source-body retrieval occurs.

## Verification

Parent inspected the dispatcher, renderer, all new tests and README changes.
The implementer reported all browse tests, inventory suite, CLI inventory tests
and focused guard race test passing offline. Parent independently reran browse
tests and built a separate binary. Existing vet warnings in unchanged test files
remain unresolved; no full-repository qualification is claimed.

Fresh consumer b9cef2c9-61e6-4ac used six sequential help/browse invocations:
help, default listing, two selected shows, one-row listing and its continuation.
All succeeded with no script, JSON parsing, base64 decoding, output truncation or
recovery. Default listing exposed all 13 rows; exact displayed bindings selected
the artifact-input-loading pair. Both descriptions (2909 and 3196 original bytes),
locators and limitations were read completely. The consumer distinguished the
adapter from the loader using retained descriptions, not source re-review.
The headerless continuation repeated group ID and full show bindings and was
usable without fetching earlier pages. No exercise artifacts were created.

## Observed friction and boundaries

Headerless member pages lack human labels. Authored revision and current task
revision differ; explicit show argument values identify the correct revision.
AdditionalReading is an API mechanism, not a browse subcommand. Raw source ranges
did not identify numbering convention; a subsequent presentation disclosure now
states that retained Line/Character coordinates are unchanged and no editor-line
conversion is applied. This avoids inventing a numbering-base guarantee.

Display preserves description whitespace/LF/TAB but escapes literal backslashes
and other controls/format characters. Metadata and diagnostics are single-line
quoted. Presentation is not byte-exact transport; machine read remains lossless.
Separate list/show calls are not atomic membership snapshots. Qualifications and
last-approved/current-task distinctions remain explicit. Reopen may write an
interruption state; the guard stays held through output. No strict no-write,
hard byte/memory bound, canonical feature acceptance or broad-scale claim follows.

Session: 01a1070d-1392-7797-8214-2c7836f6d572.
