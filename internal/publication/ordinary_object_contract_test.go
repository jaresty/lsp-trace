package publication

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ordinaryObjectRoot(t *testing.T) *Root {
	t.Helper()
	r, e := OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func TestRetiredAccountingMarkersRefuseWithoutEffects(t *testing.T) {
	for _, marker := range []string{storageLedgerName, legacyStorageLedgerName, storageGuardName, StorageDirectoryName} {
		t.Run(marker, func(t *testing.T) {
			parent := t.TempDir()
			path := filepath.Join(parent, marker)
			raw := []byte("opaque retired record: never decoded")
			if marker == StorageDirectoryName {
				if e := os.Mkdir(path, 0700); e != nil {
					t.Fatal(e)
				}
				parent = path
			} else if e := os.WriteFile(path, raw, 0600); e != nil {
				t.Fatal(e)
			}
			child := filepath.Join(parent, "child")
			if e := os.Mkdir(child, 0700); e != nil {
				t.Fatal(e)
			}
			r, e := OpenRoot(child)
			var policy *StoragePolicyError
			if r != nil || !errors.Is(e, ErrStoragePolicy) || !errors.As(e, &policy) {
				t.Fatal("retired namespace admitted", e)
			}
			if !strings.Contains(e.Error(), "unsupported accounting-store marker; no files changed; choose fresh artifact directory") {
				t.Fatal("pre-effect guidance missing", e)
			}
			entries, e := os.ReadDir(child)
			if e != nil || len(entries) != 0 {
				t.Fatal("admission changed files", e)
			}
			if marker != StorageDirectoryName {
				got, e := os.ReadFile(path)
				if e != nil || !bytes.Equal(got, raw) {
					t.Fatal("marker changed", e)
				}
			}
		})
	}
}

func TestOrdinaryObjectPhaseCancellation(t *testing.T) {
	for _, phase := range []string{"stage-write", "stage-close", "before-link", "after-link", "read-chunk", "publish-verified", "cleanup"} {
		t.Run(phase, func(t *testing.T) {
			r := ordinaryObjectRoot(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			prior := testHookObjectFile
			defer func() { testHookObjectFile = prior }()
			fired := false
			testHookObjectFile = func(stage string) error {
				if stage == phase && !fired {
					fired = true
					cancel()
					return ctx.Err()
				}
				return nil
			}
			receipt, e := PublishObjectFileContext(ctx, r, "object", []byte("payload"), func([]byte) error { return nil })
			testHookObjectFile = prior
			if !fired || !errors.Is(e, context.Canceled) || receipt != nil {
				t.Fatal("cancellation success escaped", phase, fired, receipt, e)
			}
			if _, e = PublishObjectFileContext(context.Background(), r, "next", []byte("ok"), func([]byte) error { return nil }); e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestPortableObjectRetirementProcessHelper(t *testing.T) {
	path := os.Getenv("LSP_ORDINARY_OBJECT_TEST_ROOT")
	if path == "" {
		return
	}
	r, e := OpenRoot(path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, e = PublishObjectFileContext(ctx, r, "shared", []byte(os.Getenv("LSP_ORDINARY_OBJECT_TEST_BYTES")), func([]byte) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
}
func TestPortableObjectRetirementTwoProcesses(t *testing.T) {
	r := ordinaryObjectRoot(t)
	for _, data := range [][]string{{"same", "same"}, {"different", "different"}} {
		commands := make([]*exec.Cmd, 2)
		buffers := make([]bytes.Buffer, 2)
		for i := range commands {
			commands[i] = exec.Command(os.Args[0], "-test.run=^TestPortableObjectRetirementProcessHelper$")
			commands[i].Env = append(os.Environ(), "LSP_ORDINARY_OBJECT_TEST_ROOT="+r.Path(), "LSP_ORDINARY_OBJECT_TEST_BYTES="+data[i])
			commands[i].Stdout = &buffers[i]
			commands[i].Stderr = &buffers[i]
			if e := commands[i].Start(); e != nil {
				for j := 0; j < i; j++ {
					_ = commands[j].Wait()
				}
				t.Fatal(e)
			}
		}
		for i, cmd := range commands {
			e := cmd.Wait()
			if data[i] == "same" && e != nil {
				t.Error(e, buffers[i].String())
			}
			if data[i] == "different" && e == nil {
				t.Error("conflicting process replaced object")
			}
		}
	}
	raw, e := ReadObjectFileExactContext(context.Background(), r, "shared", 4)
	if e != nil || string(raw) != "same" {
		t.Fatal(e, string(raw))
	}
}
