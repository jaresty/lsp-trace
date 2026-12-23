//go:build lsp_trace_historical_review

package censuscontinuation

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

var stage6ReviewRoot = flag.String("stage6-review-root", "", "explicit historical repository root; exact original source pins remain required")

func TestProgramCStage6PinnedSourceCustody(t *testing.T) {
	if !filepath.IsAbs(*stage6ReviewRoot) || filepath.Clean(*stage6ReviewRoot) != *stage6ReviewRoot {
		t.Fatal("HISTORICAL_STAGE6_SOURCE_UNAVAILABLE: explicit canonical absolute -stage6-review-root required")
	}
	tests := []struct {
		path       string
		gitBlob    string
		sha256     string
		byteLength int
	}{
		{path: "programc_transition.go", gitBlob: "eb308697b4e8c968478180a8b775a314a43d43e4", sha256: "c67659e1df91a821a2152d6cb70973238a646fbca3d5c2d3fc0d5421f147d29e", byteLength: 38854},
		{path: "programc_stage6_adapter_private.go", gitBlob: "4144ff5a3980de6c56305d94eeb844a4b7f74cd9", sha256: "eaba97734c84b0c06da51a6b0d0e5d94c41dee81feded7634b7acb91c9439dfa", byteLength: 8699},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(*stage6ReviewRoot, "internal", "censuscontinuation", tc.path))
			if err != nil {
				t.Fatal(err)
			}
			gitHash := sha1.New()
			_, _ = fmt.Fprintf(gitHash, "blob %d%c", len(raw), byte(0))
			_, _ = gitHash.Write(raw)
			digest := sha256.Sum256(raw)
			if got := hex.EncodeToString(gitHash.Sum(nil)); got != tc.gitBlob || hex.EncodeToString(digest[:]) != tc.sha256 || len(raw) != tc.byteLength {
				t.Fatalf("ASSERT_PROGRAM_C_STAGE6_PINNED_SOURCE_CUSTODY git_blob=%s sha256=%s bytes=%d", got, hex.EncodeToString(digest[:]), len(raw))
			}
		})
	}
}
