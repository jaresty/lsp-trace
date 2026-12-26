package graphprovenance

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/internal/fileuri"
)

func sourceReaderWorkspacePrivateV1(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func sourceReaderWritePrivateV1(t *testing.T, name string, b []byte) {
	t.Helper()
	if err := os.WriteFile(name, b, 0644); err != nil {
		t.Fatal(err)
	}
}

func sourceReaderRootPrivateV1(t *testing.T, workspace string, ops sourceReadOpsPrivateV1) *sourceRootPrivateV1 {
	t.Helper()
	r, err := openSourceRootWithOpsPrivateV1(context.Background(), workspace, ops)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	return r
}

func TestSourceReaderPrivateV1Ordinary(t *testing.T) {
	for _, body := range [][]byte{nil, []byte("ordinary source\r\n\x00\xff"), bytes.Repeat([]byte("x"), MaxFileBytes)} {
		t.Run(strconv.Itoa(len(body)), func(t *testing.T) {
			workspace := sourceReaderWorkspacePrivateV1(t)
			if err := os.Mkdir(filepath.Join(workspace, "nested"), 0755); err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(workspace, "nested", "a.go")
			sourceReaderWritePrivateV1(t, name, body)
			if err := os.Chmod(name, 0444); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(name, 0644) })
			r := sourceReaderRootPrivateV1(t, workspace, sourceReadOpsPrivateV1{})
			raw, err := readSourcePrivateV1(context.Background(), r, "nested/a.go", MaxFileBytes)
			if err != nil || !bytes.Equal(raw, body) {
				t.Fatalf("exact ordinary bytes: len=%d err=%v", len(raw), err)
			}
		})
	}
}

func TestSourceReaderPrivateV1Bounds(t *testing.T) {
	workspace := sourceReaderWorkspacePrivateV1(t)
	sourceReaderWritePrivateV1(t, filepath.Join(workspace, "a.go"), []byte("abc"))
	reads, opens := 0, 0
	r := sourceReaderRootPrivateV1(t, workspace, sourceReadOpsPrivateV1{
		hook: func(stage, _ string, _ os.FileInfo) error {
			if stage == "file-opened" {
				opens++
			}
			return nil
		},
		read: func(f *os.File, p []byte) (int, error) { reads++; return f.Read(p) },
	})
	for _, name := range []string{"", ".", "..", "../a.go", "/a.go", "a/../a.go", "a//a.go", "a.go/", "a\\a.go", "a\x00.go", "C:a.go", strings.Repeat("x", 8193), strings.Repeat("x/", MaxDepthV2) + "a.go"} {
		if b, err := r.read(context.Background(), name, MaxFileBytes); err == nil || b != nil {
			t.Fatalf("invalid name %q: %q %v", name, b, err)
		}
	}
	for _, limit := range []int64{-1, 0, 2, MaxFileBytes + 1} {
		if b, err := r.read(context.Background(), "a.go", limit); err == nil || b != nil {
			t.Fatalf("invalid limit %d: %q %v", limit, b, err)
		}
	}
	if b, err := r.read(nil, "a.go", MaxFileBytes); err == nil || b != nil {
		t.Fatal("nil context")
	}
	if err := os.Mkdir(filepath.Join(workspace, "directory"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"directory", "missing.go"} {
		if b, err := r.read(context.Background(), name, MaxFileBytes); err == nil || b != nil {
			t.Fatal(name, b, err)
		}
	}
	if reads != 0 || opens != 0 {
		t.Fatal("unadmitted file access", reads, opens)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	for _, root := range []*sourceRootPrivateV1{nil, {}, r} {
		if b, err := root.read(context.Background(), "a.go", MaxFileBytes); err == nil || b != nil {
			t.Fatal("retired root", b, err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal("idempotent close", err)
	}
}

func TestSourceReaderPrivateV1RootBounds(t *testing.T) {
	workspace := sourceReaderWorkspacePrivateV1(t)
	for _, name := range []string{"", ".", "relative", workspace + string(filepath.Separator) + ".", workspace + "\x00", filepath.Join(workspace, strings.Repeat("x", 8193)), filepath.Join(workspace, filepath.FromSlash(strings.Repeat("x/", MaxDepthV2)+"x"))} {
		if r, err := openSourceRootPrivateV1(context.Background(), name); err == nil || r != nil {
			t.Fatal("invalid root admitted", name, err)
		}
	}
	if r, err := openSourceRootPrivateV1(nil, workspace); err == nil || r != nil {
		t.Fatal("nil root context")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r, err := openSourceRootPrivateV1(ctx, workspace); !errors.Is(err, context.Canceled) || r != nil {
		t.Fatal("cancelled root", err)
	}
	sourceReaderWritePrivateV1(t, filepath.Join(workspace, "file"), nil)
	if r, err := openSourceRootPrivateV1(context.Background(), filepath.Join(workspace, "file")); err == nil || r != nil {
		t.Fatal("file root", err)
	}
}

func TestSourceReaderPrivateV1SymlinkContainment(t *testing.T) {
	for _, directory := range []bool{false, true} {
		for _, escape := range []bool{false, true} {
			label := "file"
			if directory {
				label = "directory"
			}
			if escape {
				label += "-escape"
			} else {
				label += "-contained"
			}
			t.Run(label, func(t *testing.T) {
				base := sourceReaderWorkspacePrivateV1(t)
				workspace := filepath.Join(base, "workspace")
				for _, dir := range []string{workspace, filepath.Join(workspace, "target"), filepath.Join(base, "outside")} {
					if err := os.Mkdir(dir, 0755); err != nil {
						t.Fatal(err)
					}
				}
				body := []byte("equal source\n")
				sourceReaderWritePrivateV1(t, filepath.Join(workspace, "target", "a.go"), body)
				outside := filepath.Join(base, "outside", "a.go")
				sourceReaderWritePrivateV1(t, outside, body)
				outsideInfo, err := os.Stat(outside)
				if err != nil {
					t.Fatal(err)
				}
				target, name := "target/a.go", "alias.go"
				if escape {
					target = "../outside/a.go"
				}
				if directory {
					target = filepath.Dir(target)
					name = "alias"
				}
				if err := os.Symlink(filepath.FromSlash(target), filepath.Join(workspace, name)); err != nil {
					t.Fatal("symlink fixture requires symlink support:", err)
				}
				if directory {
					name += "/a.go"
				}
				reads, opens := 0, 0
				r := sourceReaderRootPrivateV1(t, workspace, sourceReadOpsPrivateV1{
					hook: func(stage, _ string, info os.FileInfo) error {
						if stage == "file-opened" {
							opens++
							if os.SameFile(info, outsideInfo) {
								t.Fatal("outside file opened")
							}
						}
						return nil
					},
					read: func(f *os.File, p []byte) (int, error) { reads++; return f.Read(p) },
				})
				b, err := r.read(context.Background(), name, MaxFileBytes)
				if escape {
					if err == nil || b != nil || reads != 0 || opens != 0 {
						t.Fatal("escape admitted", b, err, reads, opens)
					}
				} else if err != nil || !bytes.Equal(b, body) || reads == 0 || opens != 1 {
					t.Fatal("contained link refused", b, err, reads, opens)
				}
				got, err := os.ReadFile(outside)
				if err != nil || !bytes.Equal(got, body) {
					t.Fatal("outside file changed", err)
				}
			})
		}
	}
}

func TestSourceReaderPrivateV1RootAlias(t *testing.T) {
	base := sourceReaderWorkspacePrivateV1(t)
	workspace := filepath.Join(base, "real")
	if err := os.Mkdir(workspace, 0755); err != nil {
		t.Fatal(err)
	}
	sourceReaderWritePrivateV1(t, filepath.Join(workspace, "a.go"), []byte("source"))
	alias := filepath.Join(base, "alias")
	if err := os.Symlink("real", alias); err != nil {
		t.Fatal(err)
	}
	r := sourceReaderRootPrivateV1(t, alias, sourceReadOpsPrivateV1{})
	b, err := r.read(context.Background(), "a.go", MaxFileBytes)
	if err != nil || string(b) != "source" {
		t.Fatal("root aliases are not a no-follow boundary", b, err)
	}
}

func TestSourceReaderPrivateV1OpenedIdentity(t *testing.T) {
	workspace := sourceReaderWorkspacePrivateV1(t)
	name := filepath.Join(workspace, "a.go")
	sourceReaderWritePrivateV1(t, name, []byte("same bytes"))
	reads, closes := 0, 0
	r := sourceReaderRootPrivateV1(t, workspace, sourceReadOpsPrivateV1{
		hook: func(stage, _ string, _ os.FileInfo) error {
			if stage != "before-file-open" {
				return nil
			}
			if err := os.Rename(name, filepath.Join(workspace, "original.go")); err != nil {
				return err
			}
			return os.WriteFile(name, []byte("same bytes"), 0644)
		},
		read:  func(f *os.File, p []byte) (int, error) { reads++; return f.Read(p) },
		close: func(f *os.File) error { closes++; return f.Close() },
	})
	b, err := r.read(context.Background(), "a.go", MaxFileBytes)
	if b != nil || err == nil || reads != 0 || closes != 1 {
		t.Fatal("opened identity mismatch not withheld", b, err, reads, closes)
	}
}

func TestSourceReaderPrivateV1ReadBound(t *testing.T) {
	for _, size := range []int{16, 17, 100} {
		workspace := sourceReaderWorkspacePrivateV1(t)
		sourceReaderWritePrivateV1(t, filepath.Join(workspace, "a.go"), []byte("x"))
		// Instrument a larger post-stat stream, without claiming an atomic file snapshot.
		stream := bytes.NewReader(bytes.Repeat([]byte("x"), size))
		readBytes := 0
		r := sourceReaderRootPrivateV1(t, workspace, sourceReadOpsPrivateV1{read: func(_ *os.File, p []byte) (int, error) {
			n, err := stream.Read(p)
			readBytes += n
			return n, err
		}})
		b, err := r.read(context.Background(), "a.go", 16)
		if readBytes != min(size, 17) {
			t.Fatal("limit+1 read bound", size, readBytes)
		}
		if size == 16 {
			if err != nil || len(b) != 16 {
				t.Fatal("exact limit", len(b), err)
			}
		} else if err == nil || b != nil {
			t.Fatal("over-limit content exposed", size, b, err)
		}
	}
}

func TestSourceReaderPrivateV1Faults(t *testing.T) {
	for _, kind := range []string{"read", "close", "read-close", "eof-fault", "cancel-before", "cancel-open", "cancel-between", "cancel-after", "cancel-read-close", "cancel-at-limit"} {
		t.Run(kind, func(t *testing.T) {
			workspace := sourceReaderWorkspacePrivateV1(t)
			sourceReaderWritePrivateV1(t, filepath.Join(workspace, "a.go"), []byte("ordinary source"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			readFault, closeFault := errors.New("read fault"), errors.New("close fault")
			reads, closes := 0, 0
			var held *os.File
			r := sourceReaderRootPrivateV1(t, workspace, sourceReadOpsPrivateV1{
				hook: func(stage, _ string, _ os.FileInfo) error {
					if kind == "cancel-open" && stage == "file-opened" || kind == "cancel-after" && stage == "file-read" {
						cancel()
					}
					return nil
				},
				read: func(f *os.File, p []byte) (int, error) {
					reads++
					held = f
					switch kind {
					case "read", "read-close":
						return 0, readFault
					case "eof-fault":
						// A full limited read must not swallow an error returned with bytes.
						return len(p), errors.Join(io.EOF, readFault)
					case "cancel-between":
						p[0] = 'x'
						cancel()
						return 1, nil
					case "cancel-read-close":
						p[0] = 'x'
						cancel()
						return 1, readFault
					case "cancel-at-limit":
						cancel()
						return len(p), io.EOF
					}
					return f.Read(p)
				},
				close: func(f *os.File) error {
					closes++
					err := f.Close()
					if strings.Contains(kind, "close") {
						return errors.Join(err, closeFault)
					}
					return err
				},
			})
			if kind == "cancel-before" {
				cancel()
			}
			b, err := r.read(ctx, "a.go", 16)
			if err == nil || b != nil {
				t.Fatal("fault exposed content", b, err)
			}
			if kind == "read" || kind == "read-close" || kind == "eof-fault" || kind == "cancel-read-close" {
				if !errors.Is(err, readFault) {
					t.Fatal("read error lost", err)
				}
			}
			if strings.Contains(kind, "close") && !errors.Is(err, closeFault) {
				t.Fatal("close error lost", err)
			}
			if strings.HasPrefix(kind, "cancel") && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost", err)
			}
			wantCloses := 1
			if kind == "cancel-before" {
				wantCloses = 0
			}
			if closes != wantCloses {
				t.Fatal("owned file closure", closes, wantCloses)
			}
			if kind == "cancel-before" || kind == "cancel-open" {
				if reads != 0 {
					t.Fatal("cancelled read attempted", reads)
				}
			}
			if kind == "cancel-between" && reads != 1 {
				t.Fatal("read after cancellation", reads)
			}
			if held != nil {
				if _, err := held.Stat(); err == nil {
					t.Fatal("file still open")
				}
			}
		})
	}
}

func TestSourceReaderPrivateV1WorkspaceURI(t *testing.T) {
	// Fixed lexical identities are portable records, not permission to open a
	// foreign filesystem spelling on this host.
	for _, tc := range []struct{ uri, native string }{
		{"file:///workspace", filepath.FromSlash("/workspace")},
		{"file:///C:/Workspace", filepath.FromSlash("C:/Workspace")},
		{"file:///c:/", filepath.FromSlash("c:/")},
	} {
		p, err := sourceWorkspacePathPrivateV1(tc.uri)
		want := filepath.IsAbs(tc.native) && filepath.Clean(tc.native) == tc.native && fileuri.FromPath(tc.native) == tc.uri
		if (err == nil) != want || want && p != tc.native || !want && p != "" {
			t.Fatalf("native admission %q: path=%q err=%v want=%v", tc.uri, p, err, want)
		}
	}
	for _, uri := range []string{
		"file://host/workspace", "file://localhost/workspace", "file:workspace", "file:relative", "file:///workspace?x", "file:///workspace?", "file:///workspace#x", "file:////server/share", "file:///workspace/../other", "file:///workspace/", "file:///C:relative", "file:///C:/a/../b", "file:///a%2Fb", "file:///a%00b", "file:///a%5Cb", "https:///workspace", "relative",
	} {
		if p, err := sourceWorkspacePathPrivateV1(uri); err == nil || p != "" {
			t.Fatalf("invalid URI admitted %q: %q %v", uri, p, err)
		}
	}
	base := sourceReaderWorkspacePrivateV1(t)
	workspace := filepath.Join(base, "source # percent% ü")
	if err := os.Mkdir(workspace, 0755); err != nil {
		t.Fatal(err)
	}
	uri := fileuri.FromPath(workspace)
	p, err := sourceWorkspacePathPrivateV1(uri)
	if err != nil || p != workspace || fileuri.FromPath(p) != uri {
		t.Fatal("native roundtrip changed identity", p, err)
	}
	sourceReaderWritePrivateV1(t, filepath.Join(workspace, "a.go"), []byte("native bytes"))
	r := sourceReaderRootPrivateV1(t, p, sourceReadOpsPrivateV1{})
	b, err := r.read(context.Background(), "a.go", MaxFileBytes)
	if err != nil || string(b) != "native bytes" {
		t.Fatal("roundtrip local read", b, err)
	}
}

func TestSourceReaderPrivateV1RootClosure(t *testing.T) {
	for _, failOpen := range []bool{false, true} {
		workspace := sourceReaderWorkspacePrivateV1(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		closeFault, hookFault := errors.New("root close fault"), errors.New("hook fault")
		closes := 0
		var held *os.Root
		r, err := openSourceRootWithOpsPrivateV1(ctx, workspace, sourceReadOpsPrivateV1{
			hook: func(stage, _ string, _ os.FileInfo) error {
				if failOpen && stage == "root-opened" {
					cancel()
					return hookFault
				}
				return nil
			},
			closeRoot: func(root *os.Root) error { held = root; closes++; return errors.Join(root.Close(), closeFault) },
		})
		if failOpen {
			if r != nil || !errors.Is(err, closeFault) || !errors.Is(err, hookFault) || !errors.Is(err, context.Canceled) {
				t.Fatal("open failure cleanup join", r, err)
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			if err = r.Close(); !errors.Is(err, closeFault) {
				t.Fatal("root close error lost", err)
			}
			if err = r.Close(); err != nil {
				t.Fatal("repeated root close", err)
			}
		}
		if closes != 1 {
			t.Fatal("root closure count", closes)
		}
		if _, err := held.Stat("."); err == nil {
			t.Fatal("root still open")
		}
	}
}
