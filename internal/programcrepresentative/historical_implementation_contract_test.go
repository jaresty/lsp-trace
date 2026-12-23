package programcrepresentative

import (
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

// These literals describe the historical declaration, not current eligibility.
func historicalDeclarationV2(t *testing.T) (Stage6ImplementationDTO, uint64) {
	t.Helper()
	m, err := BuildStage6ImplementationV2(237568)
	if err != nil || m.Identity != "sha256:19481e7d36682e3d4c95a52121235f1139164e84f3221a20b59e04f6499a5b41" || m.RepositoryCommit != "f06e6fb2d2c38aca375bf7d8e622e6cb326272d1" || m.RepositoryTree != "abc78c0003d197d5fdcb003d76754968d3511d10" || len(m.Files) != 30 {
		t.Fatalf("REAL_MANIFEST_EXACT_DECLARATION: %v", err)
	}
	if err = validateImplementationShapeV2(m); err != nil {
		t.Fatalf("REAL_MANIFEST_GO_CANONICAL_IDENTITY: %v", err)
	}
	var total uint64
	for _, f := range m.Files {
		if strings.HasSuffix(f.Path, "_test.go") || strings.HasSuffix(f.Path, "multiseed_reviewed_bindings_v2.go") {
			t.Fatal("SELECTED_PRODUCTION_SEAMS_ONLY")
		}
		total += f.ByteLength
	}
	if total != 237568 {
		t.Fatal("EXACT_SELECTED_SOURCE_TOTAL")
	}
	return m, total
}

func TestReviewedImplementationDeclarationV2(t *testing.T) {
	m, total := historicalDeclarationV2(t)
	fresh, _ := BuildStage6ImplementationV2(total)
	m.Files[0].Path = "mutated"
	if fresh.Files[0].Path == m.Files[0].Path {
		t.Fatal("FRESH_DECLARATION_LITERALS")
	}
	reader := &controlledSelectedSourceV2{files: map[string][]byte{}}
	wrong := cloneStage6ImplementationDTO(fresh)
	wrong.Files[0].SHA256 = rawDigest([]byte("wrong"))
	if err := VerifyStage6ImplementationSourceV2(wrong, reader, total); err == nil || reader.seen != 0 {
		t.Fatal("WRONG_DECLARATION_BEFORE_READ")
	}
	t.Log("immutable historical declaration only; exact source qualification not established")
}

type controlledSelectedSourceV2 struct {
	files map[string][]byte
	seen  int
	wrong bool
}

func (r *controlledSelectedSourceV2) ReadImplementationFileV2(name string, limit uint64) ([]byte, error) {
	raw, ok := r.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	if uint64(len(raw)) != limit {
		return nil, fmt.Errorf("CONTROLLED_EXACT_READ_BOUND")
	}
	r.seen++
	out := append([]byte(nil), raw...)
	if r.wrong {
		out[0] ^= 1
	}
	return out, nil
}

func TestReviewedImplementationVerifierControlledV2(t *testing.T) {
	// Two files exercise the cumulative bound after one successful selected read.
	// The private verifier seam cannot grant production reviewed authority.
	raws := [][]byte{[]byte("controlled first source\n"), []byte("controlled second source\n")}
	m := Stage6ImplementationDTO{RepositoryCommit: strings.Repeat("c", 40), RepositoryTree: strings.Repeat("d", 40)}
	r := &controlledSelectedSourceV2{files: map[string][]byte{}}
	var total uint64
	for i, raw := range raws {
		name := fmt.Sprintf("internal/programcrepresentative/controlled-%d.go", i)
		h := sha1.New()
		fmt.Fprintf(h, "blob %d%c", len(raw), byte(0))
		h.Write(raw)
		m.Files = append(m.Files, ImplementationFileDTO{Path: name, GitBlobSHA1: fmt.Sprintf("%x", h.Sum(nil)), SHA256: rawDigest(raw), ByteLength: uint64(len(raw))})
		r.files[name] = raw
		total += uint64(len(raw))
	}
	n, err := CanonicalSizeStage6ImplementationDTO(m)
	raw, err := marshalSizedV2(m, n, err)
	if err != nil {
		t.Fatal(err)
	}
	m.Identity = multiSeedIdentityV2("lsp-trace:program-c-representative-stage6-implementation:v2", raw)
	verify := func(bound uint64) error { return verifyStage6ImplementationSourceAgainstDeclarationV2(m, m, r, bound) }
	if err := verify(total); err != nil || r.seen != 2 {
		t.Fatalf("CONTROLLED_EXACT_SOURCE_AND_AGGREGATE_BOUND: %v reads=%d", err, r.seen)
	}
	for _, delta := range []int64{-1, 1} {
		if _, err := r.ReadImplementationFileV2(m.Files[0].Path, uint64(int64(m.Files[0].ByteLength)+delta)); err == nil {
			t.Fatal("PER_READ_OFF_BY_ONE_REFUSED")
		}
	}
	r.wrong = true
	if err := verify(total); err == nil {
		t.Fatal("WRONG_CONTROLLED_SOURCE_REFUSED")
	}
	r.wrong = false
	r.seen = 0
	if err := verify(total - 1); err == nil || r.seen != 1 {
		t.Fatalf("AGGREGATE_OFF_BY_ONE_REFUSED: %v reads=%d", err, r.seen)
	}
	delete(r.files, m.Files[1].Path)
	r.seen = 0
	if err := verify(total); !errors.Is(err, os.ErrNotExist) || r.seen != 1 {
		t.Fatalf("MISSING_SELECTED_SOURCE_REFUSED: %v reads=%d", err, r.seen)
	}
	// Supplying this internally consistent controlled declaration to the public
	// verifier is refused before reads, even though private verification passed.
	r.seen = 0
	if err := VerifyStage6ImplementationSourceV2(m, r, total); err == nil || r.seen != 0 {
		t.Fatal("CONTROLLED_DECLARATION_CANNOT_QUALIFY_PRODUCTION")
	}
}

func TestHistoricalReviewedImplementationUnavailableForCurrentPolicyV2(t *testing.T) {
	m, total := historicalDeclarationV2(t)
	var pin ImplementationFileDTO
	for _, f := range m.Files {
		if f.Path == "internal/programcrepresentative/multiseed_result_v2.go" {
			pin = f
		}
	}
	if pin.Path == "" {
		t.Fatal("HISTORICAL_CHANGED_OWNER_PIN_RETAINED")
	}
	// Read only the named current owner, not the historical corpus or retired
	// owners. This binds numerical-policy source, not dirty status or HEAD.
	f, err := os.Open("multiseed_result_v2.go")
	if err != nil {
		t.Fatal(err)
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, int64(pin.ByteLength)+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("current owner read: %v %v", readErr, closeErr)
	}
	if uint64(len(raw)) == pin.ByteLength && rawDigest(raw) == pin.SHA256 {
		t.Fatal("CURRENT_POLICY_MUST_NOT_CLAIM_HISTORICAL_SOURCE_QUALIFICATION")
	}
	for _, missing := range []bool{true, false} {
		r := &controlledSelectedSourceV2{files: map[string][]byte{}}
		if !missing {
			r.files[m.Files[0].Path] = make([]byte, m.Files[0].ByteLength)
		}
		in := multiSeedSubjectExpectedFixtureV2(t)
		in.Stage6Implementation = m
		in.ImplementationSource = r
		in.MaxImplementationSourceBytes = total
		subject, err := NewProgramCRepresentativeQualificationSubjectV2(in)
		if err == nil || subject.Trusted() || subject.Identity() != "" {
			t.Fatalf("UNAVAILABLE_HISTORICAL_SOURCE_BEFORE_TRUST: missing=%t err=%v", missing, err)
		}
		if missing && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("MISSING_HISTORICAL_SOURCE_CAUSE: %v", err)
		}
	}
	if err := VerifyStage6ImplementationSourceV2(m, nil, total); err == nil {
		t.Fatal("EXACT_SOURCE_PROVIDER_REQUIRED")
	}
	t.Log("HISTORICAL_SOURCE_QUALIFICATION_UNAVAILABLE_FOR_CURRENT_POLICY; controlled refusal is not renewed qualification")
}
