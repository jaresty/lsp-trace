package censuscontinuation

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"io"

	"encoding/json"
	"flag"
	"fmt"
	"lsp-trace/internal/programc"
	"os"
	"path/filepath"
	"testing"
)

var updateCurrentCandidateFixture = flag.Bool("update-current-candidate-fixture", false, "explicitly regenerate current producer fixture; never historical qualification")

func TestCurrentCandidateFixtureProducer(t *testing.T) {
	input := fixtureCandidateInput(t)
	input.ResourceProfile = CandidateGroupPrivateV2Profile()
	input.Bounds = input.ResourceProfile.Bounds
	artifact, err := BuildCandidateGroup(input)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := artifact.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..", "continuationhost", "testdata", "candidate-group-current-v2.json")
	if *updateCurrentCandidateFixture {
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	retained, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, retained) {
		t.Fatal("current producer fixture differs; regenerate deliberately, not by resealing old bytes")
	}
	if _, err := ParseCandidateGroup(retained); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != "8ebbca89121ac2c6e485a2070c30ca22b192e56c56aa71b7ac439d3790657c83" || len(raw) != 15662 || artifact.ID() != "sha256:21f752e2e5e37079addff726d69083a9ccc1686951fe3fadadf8f02ad29e6cec" {
		t.Fatal("current producer fixture pin drift", got, len(raw), artifact.ID())
	}
	t.Logf("CURRENT_CANDIDATE sha256=%x bytes=%d artifact=%s", sha256.Sum256(raw), len(raw), artifact.ID())
}

func TestCandidateFixtureHistoricalDifferenceDiagnostic(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "continuationhost", "testdata", "candidate-group-private-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var artifact CandidateGroupArtifact
	if err := json.Unmarshal(raw, &artifact); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != "sha256:89d57f2c5328f2f6d40df7e519bf6d835ede7dc0f8106bf87726f066b7021cd7" || len(raw) != 39381 || artifact.ID() != "sha256:c38ca11da73c48e901de6e9d03a6deb441ac4379af4589b29a7a6292b89a4b6f" {
		t.Fatal("historical fixture custody changed; never refresh these pins")
	}
	canonical, err := json.Marshal(artifact)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(raw) && i < len(canonical); i++ {
		if raw[i] != canonical[i] {
			end := i + 100
			if end > len(raw) {
				end = len(raw)
			}
			ce := i + 100
			if ce > len(canonical) {
				ce = len(canonical)
			}
			t.Logf("first canonical difference at %d: retained=%q typed=%q", i, raw[i:end], canonical[i:ce])
			break
		}
	}
	if !bytes.Equal(raw, canonical) {
		t.Fatal("historical outer JSON is not canonical")
	}
	_, err = artifact.Bytes()
	t.Log(fmt.Sprintf("current validation of historical typed artifact: %v", err))
	if err == nil || err.Error() != "candidate group boundary validation mismatch" {
		t.Fatalf("expected current-policy refusal, got %v", err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(artifact.BoundaryInputGZIP))
	if err != nil {
		t.Fatal(err)
	}
	input, err := io.ReadAll(io.LimitReader(reader, programc.MaxWorkerInputBytes+1))
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	outcome, failure := programc.Compute(input, artifact.Seed)
	if failure != nil {
		t.Fatal(failure)
	}
	// The unchanged historical input is admissible. The retained numerical
	// identity is not the current producer's identity; validBoundaryArtifact
	// rejects it before boundary comparison. No old claim is recertified.
	if outcome.Algorithm == artifact.Algorithm {
		t.Fatal("expected obsolete numerical policy identity")
	}
	t.Logf("same-input numerical identity: historical=%s current=%s", artifact.Algorithm, outcome.Algorithm)
}
