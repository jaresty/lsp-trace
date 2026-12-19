# Observational storage accounting

The historical `.storage-quota-v1` ledger and `durable-quota-v1` namespace remain protected. Their names and canonical persisted JSON/checksum format are unchanged. This correction changes publication policy, not existing-store configuration: it does not reset debt, rewrite historical stores, or migrate runs.

`ConfigureStorage` still requires a new empty private store or the identical existing configuration value. Its historical 128 KiB–1 PiB parameter shape remains readable and unchanged. The persisted `Limit` and reported `ControlReserve` are informational quotes, **not admission limits**. `AvailableBytes` is a safely saturating historical remainder (zero when used/debt/control exceeds the quote); zero does not deny publication, CAS, deletion, observation, or further reservations. No higher cap, unlimited-budget sentinel, or caller-specific exemption replaces the obsolete capacity refusal.

Reservations still acquire the shared interprocess ledger flock, check private root and ledger identity, checksum/decode the record, scan owned entries, persist uncertainty, and serialize cooperating writers. Incomplete work retains debt, including debt above the historical `Limit`. CAS replacement and deletion retain retirement accounting because a directory scan cannot prove that readers of an unlinked inode have closed. Successful independent work refunds only its own reservation. `Retired <= Debt` is an integrity relationship; `Debt <= Limit` is not.

All accounting additions, multiplication by filesystem block units or copy-overlap factors, and refunds are checked. Integer overflow and negative OS sizes are integrity errors, not capacity errors. Scans use descriptor-relative no-follow traversal and batches of 128 names. They do not reject a tree merely for exceeding 32 levels, 65,536 entries, or 1 PiB. Traversal retains one descriptor and batch per active ancestor; real OS resource and I/O failures still stop it. Scans are metadata observations, not proof of exclusive physical usage or a point-in-time snapshot against uncooperative writers.

Caller contexts govern reservations and their observations. Explicit lock-wait options bound contention only and keep the typed quota-busy result. Contextless publication/deletion uses `context.Background()` and does not claim caller cancellation. There is no invented one-second internal operation deadline. Cancellation prevents successful refund when completion observation cannot finish, but cleanup still releases held locks and preserves the conservative ledger.

Atomic no-replace, exact predecessor validation, private ownership/mode requirements, symlink/hardlink refusal, marker loss, root/ledger inode substitution, and real write/sync/close failure classifications remain independent of numeric quotes. `ErrStorageCapacity` remains exported for source compatibility, but this accounting layer does not return it because a historical quote is exceeded.

This is not removal of all bounds throughout the application. Inherited per-carrier/schema limits, the generic CAS predecessor reader ceiling, and separate acquisition policies are outside this correction. Genuine memory, descriptor, filesystem, integer-representation, and caller-cancellation constraints remain.

## Focused verification

Run offline, serially, against fresh private fixtures:

```
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOTELEMETRY=off go test -p 1 ./internal/publication -count=1 -timeout=180s
PUBLICATION_SLOW_SCAN=1 GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOTELEMETRY=off go test -p 1 ./internal/publication -run '^TestStorageObservation65536Entries$' -count=1 -timeout=180s
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOTELEMETRY=off go test -p 1 ./internal/captureset -run '^TestV2(ConfiguredRootAboveHistoricalQuote|Publication|PublicationFailures)$' -count=1 -timeout=120s
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOTELEMETRY=off go test -p 1 ./internal/applicationinventory -run '^TestPublicationStorageQuota$' -count=1 -timeout=120s
```

The separate slow scan test observes exactly 65,536 entries, then publishes through the boundary and observes 65,537. It is opt-in so ordinary focused loops do not create tens of thousands of files repeatedly.
