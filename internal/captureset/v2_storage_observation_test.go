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

func TestV2ConfiguredRootAboveHistoricalQuote(t *testing.T) {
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
	const quote = 128 << 10
	if err = publication.ConfigureStorage(ctx, root, quote); err != nil {
		t.Fatal(err)
	}
	// Persist real incomplete accounting above the historical quote first. It
	// must remain readable and must not grant or deny later publication rights.
	q, err := publication.ReserveStorage(ctx, root, quote+1)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.Complete(false); err != nil {
		t.Fatal(err)
	}
	p := NewPublisherV2(root)
	result := p.Publish(ctx, m, raw)
	if result.Err != nil || !result.Committed || result.Receipt == nil {
		t.Fatalf("configured publication: %+v", result)
	}
	if result.BundleByteLength <= quote {
		t.Fatal("fixture did not cross former quote", result.BundleByteLength)
	}
	got, report, err := p.Verify(ctx, result.Receipt.FinalSelector)
	if err != nil || got.LogicalDigest != m.LogicalDigest || !report.ExactConstituentsVerified {
		t.Fatal("verification", err)
	}
	resolved, err := p.ResolveConstituent(ctx, result.Receipt.FinalSelector, m.Constituents[0].ImmutableSelector)
	if err != nil || !bytes.Equal(resolved, raw[0]) {
		t.Fatal("resolve", err)
	}
	status, err := publication.ReadStorageStatus(ctx, root)
	if err != nil || status.UncertainReservedBytes != quote+1 || status.AvailableBytes != 0 || status.FileBytes <= quote {
		t.Fatal("observation/debt", status, err)
	}
	duplicate := p.Publish(ctx, m, raw)
	if !errors.Is(duplicate.Err, os.ErrExist) || duplicate.Committed {
		t.Fatal("no replace", duplicate)
	}
	t.Logf("configured_quote=%d bundle_bytes=%d file_bytes=%d retained_uncertain=%d", quote, result.BundleByteLength, status.FileBytes, status.UncertainReservedBytes)
}
