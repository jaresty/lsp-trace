package inventory

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"os"
	"path/filepath"
	"testing"
)

// Same real capture path with two components and plural roots; no fixture partition.
func captureLifecycleBatch(t *testing.T) (Batch, ReferenceDependencies, provider.Record) {
	t.Helper()
	cd, ref, _, _ := projectionFixture(t, projectionOptions{pairedRoots: true, lifecycle: true})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	b, err := BatchFromCensus(context.Background(), ref, deps)
	if err != nil {
		t.Fatal(err)
	}
	return b, deps, provider.Record{}
}

// Legacy owners deliberately retain their own old carrier. Never pass this batch
// to inventory startup: it exists only for unchanged census/structure/refactor tests.
func legacyOwnerBatch(t *testing.T) (Batch, ReferenceDependencies, provider.Record) {
	t.Helper()
	_, deps, record := sourceBatch(t)
	m, err := census.Capture(context.Background(), filepath.Join(t.TempDir(), "census.json"), census.Dependencies{Artifacts: deps.Artifacts, Objects: deps.Objects}, func(context.Context) (provider.Record, error) { return record, nil })
	if err != nil {
		t.Fatal(err)
	}
	return Batch{Reference: &SourceReference{Acquisition: *m.Evidence}}, deps, record
}

// Mutate the fixture's exact loose Git object, not an unrelated sourceobject store.
// Every test restores original bytes; no production source resolver is substituted.
func captureSourceFault(t *testing.T, m ReferenceMember, fault string) func() {
	t.Helper()
	if m.Provenance == nil || m.Provenance.Repository == nil || m.Provenance.Source == nil {
		t.Fatal("missing source provenance")
	}
	oid := m.Provenance.Source.Blob
	path := filepath.Join(m.Provenance.Repository.GitDir, "objects", oid[:2], oid[2:])
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
	if fault == "missing" {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		return restore
	}
	reader, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var decoded bytes.Buffer
	_, err = decoded.ReadFrom(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err = reader.Close(); err != nil {
		t.Fatal(err)
	}
	data := decoded.Bytes()
	nul := bytes.IndexByte(data, 0)
	if nul < 0 {
		t.Fatal("invalid fixture blob")
	}
	body := bytes.Clone(data[nul+1:])
	switch fault {
	case "digest":
		if len(body) == 0 {
			t.Fatal("empty source")
		}
		body[0] ^= 1
	case "length":
		body = append(body, ' ')
	case "identity":
		body = append([]byte("different object identity\n"), body...)
	default:
		t.Fatal("unknown source fault", fault)
	}
	var encoded bytes.Buffer
	writer := zlib.NewWriter(&encoded)
	fmt.Fprintf(writer, "blob %d%c", len(body), 0)
	_, _ = writer.Write(body)
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return restore
}
