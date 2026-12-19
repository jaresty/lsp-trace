package captureset

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"lsp-trace/internal/publication"
	"os"
	"testing"
)

func TestV2NoTotalLedgerCap(t *testing.T) {
	m, _ := v2Fixture(t, 1, 1, "unavailable")
	for i := 1; i <= 10000; i++ {
		m.FileLedger.Entries = append(m.FileLedger.Entries, LedgerEntry{Ordinal: i, Identity: fmt.Sprintf("excluded-%d.go", i), Disposition: "excluded"})
		m.SymbolLedger.Entries = append(m.SymbolLedger.Entries, LedgerEntry{Ordinal: i, Identity: fmt.Sprintf("excluded-symbol-%d", i), Disposition: "excluded"})
	}
	m.FileLedger.Denominator = len(m.FileLedger.Entries)
	m.SymbolLedger.Denominator = len(m.SymbolLedger.Entries)
	if _, err := PrepareV2(m.PlanV2); err != nil {
		t.Fatal("valid 10001-entry caller-asserted ledgers refused", err)
	}
}

func TestV2FormerConstituentLimit(t *testing.T) {
	const count = 2049
	m, raw := v2Fixture(t, count, 1, "unavailable")
	if _, err := VerifyEvidenceV2(m, raw); err != nil {
		t.Fatal("valid formerly-overcap complete mixed carriers refused", err)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	p := NewPublisherV2(root)
	source, err := sourceBytesV2(m, raw)
	if err != nil {
		t.Fatal(err)
	}
	opens, active := 0, 0
	result := p.PublishFrom(context.Background(), m, func(c ConstituentV2) (io.ReadCloser, error) {
		if active != 0 {
			t.Fatal("multiple carrier sources open")
		}
		r, e := source(c)
		if e != nil {
			return nil, e
		}
		opens++
		active++
		return &countCloseV2{ReadCloser: r, close: func() { active-- }}, nil
	})
	if result.Err != nil || !result.Committed || result.Code != "PUBLISHED" || opens != count || active != 0 {
		t.Fatalf("formerly overcap publication: %+v opens=%d active=%d", result, opens, active)
	}
	got, report, err := p.Verify(context.Background(), result.Receipt.FinalSelector)
	if err != nil || len(got.Constituents) != count || !report.ExactConstituentsVerified {
		t.Fatal("large verification", err)
	}
	resolved, err := p.ResolveConstituent(context.Background(), result.Receipt.FinalSelector, m.Constituents[count-1].ImmutableSelector)
	if err != nil || !bytes.Equal(resolved, raw[count-1]) {
		t.Fatal("large resolution", err)
	}
	if result.BundleByteLength <= 64<<20 {
		t.Fatal("fixture did not cross former aggregate byte cap")
	}
	t.Logf("VALID_MIXED_CARRIERS=%d PUBLISHED_BUNDLE_BYTES=%d STAGED_PAGES=%d ROOT_BYTES=%d", len(raw), result.BundleByteLength, result.StagedPages, result.Receipt.ByteLength)
}
