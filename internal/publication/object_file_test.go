package publication

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ordinaryRoot(t *testing.T) *Root {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	r, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := r.Close(); e != nil {
			t.Error(e)
		}
	})
	return r
}
func acceptObject([]byte) error { return nil }
func TestOrdinaryObjectExact(t *testing.T) {
	r := ordinaryRoot(t)
	before, _ := os.Stat(r.Path())
	for i, raw := range [][]byte{{}, []byte("complete object")} {
		name := fmt.Sprintf("item-%d", i)
		receipt, e := PublishObjectFileContext(context.Background(), r, name, raw, acceptObject)
		if e != nil || receipt == nil || receipt.Digest != DigestForTest(raw) {
			t.Fatalf("publish: %v %v", receipt, e)
		}
		if e = os.Chmod(filepath.Join(r.Path(), name), 0644); e != nil {
			t.Fatal(e)
		}
		got, e := ReadObjectFileExactContext(context.Background(), r, name, int64(len(raw)))
		if e != nil || !bytes.Equal(got, raw) {
			t.Fatalf("read: %q %v", got, e)
		}
		if _, e = PublishObjectFileContext(context.Background(), r, name, raw, acceptObject); e != nil {
			t.Fatal(e)
		}
		if _, e = PublishObjectFileContext(context.Background(), r, name, []byte("different"), acceptObject); e == nil {
			t.Fatal("conflict accepted")
		}
		got, e = ReadObjectFileExactContext(context.Background(), r, name, int64(len(raw)))
		if e != nil || !bytes.Equal(got, raw) {
			t.Fatal("conflict overwrote winner")
		}
	}
	after, _ := os.Stat(r.Path())
	if before.Mode() != after.Mode() {
		t.Fatal("root mode changed")
	}
	files, e := os.ReadDir(r.Path())
	if e != nil || len(files) != 2 {
		t.Fatalf("cleanup: %v %v", files, e)
	}
}
func TestOrdinaryObjectInvalidAndCorrupt(t *testing.T) {
	r := ordinaryRoot(t)
	ctx := context.Background()
	if _, e := PublishObjectFileContext(ctx, nil, "item", []byte("x"), acceptObject); e == nil {
		t.Fatal("nil root")
	}
	if _, e := ReadObjectFileExactContext(ctx, r, "missing", 1); !errors.Is(e, os.ErrNotExist) {
		t.Fatal(e)
	}
	for _, name := range []string{"../item", "nested/item", "", ".", "a:b", ".storage-quota-v1"} {
		if _, e := PublishObjectFileContext(ctx, r, name, []byte("x"), acceptObject); e == nil {
			t.Fatalf("unsafe name %q", name)
		}
	}
	if _, e := OpenRoot(filepath.Join(r.Path(), "absent")); e == nil {
		t.Fatal("missing root")
	}
	ref, e := StoreObjectContext(ctx, r, "test-", []byte("abc"))
	if e != nil {
		t.Fatal(e)
	}
	name := "test-" + ref.ID + ".json"
	for _, bad := range [][]byte{[]byte("ab"), []byte("abcd"), []byte("xyz")} {
		if e = os.WriteFile(filepath.Join(r.Path(), name), bad, 0644); e != nil {
			t.Fatal(e)
		}
		if _, e = ReadObjectExactContext(ctx, r, "test-", ref); e == nil {
			t.Fatalf("accepted corruption %q", bad)
		}
	}
	closed, e := OpenRoot(r.Path())
	if e != nil {
		t.Fatal(e)
	}
	if e = closed.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e = PublishObjectFileContext(ctx, closed, "item", []byte("x"), acceptObject); e == nil {
		t.Fatal("closed root")
	}
}
func TestOrdinaryObjectCancellationBoundaries(t *testing.T) {
	for _, stage := range []string{"publish-start", "stage-write", "stage-read", "stage-verify", "stage-close", "before-link", "after-link", "cleanup", "read-chunk", "read-verified", "read-close", "publish-verified"} {
		t.Run(stage, func(t *testing.T) {
			r := ordinaryRoot(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			seen := false
			testHookObjectFile = func(s string) error {
				if s == stage {
					seen = true
					cancel()
				}
				return nil
			}
			defer func() { testHookObjectFile = nil }()
			receipt, e := PublishObjectFileContext(ctx, r, "item", []byte("complete"), acceptObject)
			if !seen || !errors.Is(e, context.Canceled) || receipt != nil {
				t.Fatalf("boundary %s: seen=%v receipt=%v error=%v", stage, seen, receipt, e)
			}
			testHookObjectFile = nil
			entries, e := os.ReadDir(r.Path())
			if e != nil {
				t.Fatal(e)
			}
			for _, entry := range entries {
				if entry.Name() != "item" {
					t.Fatalf("leaked stage %s", entry.Name())
				}
			}
			if got, e := ReadObjectFileExactContext(context.Background(), r, "item", 8); e == nil && !bytes.Equal(got, []byte("complete")) {
				t.Fatal("partial final")
			}
			switch stage {
			case "publish-start", "stage-write", "stage-read", "stage-verify", "stage-close", "before-link":
				if len(entries) != 0 {
					t.Fatal("visible before link")
				}
			}
		})
	}
}
func TestOrdinaryObjectCheckedFailures(t *testing.T) {
	sentinel := errors.New("injected IO failure")
	for _, stage := range []string{"stage-write", "stage-read", "stage-close", "cleanup", "read-close"} {
		t.Run(stage, func(t *testing.T) {
			r := ordinaryRoot(t)
			testHookObjectFile = func(s string) error {
				if s == stage {
					return sentinel
				}
				return nil
			}
			defer func() { testHookObjectFile = nil }()
			receipt, e := PublishObjectFileContext(context.Background(), r, "item", []byte("complete"), acceptObject)
			if !errors.Is(e, sentinel) || receipt != nil {
				t.Fatalf("unchecked %s: %v %v", stage, receipt, e)
			}
			entries, _ := os.ReadDir(r.Path())
			stages := 0
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".object-stage-") {
					stages++
				}
			}
			if stage == "cleanup" {
				if stages != 1 {
					t.Fatal("remove failure did not retain stage")
				}
			} else if stages != 0 {
				t.Fatal("stage leak")
			}
		})
	}
}
func TestOrdinaryObjectProcessHelper(t *testing.T) {
	root := os.Getenv("LSP_OBJECT_PROCESS_ROOT")
	if root == "" {
		return
	}
	r, e := OpenRoot(root)
	if e != nil {
		t.Fatal(e)
	}
	_, e = PublishObjectFileContext(context.Background(), r, "winner", []byte(os.Getenv("LSP_OBJECT_PROCESS_BYTES")), acceptObject)
	ce := r.Close()
	if ce != nil {
		t.Fatal(ce)
	}
	if e != nil {
		fmt.Println("RESULT CONFLICT")
	} else {
		fmt.Println("RESULT OK")
	}
}
func TestOrdinaryObjectTwoProcesses(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(fmt.Sprint(same), func(t *testing.T) {
			r := ordinaryRoot(t)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			payloads := []string{"first", "first"}
			if !same {
				payloads[1] = "other"
			}
			commands := make([]*exec.Cmd, 2)
			outputs := make([]bytes.Buffer, 2)
			for i := range commands {
				commands[i] = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOrdinaryObjectProcessHelper$")
				commands[i].Env = append(os.Environ(), "LSP_OBJECT_PROCESS_ROOT="+r.Path(), "LSP_OBJECT_PROCESS_BYTES="+payloads[i])
				commands[i].Stdout = &outputs[i]
				commands[i].Stderr = &outputs[i]
				if e := commands[i].Start(); e != nil {
					t.Fatal(e)
				}
			}
			wins := 0
			for i, c := range commands {
				if e := c.Wait(); e != nil {
					t.Fatalf("process: %v %s", e, &outputs[i])
				}
				if strings.Contains(outputs[i].String(), "RESULT OK") {
					wins++
				} else if !strings.Contains(outputs[i].String(), "RESULT CONFLICT") {
					t.Fatal(outputs[i].String())
				}
			}
			want := 1
			if same {
				want = 2
			}
			if wins != want {
				t.Fatalf("wins %d want %d: %s / %s", wins, want, &outputs[0], &outputs[1])
			}
			got, e := ReadObjectFileExactContext(context.Background(), r, "winner", 5)
			if e != nil || (string(got) != "first" && string(got) != "other") {
				t.Fatalf("winner %q %v", got, e)
			}
			entries, _ := os.ReadDir(r.Path())
			if len(entries) != 1 {
				t.Fatal("stage leak")
			}
		})
	}
}
func TestOrdinaryObjectConfiguredRefusal(t *testing.T) {
	r := ordinaryRoot(t)
	if e := os.WriteFile(filepath.Join(r.Path(), storageLedgerName), []byte("marker"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := PublishObjectFileContext(context.Background(), r, "item", []byte("x"), acceptObject); !errors.Is(e, ErrStorageIntegrity) {
		t.Fatalf("configured bypass: %v", e)
	}
}
