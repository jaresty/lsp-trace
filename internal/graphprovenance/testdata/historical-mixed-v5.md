# Fixed historical mixed-V5 admission fixture

`historical-mixed-v5.json` is a controlled historical-format input, not a supported public production result or authenticated producer history.

- SHA256: `4730b6cbe6aca69b90c12030fc479148bf4e4b51233a5930d2c3205892583563`
- Exact length: 338494 bytes, including final newline.
- Contains a genuine controlled mixed acquisition with D/R, gaps, omissions, and sibling declarations, retained as V2 bytes inside the historical V5 optional profile pair.
- Source paths identify a temporary controlled fixture workspace. Its continued existence is not needed for admission; no live provider or production source was used.

Construction was independent of the removed mixed producer: the existing test-only `mixedEnvelopeFixture` supplied the controlled acquisition and V2 bytes; `ProjectGraphV5` plus classic `CaptureV5` created the classic envelope with that source projection; a one-time test added the explicit historical `MixedProfile`/`MixedAcquisition` fields and their existing domain-separated digest. `ValidateFor(..., Family, "v5")` admitted the completed bytes before retention. The temporary generator was then removed; no substitute runtime producer or generic test producer API remains.

`TestHistoricalMixedV5AdmissionAndProjection` pins these exact bytes, checks positive historical admission, and retains source/graph/carrier mutation rejection. MCP graph-only consumer tests read these same bytes and require rejection while preserving a separate current native positive control. This fixture does not authorize fresh embedded V5 production, a public V5 success route, or broader historical admission retirement.
