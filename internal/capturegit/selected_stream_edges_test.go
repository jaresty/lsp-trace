package capturegit

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
)

type boundedStreamReader struct {
	io.Reader
	largest int
}

func (r *boundedStreamReader) Read(p []byte) (int, error) {
	if len(p) > r.largest {
		r.largest = len(p)
	}
	return r.Reader.Read(p)
}

func TestSelectedStreamEdges(t *testing.T) {
	raw := bytes.Repeat([]byte("λ bytes\n"), 20000)
	a := Source{Path: "a", Mode: "100644", Blob: strings.Repeat("a", 64), Digest: Digest(raw), ByteLength: uint64(len(raw))}
	b := Source{Path: "b", Mode: "100644", Blob: strings.Repeat("b", 64), Digest: Digest(nil)}
	frame := append([]byte(fmt.Sprintf("%s blob %d\n", a.Blob, len(raw))), raw...)
	frame = append(frame, '\n')
	empty := []byte(b.Blob + " blob 0\n\n")
	reader := &boundedStreamReader{Reader: bytes.NewReader(append(bytes.Clone(frame), empty...))}
	got, err := readRequiredBlobs(reader, []Source{a, b})
	if err != nil || !bytes.Equal(got[0], raw) || len(got[1]) != 0 {
		t.Fatal("chunked frame", err)
	}
	if reader.largest > 32*1024 {
		t.Fatalf("unbounded body read %d", reader.largest)
	}
	for _, bad := range [][]byte{append(bytes.Clone(empty), frame...), frame, append(append(bytes.Clone(frame), empty...), empty...), append([]byte(a.Blob+" missing\n"), empty...), bytes.Replace(append(bytes.Clone(frame), empty...), []byte(" blob "), []byte(" commit "), 1)} {
		if got, err := readRequiredBlobs(bytes.NewReader(bad), []Source{a, b}); err == nil || got != nil {
			t.Fatal("missing/misordered/extra/typed frame accepted")
		}
	}
	// The retained expected length can also be enormous: only a tiny actual
	// chunk arrives. Neither declared nor expected length sizes an allocation.
	huge := a
	huge.ByteLength = ^uint64(0)
	if got, err := readRequiredBlobs(strings.NewReader(huge.Blob+" blob 18446744073709551615\nx"), []Source{huge}); err == nil || got != nil {
		t.Fatal("truncated huge frame accepted")
	}
	t.Log("ASSERT P2 chunked actual reads and full ordered framing")
}

func TestSelectedNativeSpecialPrefixes(t *testing.T) {
	raw := []byte("body")
	oid := streamBlob(t, "sha1", raw)
	ss := []Source{{"a", "100644", oid, Digest(raw), 4}, {"b", "100644", oid, Digest(raw), 4}}
	r := streamRepository(t, "sha1", ss, map[string][]byte{oid: raw})
	for _, mode := range []string{"120000", "160000"} {
		t.Run(mode, func(t *testing.T) {
			kind, target := "blob", oid
			if mode == "160000" {
				kind, target = "commit", r.Commit
			}
			tree := streamGit(t, r.Root, []byte(mode+" "+kind+" "+target+"\ta\x00100644 blob "+oid+"\tb\x00"), "mktree", "-z")
			pinned := r
			pinned.Commit = streamGit(t, r.Root, nil, "-c", "commit.gpgsign=false", "commit-tree", tree, "-m", "no source prefix traversal")
			vector := append([]Source{}, ss...)
			vector[0].Path = "a/child"
			scope := NewReadScope(context.Background())
			defer scope.Close()
			if err := scope.PreloadRequired(context.Background(), bindings(pinned, vector)); err == nil {
				t.Fatal("non-tree prefix followed")
			}
			if scope.Stats() != (ReadStats{}) || len(scope.entries) != 0 {
				t.Fatal("prefix failure published")
			}
		})
	}
	t.Log("ASSERT P1 native symlink and gitlink prefixes never followed")
}
