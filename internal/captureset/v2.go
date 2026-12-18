package captureset

import (
	"errors"
	"fmt"
	"lsp-trace/internal/seedformat"
	"math"
)

type TargetV2 struct {
	Target
	FileOrdinal    int    `json:"file_ordinal"`
	SymbolIdentity string `json:"symbol_identity"`
	LanguageID     string `json:"language_id"`
}

func targetSeedV2(t TargetV2, workspace string) (*seedformat.Position, error) {
	f, err := seedformat.Decode([]byte(t.CanonicalSeedV2), workspace)
	if err != nil {
		return nil, err
	}
	raw, err := seedformat.EncodeCanonical(f, workspace)
	if err != nil || string(raw) != t.CanonicalSeedV2 || len(f.Seeds) != 1 || f.Seeds[0].Type != seedformat.PositionType {
		return nil, errors.New("one canonical census position seed required")
	}
	p := f.Seeds[0].Position
	if p.Label != fmt.Sprintf("census-%06d", t.CensusOrdinal) || p.Line == 0 || p.Column == 0 || p.Line > math.MaxUint32 || p.Column > math.MaxUint32 || t.SymbolIdentity == "" {
		return nil, errors.New("V2 census seed identity/coordinate mismatch")
	}
	return p, nil
}

// CanonicalBatchSeedsV2 reproduces the public census label/depth contract, not
// provider observations. The source target seeds remain unchanged.
func CanonicalBatchSeedsV2(targets []TargetV2, workspace string, down, up int) ([]byte, error) {
	if len(targets) < 1 || down < 0 || down > seedformat.MaxDepth || up < 0 || up > seedformat.MaxDepth {
		return nil, errors.New("V2 batch bounds")
	}
	f := seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Defaults: seedformat.Defaults{DownDepth: &down, UpDepth: &up}, Seeds: []seedformat.Seed{}}
	for i, t := range targets {
		p, err := targetSeedV2(t, workspace)
		if err != nil {
			return nil, err
		}
		copy := *p
		copy.Label = fmt.Sprintf("target-%06d", t.CensusOrdinal)
		if i == 0 {
			copy.Label = "root"
		}
		f.Seeds = append(f.Seeds, seedformat.Seed{Type: seedformat.PositionType, Position: &copy})
	}
	return seedformat.EncodeCanonical(f, workspace)
}
