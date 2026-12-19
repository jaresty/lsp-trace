package captureset_test

import (
	"fmt"
	"net/url"
	"path/filepath"
	"testing"

	"lsp-trace/internal/captureset"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/seedformat"
)

// This caller-side check is deliberately outside captureset. The production
// package cannot import censusacquisition, which depends on captureset V1.
// Passing both pure validators still does not attest producer transport.
func TestV2PublicBatchAdapterCompatibility(t *testing.T) {
	m, exact := captureset.CaptureSetV2FixtureForTest(t)
	for _, b := range m.Batches {
		request := censusacquisition.BatchRequest{Session: censusacquisition.SessionIdentity{SessionID: m.SessionID, Generation: m.Generation}, CensusID: "fixture", BatchID: fmt.Sprintf("batch-%d", b.Ordinal), Ordinal: b.Ordinal, DownDepth: b.DownDepth, UpDepth: b.UpDepth, CanonicalSeedsV2: []byte(b.CanonicalSeedsV2)}
		for _, target := range m.Targets[b.TargetStart : b.TargetStart+b.TargetCount] {
			f, err := seedformat.Decode([]byte(target.CanonicalSeedV2), m.Workspace)
			if err != nil {
				t.Fatal(err)
			}
			p := f.Seeds[0].Position
			line, ch := uint32(p.Line-1), uint32(p.Column-1)
			request.Targets = append(request.Targets, censusacquisition.PreparedTarget{CensusOrdinal: target.CensusOrdinal, CanonicalSeedV2: []byte(target.CanonicalSeedV2), URI: (&url.URL{Scheme: "file", Path: filepath.Join(m.Workspace, p.Path)}).String(), LanguageID: target.LanguageID, SymbolIdentity: target.SymbolIdentity, SelectionRange: lsp.Range{Start: lsp.Position{Line: line, Character: ch}, End: lsp.Position{Line: line, Character: ch + 1}}})
		}
		if err := censusacquisition.ValidateWorkspaceBatchArtifact(exact[b.ConstituentIndex], request, m.Workspace); err != nil {
			t.Fatal("public batch adapter join", err)
		}
		if err := censusacquisition.ValidateBatchArtifact(exact[b.ConstituentIndex], request); err == nil {
			t.Fatal("private V5 batch accepted V3")
		}
		request.Session.Generation++
		if err := censusacquisition.ValidateWorkspaceBatchArtifact(exact[b.ConstituentIndex], request, m.Workspace); err == nil {
			t.Fatal("public adapter accepted foreign session")
		}
	}
	report, err := captureset.VerifyEvidenceV2(m, exact)
	if err != nil || report.BatchRequestAdapterValidated || report.ProducerTransportVerified {
		t.Fatal("capture-set verification incorrectly claims external adapter or transport", err)
	}
}
