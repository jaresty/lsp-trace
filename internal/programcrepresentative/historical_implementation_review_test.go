//go:build lsp_trace_historical_review

package programcrepresentative

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var stage6ReviewedSourceRoot = flag.String("stage6-reviewed-source-root", "", "explicit exact selected historical source snapshot; not current implementation qualification")

// Reads exactly the declaration's selected source paths, never a test-only pin.
type reviewedPinSourceV2 struct {
	root  string
	files map[string]uint64
	wrong bool
	seen  int
}

func (r *reviewedPinSourceV2) ReadImplementationFileV2(name string, limit uint64) ([]byte, error) {
	n, ok := r.files[name]
	if !ok || limit != n {
		return nil, fmt.Errorf("UNSELECTED_OR_UNBOUNDED_SOURCE")
	}
	if !filepath.IsAbs(r.root) {
		return nil, fmt.Errorf("explicit absolute historical source root required")
	}
	r.seen++
	f, err := os.Open(filepath.Join(r.root, filepath.FromSlash(name)))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if uint64(len(raw)) != limit {
		return nil, fmt.Errorf("SOURCE_EXACT_READ_BOUND")
	}
	if r.wrong {
		raw[0] ^= 1
	}
	return raw, err
}
func TestHistoricalReviewedImplementationPinsV2(t *testing.T) {
	if !filepath.IsAbs(*stage6ReviewedSourceRoot) {
		t.Fatal("HISTORICAL_SOURCE_UNAVAILABLE: explicit absolute -stage6-reviewed-source-root required; no current-checkout default")
	}

	t.Log("procedure: repository declaration -> canonical Go DTO identity -> exact selected source verification -> wrong bytes and aggregate off-by-one refusal")
	m, err := BuildStage6ImplementationV2(237568)
	if err != nil || m.Identity != "sha256:19481e7d36682e3d4c95a52121235f1139164e84f3221a20b59e04f6499a5b41" || m.RepositoryCommit != "f06e6fb2d2c38aca375bf7d8e622e6cb326272d1" || m.RepositoryTree != "abc78c0003d197d5fdcb003d76754968d3511d10" || len(m.Files) != 30 {
		t.Fatalf("REAL_MANIFEST_EXACT_DECLARATION: %v", err)
	}
	if err = validateImplementationShapeV2(m); err != nil {
		t.Fatalf("REAL_MANIFEST_GO_CANONICAL_IDENTITY: %v", err)
	}
	reader := &reviewedPinSourceV2{root: *stage6ReviewedSourceRoot, files: map[string]uint64{}}
	var total uint64
	for _, f := range m.Files {
		if strings.HasSuffix(f.Path, "_test.go") || strings.HasSuffix(f.Path, "multiseed_reviewed_bindings_v2.go") {
			t.Fatal("SELECTED_PRODUCTION_SEAMS_ONLY")
		}
		reader.files[f.Path] = f.ByteLength
		total += f.ByteLength
	}
	if total != 237568 {
		t.Fatal("EXACT_SELECTED_SOURCE_TOTAL")
	}
	if err = VerifyStage6ImplementationSourceV2(m, reader, total); err != nil || reader.seen != 30 {
		t.Fatalf("REAL_MANIFEST_EXACT_SOURCE: reads=%d err=%v", reader.seen, err)
	}
	for _, delta := range []int64{-1, 1} {
		if _, err := reader.ReadImplementationFileV2(m.Files[0].Path, uint64(int64(m.Files[0].ByteLength)+delta)); err == nil {
			t.Fatal("PER_READ_OFF_BY_ONE_REFUSED")
		}
	}
	reader.wrong = true
	if err = VerifyStage6ImplementationSourceV2(m, reader, total); err == nil {
		t.Fatal("WRONG_REAL_SOURCE_REFUSED")
	}
	in := multiSeedSubjectExpectedFixtureV2(t)
	in.Stage6Implementation, in.ImplementationSource, in.MaxImplementationSourceBytes = m, reader, total
	wrongSubject, wrongErr := NewProgramCRepresentativeQualificationSubjectV2(in)
	if wrongErr == nil || wrongSubject.Trusted() || wrongSubject.Identity() != "" {
		t.Fatal("WRONG_REAL_SOURCE_BEFORE_TRUST")
	}
	reader.wrong = false
	if err = VerifyStage6ImplementationSourceV2(m, reader, total-1); err == nil {
		t.Fatal("AGGREGATE_OFF_BY_ONE_REFUSED")
	}
	wrong := cloneStage6ImplementationDTO(m)
	wrong.Files[0].SHA256 = rawDigest([]byte("wrong"))
	reader.seen = 0
	if err = VerifyStage6ImplementationSourceV2(wrong, reader, total); err == nil || reader.seen != 0 {
		t.Fatal("WRONG_DECLARATION_BEFORE_READ")
	}
	fresh, _ := BuildStage6ImplementationV2(total)
	m.Files[0].Path = "mutated"
	if fresh.Files[0].Path == m.Files[0].Path {
		t.Fatal("FRESH_DECLARATION_LITERALS")
	}
	t.Log("REAL_MANIFEST_EXACT_DECLARATION PASS; REAL_MANIFEST_GO_CANONICAL_IDENTITY PASS; REAL_MANIFEST_EXACT_SOURCE PASS; WRONG_REAL_SOURCE_REFUSED PASS; AGGREGATE_OFF_BY_ONE_REFUSED PASS")
}
