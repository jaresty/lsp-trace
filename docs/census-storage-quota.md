# Retired accounting-store contract

The numerical storage-accounting implementation and configuration/status APIs have been removed. The prior census storage option is not a current inventory policy.

Existing `.storage-quota-v1`, `.storage-accounting-v2`, `.storage-accounting-v2.guard` markers and `durable-quota-v1` ancestor namespaces are unsupported. Choose a fresh artifact directory. Do not delete markers or bypass admission; no conversion or data deletion is performed.

See [Immutable artifact storage](portable-immutable-storage.md) for current exact-object behavior, explicit limits, mutable coordination and portability limitations.
