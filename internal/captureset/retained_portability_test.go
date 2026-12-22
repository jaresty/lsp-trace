package captureset

import (
	"bytes"
	"lsp-trace/internal/seedformat"
	"testing"
)

func TestRetainedBatchSeedPortability(t *testing.T) {
	f := seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Seeds: []seedformat.Seed{{Type: seedformat.PositionType, Position: &seedformat.Position{Label: "census-000000", Path: "sub/a.go", Line: 1, Column: 2}}}}
	var want []byte
	for _, root := range []string{"/synthetic", `C:\synthetic`} {
		raw, err := seedformat.EncodeCanonicalRetained(f, root)
		if err != nil {
			t.Fatal(err)
		}
		target := TargetV2{Target: Target{CensusOrdinal: 0, CanonicalSeedV2: string(raw)}, SymbolIdentity: "sub/a.go#0:1:12:A:0"}
		out, err := CanonicalBatchSeedsV2Retained([]TargetV2{target}, root, 2, 1)
		if err != nil {
			t.Fatal(err)
		}
		if target.CanonicalSeedV2 != string(raw) {
			t.Fatal("source seed changed")
		}
		if want == nil {
			want = out
		} else if !bytes.Equal(out, want) {
			t.Fatal("foreign batch bytes changed")
		}
		target.CanonicalSeedV2 += " "
		if _, err := CanonicalBatchSeedsV2Retained([]TargetV2{target}, root, 2, 1); err == nil {
			t.Fatal("noncanonical seed admitted")
		}
	}
}
