//go:build darwin || linux

package captureset

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"lsp-trace/internal/publication"
)

func TestV2LargeOrdinaryBundleExactReadAndNoReplace(t *testing.T) {
	m, raw := v2Fixture(t, 64, 64, "unavailable")
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := context.Background()
	const minimumFixtureBytes = 128 << 10
	p := NewPublisherV2(root)
	result := p.Publish(ctx, m, raw)
	if result.Err != nil || !result.Committed || result.Receipt == nil {
		t.Fatalf("ordinary publication: %+v", result)
	}
	if result.BundleByteLength <= minimumFixtureBytes {
		t.Fatal("fixture too small", result.BundleByteLength)
	}
	got, report, err := p.Verify(ctx, result.Receipt.FinalSelector)
	if err != nil || got.LogicalDigest != m.LogicalDigest || !report.ExactConstituentsVerified {
		t.Fatal("verification", err)
	}
	resolved, err := p.ResolveConstituent(ctx, result.Receipt.FinalSelector, m.Constituents[0].ImmutableSelector)
	if err != nil || !bytes.Equal(resolved, raw[0]) {
		t.Fatal("resolve", err)
	}
	duplicate := p.Publish(ctx, m, raw)
	if !errors.Is(duplicate.Err, os.ErrExist) || duplicate.Committed {
		t.Fatal("no replace", duplicate)
	}
}
