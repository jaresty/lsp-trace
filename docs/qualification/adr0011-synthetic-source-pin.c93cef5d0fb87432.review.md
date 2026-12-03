# Synthetic source pin c93cef5d0fb87432 — producer candidate

Independent review pending. Authority 0; accepted=false; UNQUALIFIED.

Subject: pushed source `704054da01cc0554f34dee22bb1df9971ddb6cff`. The historical `.3aae3b678fc4ee2f` artifacts are retained. Reconstructing their finite source population at `c5f5d21b096794e35075e921bc4ba63bdeb2cf9d` reproduced their exact manifest bytes. The unchanged selector at the subject yields the same ordered 199 direct-directory Go files, 50 additional Go files and six schemas. All 255 were reread; 2440595 source bytes. Manifest SHA-256 `c93cef5d0fb874321ed0d9277905a9d15b5a4f2636ad323f6afd2b9a45fd1fa9`; aggregate `sha256:0e0afea97f377ee16917a42fab2cface58cd3a1bce32a879add1a4ca11454815`.

Only `cmd/lsp-trace/census_runner.go` changed within that population: the outer legacy CLI sets an unsupported-platform flag off Darwin, checks it for explicit private inventory before preparation, and emits a configuration diagnostic. Embedded runners do not set the flag here. This is not a finding of behavioral equivalence. Other changes, including removal of the optional Pi caller and its process/test scripts, are outside this pin. No production pin, native execution, provider, SELF, hosted pass, or lifecycle qualification is asserted.

Independent verification must reproduce both manifests, the ordered source set, individual lengths and hashes, aggregate, review-document SHA and the complete patch before integration.
