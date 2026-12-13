package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"testing"
)

// The publication can still fit when reserving a subsequent status read cannot.
func TestStatusPageWorkPublicationBoundary(t *testing.T) {
	raw := bytes.Repeat([]byte{'s'}, 65537)
	manifest, parts, err := encodeObservationPages(raw)
	if err != nil {
		t.Fatal(err)
	}
	var m observationPages
	if err = json.Unmarshal(manifest, &m); err != nil {
		t.Fatal(err)
	}
	work := uint64(3*len(raw) + len(parts))
	m.StatusPageWork = work
	funded, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	n := uint64(len(raw) + len(funded))
	objects := uint64(len(parts) + 1)
	exact := 19*n + 2 + 2*(objects-1) + objects + work
	for _, delta := range []uint64{0, 1} {
		dir := t.TempDir()
		if err = os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		r, err := publication.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		d := candidateObservationDebit{cap: countersV2{WriteBytes: 2 * n, ReadHashBytes: exact - delta}}
		stored, err := d.publishPagesForStatus(context.Background(), r, raw, true)
		cerr := r.Close()
		want := funded
		if delta != 0 {
			want = manifest
		}
		if err != nil || cerr != nil || !bytes.Equal(stored, want) {
			t.Fatal("incorrect status reservation", delta, err, cerr)
		}
	}
}

// Exercise the real bound-file publisher and descriptor-checked reader in a disposable root.
func TestStoredPartitionObservationPages(t *testing.T) {
	raw := append(bytes.Repeat([]byte{'a'}, 65536), bytes.Repeat([]byte{'b'}, 65536)...)
	manifest, parts, err := encodeObservationPages(raw)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	r, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := r.Close(); e != nil {
			t.Error(e)
		}
	})
	for _, p := range parts {
		_, err = publication.PublishBoundFile(r, "observation-page-"+observationPageID(p), p, func(b []byte) error {
			if !bytes.Equal(b, p) {
				return ErrDiscoveryProvenance
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = publication.PublishBoundFile(r, "observation.json", manifest, func(b []byte) error {
		if !bytes.Equal(b, manifest) {
			return ErrDiscoveryProvenance
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	m, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, "observation.json", folderPriorObservationMax)
	if err != nil {
		t.Fatal(err)
	}
	expected := sha256.Sum256(raw)
	got, n, e := readStoredObservationPages(ctx, r, m, expected)
	if e != nil || !bytes.Equal(got, raw) || n != uint64(len(m)+len(raw)) {
		t.Fatalf("native round trip: aggregate=%d err=%v", n, e)
	}
	t.Logf("payload=%d manifest=%d aggregate=%d", len(raw), len(m), n)
	name := filepath.Join(dir, "observation-page-"+observationPageID(parts[0]))
	if e = os.Remove(name); e != nil {
		t.Fatal(e)
	}
	if b, _, e := readStoredObservationPages(ctx, r, m, expected); e == nil || b != nil {
		t.Fatal("missing stored page accepted")
	}
	if e = os.WriteFile(name, parts[1], 0600); e != nil {
		t.Fatal(e)
	}
	if b, _, e := readStoredObservationPages(ctx, r, m, expected); e == nil || b != nil {
		t.Fatal("same-size wrong stored page accepted")
	}
}

// A paid legacy audit row is not authority to open another 64 KiB per ref.
func TestPagedObservationAuditAdmission(t *testing.T) {
	p := bytes.Repeat([]byte("x"), 73658)
	m, _, e := encodeObservationPages(p)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	if e = os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	d := candidateObservationDebit{cap: countersV2{WriteBytes: 1 << 20, ReadHashBytes: 4 << 20}}
	disk, e := d.publishPages(context.Background(), r, p)
	if e != nil || !bytes.Equal(disk, m) {
		t.Fatalf("setup: %v", e)
	}
	total := len(m) + len(p)
	if got, n, _, e := expandObservation(context.Background(), r, m, digest(m), uint64(total)); e != nil || int(n) != total || !bytes.Equal(got, p) {
		t.Fatal("exact read refused", e)
	}
	for _, cap := range []int{folderPriorObservationMax, total - 1} {
		_, _, paged, e := expandObservation(context.Background(), r, m, digest(m), uint64(cap))
		if !paged || e == nil {
			t.Fatal("underfunded read admitted", cap)
		}
	}
	t.Logf("legacy prepared row allowance=%d manifest=%d payload=%d aggregate=%d shortfall=%d", folderPriorObservationMax, len(m), len(p), total, total-folderPriorObservationMax)
}

func TestPartitionObservationPages(t *testing.T) {
	input := append(bytes.Repeat([]byte{'a'}, 65536), bytes.Repeat([]byte{'b'}, 8192)...)
	for _, fault := range []string{"none", "missing", "reordered", "corrupt", "equal-size-substitute", "wrong-traversal"} {
		t.Run(fault, func(t *testing.T) {
			manifest, parts, err := encodeObservationPages(input)
			if err != nil || len(parts) != 2 {
				t.Fatalf("encode: parts=%d err=%v", len(parts), err)
			}
			expected := sha256.Sum256(input)
			if fault == "wrong-traversal" {
				expected[0] ^= 1
			}
			i := 0
			got, cost, err := readObservationPages(context.Background(), manifest, expected, func(id string, n int) ([]byte, error) {
				j := i
				i++
				switch fault {
				case "missing":
					return nil, ErrDiscoveryProvenance
				case "reordered":
					j = 1 - j
				case "equal-size-substitute":
					return bytes.Repeat([]byte{'z'}, n), nil
				}
				p := bytes.Clone(parts[j])
				if fault == "corrupt" {
					p[0] ^= 1
				}
				return p, nil
			})
			if fault != "none" {
				if err == nil || got != nil {
					t.Fatal("accepted invalid pages")
				}
				return
			}
			if err != nil || !bytes.Equal(got, input) || cost != uint64(len(manifest)+len(input)) {
				t.Fatalf("roundtrip bytes=%d cost=%d err=%v", len(got), cost, err)
			}
		})
	}
}
