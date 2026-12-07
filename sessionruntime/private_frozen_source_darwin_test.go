package sessionruntime

import (
	"context"
	"crypto/sha256"
	"os"
	"testing"
)

// Mutation after the funded preflight but before document supply must not cross
// the notification boundary. The matcher uses the digest of the same buffer.
func TestFrozenDocumentChangedAfterPreflight(t *testing.T) {
	t.Setenv("TMPDIR", preparedContractRoot(t))
	original := []byte("package a\n")
	m, req, path, writer := supplyFixture(t, original)
	defer m.Shutdown(context.Background())
	req.PreparedNoFollow = true
	req.PrivateSourceByteLimit = len(original)
	w := &privateDiscoveryWindow{ctx: context.Background(), manager: m, remaining: PrivateDiscoveryLimits{SourceBytes: 64, RetainedBytes: 65536, Work: 1 << 24}, expectedDigests: map[string][32]byte{req.URI: sha256.Sum256(original)}, readCaps: map[string]uint32{req.URI: uint32(len(original))}}
	ctx := context.WithValue(w.ctx, privateDiscoveryContextKey{}, w)
	if err := os.WriteFile(path, []byte("package b\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := m.PrepareDocument(ctx, req)
	if r.Failure != DocumentSupplyUnavailable || r.Supply != nil || writer.Len() != 0 || w.remaining.SourceBytes != 64-uint64(len(original)+1) {
		t.Fatal("drift reached writer or escaped debit", r.Failure, writer.Len(), w.remaining.SourceBytes)
	}
}
