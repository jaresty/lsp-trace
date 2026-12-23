# Immutable artifact storage

Source objects and StoredObject metadata use one common immutable publication path. Complete bytes are staged and checked, installed by no-replace `os.Root.Link`, and read back exactly. Identical retries succeed only after exact comparison; conflicts never replace the existing object. Source-v1 envelopes, digest identities and flat selectors are unchanged.

Ordinary roots require directory validity, not private permissions. Operations do not chmod a user's root, scan the whole store, maintain a numerical ledger, or acquire a global accounting lock.

## Explicit limits

Elected source, object, read, carrier and delivery SIZE LIMITS remain independent of storage implementation. Representation bounds always apply. Omitting an optional limit does not invent a quota. These limits do not guarantee free disk capacity. Traversal resource limits and requested depth scope are separate acquisition policies.

## Existing accounting stores

`.storage-quota-v1`, `.storage-accounting-v2`, `.storage-accounting-v2.guard` and `durable-quota-v1` ancestor namespaces are unsupported. Recognition uses names only, not a ledger decoder or conversion. Admission refuses with a typed storage-policy error before opening a supported root for operations. Existing data is untouched. Choose a fresh artifact directory; do not remove or bypass markers. A previously observed marker cannot silently downgrade an already-opened handle after marker loss.

## Receipts, cancellation and cleanup

An ObjectFileReceipt establishes exact verified bytes and checked I/O, not strict directory sync or power-loss durability. Failed cleanup or cancellation withholds success. An installed immutable object can remain after failure; cancellation does not grant rollback or root-close authority. Joined causes are preserved, and mixed source-read failures are not reported as pure absence.

## Mutable ownership

Native bound-file publication, CAS and removal cooperate through the existing stable parent CAS lock. CAS's final predecessor reread, replacement and verification occur while that lock is held; staging inside CAS does not recursively acquire it. Ordinary immutable ObjectFile operations do not acquire this lock. Mixing independently mutable files with immutable object identities is not a supported mutation protocol.

Inventory's O_EXCL revision writer guard is unchanged. Scoped compare-absent still uses its exact-FD atomic no-replace primitive, not Rename emulation. Directory publication retains its separate contract.

Native observed-root, source-protection, exact-FD, journal and CAS files remain platform-specific. This is not a claim that all storage code is portable or that Windows Rename provides atomic mutable publication.
