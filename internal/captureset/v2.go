package captureset

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/seedformat"
	"lsp-trace/internal/strictjson"
)

const (
	VersionV2                   = "lsp-trace.capture-set.v2"
	identityDomainV2            = "lsp-trace:capture-set:logical-identity:v2"
	CaptureSetSelectorPrefixV2  = "capture-sets/v2/sha256/"
	ConstituentSelectorPrefixV2 = "graph-provenance-v3/sha256/"
)

// ConstituentV2 identifies the complete exact public V3 artifact, not a native
// grouping graph, analyzed source snapshot, or an authenticated producer.
type ConstituentV2 struct {
	ImmutableSelector string `json:"immutable_selector"`
	SchemaID          string `json:"schema_id"`
	SHA256            string `json:"sha256"`
	ByteLength        int    `json:"byte_length"`
	ArtifactIdentity  string `json:"artifact_identity"`
}

type TargetV2 struct {
	Target
	FileOrdinal    int    `json:"file_ordinal"`
	SymbolIdentity string `json:"symbol_identity"`
	LanguageID     string `json:"language_id"`
}

type BatchV2 struct {
	Batch
	CanonicalSeedsV2       string `json:"canonical_seeds_v2"`
	CanonicalSeedsV2SHA256 string `json:"canonical_seeds_v2_sha256"`
	DownDepth              int    `json:"down_depth"`
	UpDepth                int    `json:"up_depth"`
}

// PlanV2 is caller-asserted accounting. Prepared symbol entries must bijectively
// join targets; targets join file ledger paths. The order is supplied, never
// silently sorted, because doing so would change the acquisition partition.
type PlanV2 struct {
	Workspace       string          `json:"workspace"`
	SessionID       string          `json:"session_id"`
	Generation      uint64          `json:"generation"`
	CensusPolicy    string          `json:"census_policy"`
	DuplicatePolicy string          `json:"duplicate_policy"`
	FileLedger      Ledger          `json:"file_ledger"`
	SymbolLedger    Ledger          `json:"symbol_ledger"`
	Targets         []TargetV2      `json:"targets"`
	Constituents    []ConstituentV2 `json:"constituents"`
	Batches         []BatchV2       `json:"batches"`
}

type ManifestV2 struct {
	SchemaVersion       string   `json:"schema_version"`
	LogicalDigest       string   `json:"logical_digest"`
	ImmutableSelector   string   `json:"immutable_selector"`
	Disclosure          string   `json:"disclosure"`
	Authority           int      `json:"authority"`
	SourceGraphComplete string   `json:"source_graph_complete"`
	GroupingAdmissible  bool     `json:"grouping_admissible"`
	CrossCaptureEdges   []string `json:"cross_capture_edges"`
	PlanV2
}

// VerificationV2 deliberately separates structural accounting from exact
// carrier verification and from unavailable producer/source authentication.
// censusacquisition imports captureset: its BatchRequest validator must run in
// a future caller adapter, not via a callback that could bypass admission here.
type VerificationV2 struct {
	ManifestValid                   bool
	ExactConstituentsVerified       bool
	OrderedSeedCarrierJoinsVerified bool
	BatchRequestAdapterValidated    bool
	ProducerTransportVerified       bool
	AnalyzedSourceAuthenticated     bool
}

func admitV2(raw []byte) (ConstituentV2, graphprovenance.EvidenceV2, error) {
	var outer graphprovenance.EvidenceV3
	var inner graphprovenance.EvidenceV2
	if v, err := graphprovenance.ValidateFor(raw, graphprovenance.Family, "v3"); err != nil || v != graphprovenance.VersionV3 {
		return ConstituentV2{}, inner, fmt.Errorf("complete public V3 required: %v", err)
	}
	if err := json.Unmarshal(raw, &outer); err != nil {
		return ConstituentV2{}, inner, err
	}
	canonical, err := json.Marshal(outer)
	if err != nil || !bytes.Equal(raw, append(canonical, '\n')) {
		return ConstituentV2{}, inner, errors.New("noncanonical V3 artifact")
	}
	embedded, err := base64.StdEncoding.DecodeString(outer.GraphProvenanceV2)
	if err != nil {
		return ConstituentV2{}, inner, err
	}
	// ValidateFor(v3) recursively validates V2; keep the mixed policy check
	// explicit. No field of the embedded carrier is projected or recomputed.
	if err = json.Unmarshal(embedded, &inner); err != nil {
		return ConstituentV2{}, inner, err
	}
	if inner.Acquisition.Policy != acquisition.MixedRelationPolicy || inner.Acquisition.Request.Mode != acquisition.Slice {
		return ConstituentV2{}, inner, errors.New("public mixed SLICE carrier required")
	}
	d := rawDigest(raw)
	c := ConstituentV2{ImmutableSelector: ConstituentSelectorPrefixV2 + d[7:], SchemaID: graphprovenance.VersionV3, SHA256: d, ByteLength: len(raw), ArtifactIdentity: graphprovenance.VersionV3 + "/sha256/" + d[7:]}
	return c, inner, nil
}

// AdmitConstituentV2 has no injectable authority or admission callback.
func AdmitConstituentV2(raw []byte) (ConstituentV2, error) { c, _, err := admitV2(raw); return c, err }
func VerifyConstituentV2(c ConstituentV2, raw []byte) error {
	got, err := AdmitConstituentV2(raw)
	if err != nil {
		return err
	}
	if got != c {
		return errors.New("V2 constituent exact-byte identity mismatch")
	}
	return nil
}

func PrepareV2(plan PlanV2) (ManifestV2, error) {
	// Strings are immutable; detach the actual slices, without an aggregate JSON clone.
	plan.FileLedger = cloneLedger(plan.FileLedger)
	plan.SymbolLedger = cloneLedger(plan.SymbolLedger)
	plan.Targets = cloneSlice(plan.Targets)
	plan.Constituents = cloneSlice(plan.Constituents)
	plan.Batches = cloneSlice(plan.Batches)
	m := ManifestV2{SchemaVersion: VersionV2, Disclosure: "FULL", SourceGraphComplete: "UNKNOWN", CrossCaptureEdges: []string{}, PlanV2: plan}
	setIdentityV2(&m)
	if err := ValidateManifestV2(m); err != nil {
		return ManifestV2{}, err
	}
	return m, nil
}
func setIdentityV2(m *ManifestV2) {
	m.LogicalDigest, m.ImmutableSelector = "", ""
	raw, _ := json.Marshal(m)
	m.LogicalDigest = digest(identityDomainV2, raw)
	m.ImmutableSelector = "capture-set:v2:" + m.LogicalDigest[7:]
}

// ValidateManifestV2 checks shape, identity and pure container joins only. It
// cannot verify constituent metadata without the exact evidence bytes.
func ValidateManifestV2(m ManifestV2) error {
	if m.SchemaVersion != VersionV2 || m.Disclosure != "FULL" || m.Authority != 0 || m.SourceGraphComplete != "UNKNOWN" || m.GroupingAdmissible || m.CrossCaptureEdges == nil || len(m.CrossCaptureEdges) != 0 {
		return errors.New("V2 version/disclosure/claim ceiling violated")
	}
	if !validDigest(m.LogicalDigest) || m.ImmutableSelector != "capture-set:v2:"+m.LogicalDigest[7:] {
		return errors.New("V2 identity shape mismatch")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err = ValidateSchemaV2(raw); err != nil {
		return err
	}
	if m.SessionID == "" || m.Generation == 0 || !filepath.IsAbs(m.Workspace) || filepath.Clean(m.Workspace) != m.Workspace {
		return errors.New("canonical workspace and exact session required")
	}
	if strings.TrimSpace(m.CensusPolicy) == "" || strings.TrimSpace(m.DuplicatePolicy) == "" {
		return errors.New("V2 policies required")
	}
	if err := validateLedgerV2("file", m.FileLedger); err != nil {
		return err
	}
	if err := validateLedgerV2("symbol", m.SymbolLedger); err != nil {
		return err
	}
	// V2 ledgers are ordinal ordered, making reordering detectable without
	// changing v1's historically order-tolerant contract.
	for _, l := range []Ledger{m.FileLedger, m.SymbolLedger} {
		for i, e := range l.Entries {
			if e.Ordinal != i {
				return errors.New("V2 ledger order mismatch")
			}
		}
	}
	ts := make([]Target, len(m.Targets))
	for i, t := range m.Targets {
		ts[i] = t.Target
	}
	if err := validateTargetsV2(ts); err != nil {
		return err
	}
	if !reflect.DeepEqual(ts, OrderTargets(ts)) {
		return errors.New("V2 targets out of canonical order")
	}
	seenOrdinal, seenCoordinate := map[int]bool{}, map[string]bool{}
	for _, t := range m.Targets {
		seed, err := targetSeedV2(t, m.Workspace)
		if err != nil {
			return err
		}
		if t.CensusOrdinal >= len(m.SymbolLedger.Entries) || t.FileOrdinal < 0 || t.FileOrdinal >= len(m.FileLedger.Entries) {
			return errors.New("V2 target ledger index mismatch")
		}
		e := m.SymbolLedger.Entries[t.CensusOrdinal]
		if e.Identity != t.SymbolIdentity || e.Disposition != "prepared" || m.FileLedger.Entries[t.FileOrdinal].Identity != seed.Path {
			return errors.New("V2 target ledger identity mismatch")
		}
		key := fmt.Sprintf("%s\x00%d:%d", seed.Path, seed.Line, seed.Column)
		if seenCoordinate[key] {
			return errors.New("duplicate V2 target coordinates")
		}
		seenCoordinate[key], seenOrdinal[t.CensusOrdinal] = true, true
	}
	for _, e := range m.SymbolLedger.Entries {
		if (e.Disposition == "prepared") != seenOrdinal[e.Ordinal] {
			return errors.New("V2 prepared ledger target accounting mismatch")
		}
	}
	if len(m.Constituents) == 0 || len(m.Constituents) != len(m.Batches) {
		return errors.New("V2 batch constituent cardinality mismatch")
	}
	seen := map[string]bool{}
	for _, c := range m.Constituents {
		if !validDigest(c.SHA256) || strings.ToLower(c.SHA256) != c.SHA256 || c.SchemaID != graphprovenance.VersionV3 || c.ByteLength < 1 {
			return errors.New("invalid V2 constituent metadata")
		}
		if c.ImmutableSelector != ConstituentSelectorPrefixV2+c.SHA256[7:] || c.ArtifactIdentity != graphprovenance.VersionV3+"/sha256/"+c.SHA256[7:] || seen[c.ImmutableSelector] {
			return errors.New("V2 constituent identity/duplicate mismatch")
		}
		seen[c.ImmutableSelector] = true
	}
	pos := 0
	used := map[int]bool{}
	for i, b := range m.Batches {
		if b.Ordinal != i || b.TargetStart != pos || b.TargetCount < 1 || b.TargetCount > len(m.Targets)-pos || b.ConstituentIndex < 0 || b.ConstituentIndex >= len(m.Constituents) || used[b.ConstituentIndex] {
			return errors.New("V2 batch partition or constituent mapping mismatch")
		}
		seeds, err := CanonicalBatchSeedsV2(m.Targets[pos:pos+b.TargetCount], m.Workspace, b.DownDepth, b.UpDepth)
		if err != nil {
			return err
		}
		if b.CanonicalSeedsV2 != string(seeds) || b.CanonicalSeedsV2SHA256 != rawDigest(seeds) {
			return errors.New("V2 ordered batch SeedsV2 mismatch")
		}
		used[b.ConstituentIndex] = true
		pos += b.TargetCount
	}
	if pos != len(m.Targets) {
		return errors.New("V2 missing batch targets")
	}
	d, s := m.LogicalDigest, m.ImmutableSelector
	setIdentityV2(&m)
	if d != m.LogicalDigest || s != m.ImmutableSelector {
		return errors.New("V2 logical identity mismatch")
	}
	return nil
}

// These validators retain closure/uniqueness, not V1's arbitrary total caps.
func validateLedgerV2(name string, l Ledger) error {
	if l.Denominator < 0 || l.Denominator != len(l.Entries) {
		return fmt.Errorf("%s ledger is not closed", name)
	}
	for i, e := range l.Entries {
		if e.Ordinal != i || e.Identity == "" || e.Disposition == "" {
			return fmt.Errorf("%s ledger invalid", name)
		}
	}
	return nil
}
func validateTargetsV2(ts []Target) error {
	if len(ts) == 0 {
		return errors.New("V2 targets required")
	}
	ordinals := map[int]bool{}
	seeds := map[string]bool{}
	digests := map[string]bool{}
	for i, t := range ts {
		if err := validateTarget(i, t); err != nil {
			return err
		}
		if ordinals[t.CensusOrdinal] || seeds[t.CanonicalSeedV2] || digests[t.CanonicalSeedV2SHA256] {
			return errors.New("duplicate V2 target")
		}
		ordinals[t.CensusOrdinal] = true
		seeds[t.CanonicalSeedV2] = true
		digests[t.CanonicalSeedV2SHA256] = true
	}
	return nil
}

func targetSeedV2(t TargetV2, workspace string) (*seedformat.Position, error) {
	return targetSeedV2With(t, workspace, seedformat.Decode, seedformat.EncodeCanonical)
}

func targetSeedV2With(t TargetV2, workspace string, decode func([]byte, string) (seedformat.File, error), encode func(seedformat.File, string) ([]byte, error)) (*seedformat.Position, error) {
	f, err := decode([]byte(t.CanonicalSeedV2), workspace)
	if err != nil {
		return nil, err
	}
	raw, err := encode(f, workspace)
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
	return canonicalBatchSeedsV2(targets, workspace, down, up, seedformat.Decode, seedformat.EncodeCanonical)
}

// CanonicalBatchSeedsV2Retained reproduces recorded seed bytes without granting
// local path or acquisition authority.
func CanonicalBatchSeedsV2Retained(targets []TargetV2, workspace string, down, up int) ([]byte, error) {
	return canonicalBatchSeedsV2(targets, workspace, down, up, seedformat.DecodeRetained, seedformat.EncodeCanonicalRetained)
}

func canonicalBatchSeedsV2(targets []TargetV2, workspace string, down, up int, decode func([]byte, string) (seedformat.File, error), encode func(seedformat.File, string) ([]byte, error)) ([]byte, error) {
	if len(targets) < 1 || down < 0 || down > seedformat.MaxDepth || up < 0 || up > seedformat.MaxDepth {
		return nil, errors.New("V2 batch bounds")
	}
	f := seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Defaults: seedformat.Defaults{DownDepth: &down, UpDepth: &up}, Seeds: []seedformat.Seed{}}
	for i, t := range targets {
		p, err := targetSeedV2With(t, workspace, decode, encode)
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
	return encode(f, workspace)
}

func EncodeCanonicalV2(m ManifestV2) ([]byte, error) {
	if err := ValidateManifestV2(m); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
func DecodeV2(raw []byte) (ManifestV2, error) {
	var m ManifestV2
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return m, err
	}
	if err := ValidateSchemaV2(raw); err != nil {
		return m, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return ManifestV2{}, err
	}
	canonical, err := EncodeCanonicalV2(m)
	if err != nil {
		return ManifestV2{}, err
	}
	if !bytes.Equal(raw, canonical) {
		return ManifestV2{}, errors.New("noncanonical V2 manifest")
	}
	return m, nil
}

// VerifyEvidenceV2 checks each full carrier and the ordered declared request
// joins. It does not attest that a managed producer executed that request.
func VerifyEvidenceV2(m ManifestV2, raw [][]byte) (VerificationV2, error) {
	report := VerificationV2{}
	if err := ValidateManifestV2(m); err != nil {
		return report, err
	}
	report.ManifestValid = true
	if len(raw) != len(m.Constituents) {
		return report, errors.New("V2 exact constituent cardinality mismatch")
	}
	expected := make(map[string]int, len(m.Constituents))
	for i, c := range m.Constituents {
		expected[c.SHA256] = i
	}
	batches := batchIndicesV2(m)
	seen := make(map[int]bool, len(raw))
	for _, r := range raw {
		i, ok := expected[rawDigest(r)]
		if !ok || seen[i] {
			return report, errors.New("V2 duplicate or foreign constituent")
		}
		if err := verifyCarrierV2(m, m.Batches[batches[i]], m.Constituents[i], r); err != nil {
			return report, err
		}
		seen[i] = true
	}
	return verifiedV2(), nil
}
func verifiedV2() VerificationV2 {
	return VerificationV2{ManifestValid: true, ExactConstituentsVerified: true, OrderedSeedCarrierJoinsVerified: true}
}

// Call only after ValidateManifestV2 has established the bijection.
func batchIndicesV2(m ManifestV2) []int {
	out := make([]int, len(m.Constituents))
	for i, b := range m.Batches {
		out[b.ConstituentIndex] = i
	}
	return out
}
func verifyCarrierV2(m ManifestV2, b BatchV2, wantMeta ConstituentV2, raw []byte) error {
	c, e, err := admitV2(raw)
	if err != nil {
		return err
	}
	if c != wantMeta {
		return errors.New("V2 exact constituent metadata mismatch")
	}
	a := e.Acquisition
	if e.WorkspaceURI != (&url.URL{Scheme: "file", Path: m.Workspace}).String() || a.Request.Context.SessionID != m.SessionID || a.Request.Context.Generation != m.Generation {
		return errors.New("V2 carrier workspace/session mismatch")
	}
	retained := append([]acquisition.Target{a.Request.Root}, a.Request.RequiredTargets...)
	if len(retained) != b.TargetCount || len(a.Targets) != b.TargetCount {
		return errors.New("V2 carrier target accounting mismatch")
	}
	for i, t := range m.Targets[b.TargetStart : b.TargetStart+b.TargetCount] {
		p, err := targetSeedV2(t, m.Workspace)
		if err != nil {
			return err
		}
		line, ch := uint32(p.Line-1), uint32(p.Column-1)
		id := fmt.Sprintf("target-%06d", t.CensusOrdinal)
		if i == 0 {
			id = "root"
		}
		want := acquisition.Target{ID: id, Locator: acquisition.Locator{URI: (&url.URL{Scheme: "file", Path: filepath.Join(m.Workspace, filepath.FromSlash(p.Path))}).String(), Line: &line, Character: &ch, LanguageID: t.LanguageID}, DownDepth: b.DownDepth, UpDepth: b.UpDepth}
		if !reflect.DeepEqual(want, retained[i]) || !reflect.DeepEqual(want, a.Targets[i].Requested) {
			return errors.New("V2 ordered carrier target/locator/depth mismatch")
		}
	}
	return nil
}

var ErrRedactionUnsupportedV2 = errors.New("capture-set V2 redaction is unsupported; full bundles contain source-bearing evidence")

func RedactV2(ManifestV2) (ManifestV2, error) { return ManifestV2{}, ErrRedactionUnsupportedV2 }
