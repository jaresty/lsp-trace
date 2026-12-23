# Current native-acquisition custody assertions

`ownership.json` contains only the 41 current source bindings (13 owners, 7
aliases, 21 copies) used to verify request/result/source/frame custody in native
acquisition. It is a test expectation, not a runtime registry, accounting ledger,
census or historical-format contract.

The desired behavior is reserve-before-copy/admission, exact ownership transfer,
borrow isolation and terminal release of the bytes used by current acquisition.
`TestPrivateB4C15ProductionSiteBindings` resolves actual source statements using
semantic function/role/binding identities and checks their locations/digests.
The C17 runtime fixture matrix independently exercises those sites and checks
complete event counts, order, reference ownership and settlement. Existing
negative controls reject wrong functions, roles, digests, binding forms,
missing/extra/duplicate identities and ambiguous aliases. Site IDs 43/44 identify
two aliases, not a row count.

The fixture was seeded once with the declared non-diagnostic bindings and then
reduced to fields consumed by these current assertions. It is not an edited old
artifact represented as original. No frozen mapping, retired-site subtraction,
owner-operation exception list or automatic fixture refresh remains.

The metadata-only production registry and its 28 owner-operation descriptors
were removed, not copied into a successor registry. The needed behavioral matrix
now gets its site keys from this current source contract. Descriptive fields with
no current assertion were removed too. Static descriptors alone are not evidence
of lifetime behavior.

The old v1/v2 census archives, pins, manifest, historical-integrity test and unused
whole-package generator are retired. Their historical-delta assertions do not
serve a desired product workflow. A live test, old caller or publication history
is not by itself a retention requirement. Earlier qualification prose is not a
current verification input or an instruction to restore those artifacts.
