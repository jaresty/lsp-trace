package inventorysuccessor

import (
	"lsp-trace/internal/censusacquisition"
	pa "lsp-trace/internal/partitionaccounting"
	"testing"
)

func TestFrozenCandidateRejectsSourceSubstitution(t *testing.T) {
	p := frozenRangePage{Members: []frozenRangeMember{{File: censusacquisition.SourceFile{Path: "a", URI: "file:///a"}, Digest: [32]byte{1}}}}
	c := &pa.CandidateCoverage{Rows: []pa.Candidate{{Path: "a", URI: "file:///a", SourceDigest: [32]byte{1}}}}
	if !validFrozenCandidates(c, p) || !validFrozenCandidates(nil, p) || !validFrozenCandidates(&pa.CandidateCoverage{}, p) {
		t.Fatal("original, legacy, or empty rejected")
	}
	c.Rows[0].SourceDigest = [32]byte{2}
	if validFrozenCandidates(c, p) {
		t.Fatal("substituted source digest accepted")
	}
}
