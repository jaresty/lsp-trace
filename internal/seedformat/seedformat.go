package seedformat

import (
	bytes "bytes"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	io "io"
	acquisitionmanifest "lsp-trace/internal/acquisitionmanifest"
	strictjson "lsp-trace/internal/strictjson"
	math "math"
	filepath "path/filepath"
	regexp "regexp"
	strings "strings"
)

const (
	Version              = "lsp-trace.seeds.v2"
	CoordinateConvention = "one-based"
	MaxInputBytes        = acquisitionmanifest.MaxInputBytes
	MaxSeeds             = 64
	MaxDepth             = 64
	PositionType         = "position"
	SymbolType           = "symbol"
	SliceType            = "slice"
)

var labelPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)

type Defaults struct {
	DownDepth *int `json:"down_depth,omitempty"`
	UpDepth   *int `json:"up_depth,omitempty"`
}

type Position struct {
	Label  string `json:"label"`
	Path   string `json:"path"`
	Line   uint64 `json:"line"`
	Column uint64 `json:"column"`
}

type Symbol struct {
	Label  string `json:"label"`
	Path   string `json:"path"`
	Symbol string `json:"symbol"`
}

type Seed struct {
	Type      string
	Position  *Position
	Symbol    *Symbol
	Target    *Seed
	DownDepth *int
	UpDepth   *int
}

func (s Seed) Label() string {
	switch s.Type {
	case PositionType:
		return s.Position.Label
	case SymbolType:
		return s.Symbol.Label
	case SliceType:
		if s.Position != nil {
			return s.Position.Label
		}
	}
	return ""
}

type File struct {
	SchemaVersion        string
	CoordinateConvention string
	Defaults             Defaults
	Seeds                []Seed
}

type fileWire struct {
	SchemaVersion        string            `json:"schema_version"`
	CoordinateConvention string            `json:"coordinate_convention"`
	Defaults             Defaults          `json:"defaults,omitempty"`
	Seeds                []json.RawMessage `json:"seeds"`
}

type kindWire struct {
	Type string `json:"type"`
}

type positionWire struct {
	Type   string `json:"type"`
	Label  string `json:"label"`
	Path   string `json:"path"`
	Line   uint64 `json:"line"`
	Column uint64 `json:"column"`
}

type symbolWire struct {
	Type   string `json:"type"`
	Label  string `json:"label"`
	Path   string `json:"path"`
	Symbol string `json:"symbol"`
}

type sliceWire struct {
	Type      string          `json:"type"`
	Label     string          `json:"label"`
	Target    json.RawMessage `json:"target"`
	DownDepth *int            `json:"down_depth,omitempty"`
	UpDepth   *int            `json:"up_depth,omitempty"`
}

func decodeObject(raw []byte, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{' {
		return errors.New("object required")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		return errors.New("one JSON object required")
	}
	return nil
}

// Decode strictly decodes and validates one seed file against a canonical
// absolute workspace. It reads no files and does not require paths to exist.
func Decode(raw []byte, workspace string) (File, error) {
	return decode(raw, workspace, Validate)
}

// DecodeRetained validates recorded bytes lexically, never granting local translation authority.
func DecodeRetained(raw []byte, workspace string) (File, error) {
	return decode(raw, workspace, ValidateRetained)
}

func decode(raw []byte, workspace string, validate func(File, string) error) (File, error) {
	var out File
	if len(raw) > MaxInputBytes {
		return out, fmt.Errorf("seed input exceeds %d bytes", MaxInputBytes)
	}
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return out, err
	}
	var wire fileWire
	if err := decodeObject(raw, &wire); err != nil {
		return out, err
	}
	out = File{SchemaVersion: wire.SchemaVersion, CoordinateConvention: wire.CoordinateConvention, Defaults: wire.Defaults, Seeds: make([]Seed, len(wire.Seeds))}
	for i, encoded := range wire.Seeds {
		seed, err := decodeSeed(encoded, false)
		if err != nil {
			return File{}, fmt.Errorf("seeds[%d]: %w", i, err)
		}
		out.Seeds[i] = seed
	}
	if err := validate(out, workspace); err != nil {
		return File{}, err
	}
	return out, nil
}

// EncodeCanonicalRetained preserves the seed wire format without host path resolution.
func EncodeCanonicalRetained(file File, workspace string) ([]byte, error) {
	return encodeCanonical(file, workspace, ValidateRetained)
}

func encodeCanonical(file File, workspace string, validate func(File, string) error) ([]byte, error) {
	if err := validate(file, workspace); err != nil {
		return nil, err
	}
	wire := fileWire{
		SchemaVersion:        file.SchemaVersion,
		CoordinateConvention: file.CoordinateConvention,
		Defaults:             file.Defaults,
		Seeds:                make([]json.RawMessage, len(file.Seeds)),
	}
	for i, seed := range file.Seeds {
		raw, err := encodeSeed(seed)
		if err != nil {
			return nil, fmt.Errorf("seeds[%d]: %w", i, err)
		}
		wire.Seeds[i] = raw
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, err
	}
	if _, err := decode(raw, workspace, validate); err != nil {
		return nil, fmt.Errorf("canonical seed encoding is invalid: %w", err)
	}
	return raw, nil
}

func encodeSeed(seed Seed) ([]byte, error) {
	switch seed.Type {
	case PositionType:
		return json.Marshal(positionWire{Type: PositionType, Label: seed.Position.Label, Path: seed.Position.Path, Line: seed.Position.Line, Column: seed.Position.Column})
	case SymbolType:
		return json.Marshal(symbolWire{Type: SymbolType, Label: seed.Symbol.Label, Path: seed.Symbol.Path, Symbol: seed.Symbol.Symbol})
	case SliceType:
		target, err := encodeSeed(*seed.Target)
		if err != nil {
			return nil, err
		}
		return json.Marshal(sliceWire{Type: SliceType, Label: seed.Position.Label, Target: target, DownDepth: seed.DownDepth, UpDepth: seed.UpDepth})
	default:
		return nil, errors.New("unknown seed type")
	}
}

func decodeSeed(raw []byte, nested bool) (Seed, error) {
	var kind kindWire
	if err := decodeObject(raw, &kind); err != nil && !strings.Contains(err.Error(), "unknown field") {
		return Seed{}, err
	}
	switch kind.Type {
	case PositionType:
		var w positionWire
		if err := decodeObject(raw, &w); err != nil {
			return Seed{}, err
		}
		return Seed{Type: w.Type, Position: &Position{Label: w.Label, Path: w.Path, Line: w.Line, Column: w.Column}}, nil
	case SymbolType:
		var w symbolWire
		if err := decodeObject(raw, &w); err != nil {
			return Seed{}, err
		}
		return Seed{Type: w.Type, Symbol: &Symbol{Label: w.Label, Path: w.Path, Symbol: w.Symbol}}, nil
	case SliceType:
		if nested {
			return Seed{}, errors.New("slice target cannot be slice")
		}
		var w sliceWire
		if err := decodeObject(raw, &w); err != nil {
			return Seed{}, err
		}
		target, err := decodeSeed(w.Target, true)
		if err != nil {
			return Seed{}, fmt.Errorf("target: %w", err)
		}
		return Seed{Type: w.Type, Position: &Position{Label: w.Label}, Target: &target, DownDepth: w.DownDepth, UpDepth: w.UpDepth}, nil
	default:
		return Seed{}, fmt.Errorf("type must be %q, %q, or %q", PositionType, SymbolType, SliceType)
	}
}

// Validate applies deterministic semantic validation without filesystem access.
func Validate(file File, workspace string) error {
	return validate(file, workspace, canonicalWorkspace, resolvePath)
}

func validate(file File, workspace string, canonical func(string) bool, resolve func(string, string) (string, error)) error {
	if file.SchemaVersion != Version {
		return fmt.Errorf("schema_version must be %q", Version)
	}
	if file.CoordinateConvention != CoordinateConvention {
		return fmt.Errorf("coordinate_convention must be %q", CoordinateConvention)
	}
	if !canonical(workspace) {
		return errors.New("workspace must be a canonical absolute path")
	}
	if len(file.Seeds) < 1 || len(file.Seeds) > MaxSeeds {
		return fmt.Errorf("seeds must contain 1..%d entries", MaxSeeds)
	}
	if err := validateDepth(file.Defaults.DownDepth, "defaults.down_depth"); err != nil {
		return err
	}
	if err := validateDepth(file.Defaults.UpDepth, "defaults.up_depth"); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i, seed := range file.Seeds {
		label := seed.Label()
		if !labelPattern.MatchString(label) {
			return fmt.Errorf("seeds[%d].label is invalid", i)
		}
		if seen[label] {
			return fmt.Errorf("duplicate seed label %q", label)
		}
		seen[label] = true
		if err := validateSeed(seed, workspace, false, resolve); err != nil {
			return fmt.Errorf("seeds[%d]: %w", i, err)
		}
	}
	return nil
}

func validateSeed(seed Seed, workspace string, nested bool, resolve func(string, string) (string, error)) error {
	switch seed.Type {
	case PositionType:
		if seed.Position == nil || seed.Symbol != nil || seed.Target != nil {
			return errors.New("position has invalid representation")
		}
		if !labelPattern.MatchString(seed.Position.Label) {
			return errors.New("label is invalid")
		}
		if _, err := resolve(workspace, seed.Position.Path); err != nil {
			return err
		}
		if seed.Position.Line < 1 || seed.Position.Column < 1 || seed.Position.Line > math.MaxUint32+1 || seed.Position.Column > math.MaxUint32+1 {
			return errors.New("line and column must be positive one-based uint32 coordinates")
		}
	case SymbolType:
		if seed.Symbol == nil || seed.Position != nil || seed.Target != nil {
			return errors.New("symbol has invalid representation")
		}
		if !labelPattern.MatchString(seed.Symbol.Label) {
			return errors.New("label is invalid")
		}
		if _, err := resolve(workspace, seed.Symbol.Path); err != nil {
			return err
		}
		if seed.Symbol.Symbol == "" || strings.TrimSpace(seed.Symbol.Symbol) != seed.Symbol.Symbol {
			return errors.New("symbol must be nonempty and trimmed")
		}
	case SliceType:
		if nested || seed.Target == nil || seed.Position == nil || seed.Position.Label == "" || seed.Symbol != nil {
			return errors.New("slice target must be exactly position or symbol")
		}
		if seed.Target.Type == SliceType {
			return errors.New("slice target cannot be slice")
		}
		if err := validateDepth(seed.DownDepth, "down_depth"); err != nil {
			return err
		}
		if err := validateDepth(seed.UpDepth, "up_depth"); err != nil {
			return err
		}
		if err := validateSeed(*seed.Target, workspace, true, resolve); err != nil {
			return fmt.Errorf("target: %w", err)
		}
	default:
		return errors.New("unknown seed type")
	}
	return nil
}

func validateDepth(value *int, name string) error {
	if value != nil && (*value < 0 || *value > MaxDepth) {
		return fmt.Errorf("%s must be between 0 and %d", name, MaxDepth)
	}
	return nil
}

func canonicalWorkspace(workspace string) bool {
	return workspace != "" && filepath.IsAbs(workspace) && filepath.Clean(workspace) == workspace
}

func resolvePath(workspace, name string) (string, error) {
	if name == "" || strings.ContainsRune(name, '\x00') || filepath.ToSlash(name) != name || filepath.Clean(name) != name || name == "." {
		return "", errors.New("path must be normalized")
	}
	resolved := name
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(workspace, filepath.FromSlash(name))
	}
	if filepath.Clean(resolved) != resolved {
		return "", errors.New("path must be canonical")
	}
	rel, err := filepath.Rel(workspace, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path must resolve within workspace")
	}
	return resolved, nil
}
