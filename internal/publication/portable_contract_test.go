package publication

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReservedComparisonOnly(t *testing.T) {
	for _, s := range []string{".STORAGE-ACCOUNTING-V2", ".Storage-Quota-V1.extra", ".LSP-TRACE-CANDIDATE-PUBLICATION.LOCK"} {
		if !StorageReservedSelector(s) {
			t.Fatalf("mixed-case reserved selector admitted: %s", s)
		}
	}
	if got := canonicalFinalComponent("E\u0301XAMPLE"); got != "éxample" {
		t.Fatalf("NFC/lowercase comparison: %q", got)
	}
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	name := "Allowed-E\u0301-CASE"
	body := []byte("Exact\x00Bytes")
	if _, err = PublishObjectFileContext(context.Background(), root, name, body, func(b []byte) error {
		if !bytes.Equal(b, body) {
			return errors.New("content")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	names, err := os.ReadDir(root.Path())
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0].Name() != name {
		t.Fatalf("allowed name rewritten: %v", names)
	}
	if _, err = OpenRoot(filepath.Join(root.Path(), "absent")); err == nil {
		t.Fatal("missing root admitted")
	}
}

func TestReservedAncestryAndExactMarkers(t *testing.T) {
	base := t.TempDir()
	ancestor := filepath.Join(base, "DuRaBlE-QuOtA-V1")
	child := filepath.Join(ancestor, "store")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenRoot(child); !errors.Is(err, ErrStoragePolicy) {
		t.Fatalf("reserved ancestor admitted: %v", err)
	}
	for _, name := range []string{storageLedgerName, legacyStorageLedgerName, storageGuardName} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not decoded"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenRoot(dir); !errors.Is(err, ErrStoragePolicy) {
			t.Fatalf("exact marker admitted %s: %v", name, err)
		}
	}
	// Case aliases remain filesystem lookup semantics, not a claim made by folding.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".STORAGE-ACCOUNTING-V2"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	_, lookup := os.Lstat(filepath.Join(dir, storageLedgerName))
	root, err := OpenRoot(dir)
	if lookup == nil {
		if !errors.Is(err, ErrStoragePolicy) {
			t.Fatalf("visible marker ignored: %v", err)
		}
	} else if errors.Is(lookup, os.ErrNotExist) {
		if err != nil {
			t.Fatal(err)
		}
		if err = root.Close(); err != nil {
			t.Fatal(err)
		}
		t.Log("mixed-case marker not visible through exact spelling on this filesystem; no alias-completeness claim")
	} else {
		t.Fatal(lookup)
	}
}

func TestImmutableCleanupFailureNoReceipt(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	sentinel := errors.New("injected stage cleanup failure")
	testHookObjectFile = func(stage string) error {
		if stage == "cleanup" {
			return sentinel
		}
		return nil
	}
	defer func() { testHookObjectFile = nil }()
	receipt, err := PublishObjectFileContext(context.Background(), root, "object", []byte("body"), func([]byte) error { return nil })
	if receipt != nil || !errors.Is(err, sentinel) {
		t.Fatalf("cleanup failure hidden: %v %v", receipt, err)
	}
}

func TestStoredMetadataMissingCorrupt(t *testing.T) {
	t.Run("read-scratch", testObjectReadScratch)
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := context.Background()
	raw := []byte(`{"Version":"unchanged"}`)
	id, err := StoreObjectContext(ctx, root, "inventory-provider-", raw)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root.Path(), "inventory-provider-"+id.ID+".json")
	if err = os.WriteFile(name, bytes.Repeat([]byte("x"), len(raw)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadObjectExactContext(ctx, root, "inventory-provider-", id); err == nil {
		t.Fatal("corrupt metadata admitted")
	}
	if err = os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadObjectExactContext(ctx, root, "inventory-provider-", id); err == nil {
		t.Fatal("missing metadata admitted")
	}
}

type scratchReadFunc func([]byte) (int, error)

func (f scratchReadFunc) Read(p []byte) (int, error) { return f(p) }

// Existing synchronous reader hook observes capacity, not only the request
// length (which was already bounded before this allocation improvement).
func testObjectReadScratch(t *testing.T) {
	for _, size := range []int{0, 1, 17, 32767, 32768, 32769, 131072} {
		t.Run(fmt.Sprintf("exact/%d", size), func(t *testing.T) {
			root, err := OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			raw := bytes.Repeat([]byte("x"), size)
			if err = os.WriteFile(filepath.Join(root.Path(), "object"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			calls, remaining := 0, size+1
			testHookObjectReader = func(reader io.Reader) io.Reader {
				return scratchReadFunc(func(p []byte) (int, error) {
					calls++
					if cap(p) != min(32768, size+1) {
						t.Errorf("scratch capacity = %d, want %d", cap(p), min(32768, size+1))
					}
					if len(p) != min(32768, remaining) {
						t.Errorf("request length = %d, remaining = %d", len(p), remaining)
					}
					n, e := reader.Read(p)
					remaining -= n
					return n, e
				})
			}
			t.Cleanup(func() { testHookObjectReader = nil })
			got, err := ReadObjectFileExactContext(context.Background(), root, "object", int64(size))
			if err != nil || !bytes.Equal(got, raw) || calls == 0 {
				t.Fatalf("exact read: calls=%d bytes=%d err=%v", calls, len(got), err)
			}
		})
	}
	for _, fault := range []string{"short", "extra", "no-progress", "read-error", "cancel", "cancel-error", "pre-cancel", "close", "joined", "descriptor-close"} {
		t.Run(fault, func(t *testing.T) {
			root, err := OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if err = os.WriteFile(filepath.Join(root.Path(), "object"), []byte("abc"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			readErr, closeErr := errors.New("injected read"), errors.New("injected close")
			var want, also error
			switch fault {
			case "short", "extra":
				want = ErrBoundFileLength
			case "no-progress":
				want = io.ErrNoProgress
			case "read-error":
				want = readErr
			case "cancel", "pre-cancel":
				want = context.Canceled
			case "cancel-error":
				want, also = context.Canceled, readErr
			case "close":
				want = closeErr
			case "joined":
				want, also = readErr, closeErr
			case "descriptor-close":
				want = os.ErrClosed
			}
			wrapped, consumed := 0, 0
			testHookObjectReader = func(reader io.Reader) io.Reader {
				wrapped++
				var injected io.Reader = reader
				switch fault {
				case "short":
					injected = io.LimitReader(reader, 2)
				case "extra":
					injected = io.MultiReader(reader, bytes.NewReader([]byte("!!")))
				case "no-progress":
					injected = scratchReadFunc(func([]byte) (int, error) { return 0, nil })
				case "read-error", "joined":
					injected = scratchReadFunc(func(p []byte) (int, error) { return copy(p, "x"), readErr })
				case "cancel", "cancel-error":
					injected = scratchReadFunc(func(p []byte) (int, error) {
						n, e := reader.Read(p)
						cancel()
						if fault == "cancel-error" {
							e = readErr
						}
						return n, e
					})
				case "descriptor-close":
					injected = scratchReadFunc(func(p []byte) (int, error) {
						n, _ := reader.Read(p)
						if e := reader.(*os.File).Close(); e != nil {
							t.Fatal(e)
						}
						return n, io.EOF
					})
				}
				return scratchReadFunc(func(p []byte) (int, error) { n, e := injected.Read(p); consumed += n; return n, e })
			}
			testHookObjectFile = func(stage string) error {
				if stage == "read-close" && (fault == "close" || fault == "joined") {
					return closeErr
				}
				return nil
			}
			t.Cleanup(func() { testHookObjectReader = nil; testHookObjectFile = nil })
			if fault == "pre-cancel" {
				cancel()
			}
			got, err := ReadObjectFileExactContext(ctx, root, "object", 3)
			if got != nil || !errors.Is(err, want) || (also != nil && !errors.Is(err, also)) {
				t.Fatalf("read fault: bytes=%v error=%v want=%v also=%v", got, err, want, also)
			}
			if fault == "extra" && consumed != 4 {
				t.Fatalf("lookahead consumed %d bytes, want 4", consumed)
			}
			if fault == "pre-cancel" && wrapped != 0 {
				t.Fatal("pre-cancel entered reader")
			}
		})
	}
	t.Run("representability", func(t *testing.T) {
		maxInt := int64(^uint(0) >> 1)
		if !validBoundPublicationSize(uint64(maxInt-1)) || validBoundPublicationSize(uint64(maxInt)) || validBoundPublicationSize(uint64(1<<63-1)) {
			t.Fatal("size+1 representability guard changed")
		}
		for _, size := range []int64{-1, maxInt, 1<<63 - 1} {
			if _, err := ReadObjectFileExactContext(context.Background(), nil, "object", size); !errors.Is(err, ErrBoundFilePolicy) {
				t.Fatalf("invalid size %d: %v", size, err)
			}
		}
	})
}
