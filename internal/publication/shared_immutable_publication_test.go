package publication

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestSharedImmutableCleanupFailureIsFatal(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	result := NewPublisher().Publish(Request{Root: root, Selector: "out", Bytes: []byte("exact"), Trace: func(e TraceEvent) {
		if e.Stage != "NO_REPLACE" || !e.OK {
			return
		}
		entries, err := os.ReadDir(root.Path())
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".lsp-trace-publication-") {
				if err := root.handle.Remove(entry.Name()); err != nil {
					t.Fatal(err)
				}
			}
		}
	}})
	if result.Receipt != nil || result.Failure == nil || result.Failure.Stage != "cleanup" || !result.Failure.AtomicRename || !errors.Is(result.Err(), os.ErrNotExist) {
		t.Fatalf("checked cleanup required after install: %+v", result)
	}
	got, err := root.ReadSelector("out", 32)
	if err != nil || string(got) != "exact" {
		t.Fatalf("final lost: %q %v", got, err)
	}
}

func TestSharedImmutableCleanupResidue(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	sentinel := errors.New("remove denied")
	calls := 0
	var residue string
	publishedTrace := false
	ops := immutablePublicationOps{
		remove: func(_ *os.Root, name string) error { calls++; residue = name; return sentinel },
		trace: func(_ string, e TraceEvent) {
			if e.Stage == "EXIT" && e.Reason == "PUBLISHED" {
				publishedTrace = true
			}
		},
	}
	result := NewPublisher().publishContext(context.Background(), Request{Root: root, Selector: "out", Bytes: []byte("exact")}, ops)
	if result.Receipt != nil || result.Failure == nil || result.Failure.Cleanup || !result.Failure.AtomicRename || !errors.Is(result.Err(), sentinel) || calls != 1 || publishedTrace {
		t.Fatalf("cleanup residue envelope: %+v calls=%d trace=%v", result, calls, publishedTrace)
	}
	for _, name := range []string{"out", residue} {
		raw, err := root.ReadSelector(name, 32)
		if err != nil || string(raw) != "exact" {
			t.Fatalf("retained %s: %q %v", name, raw, err)
		}
	}
}

func TestSharedImmutableRootCloseJoinsFailures(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := root.handle.Close(); err != nil {
		t.Fatal(err)
	}
	if err := root.file.Close(); err != nil {
		t.Fatal(err)
	}
	err = root.Close()
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok || len(joined.Unwrap()) == 0 || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("owned close failures must be joined and retained: %v", err)
	}
	if root.handle != nil || root.file != nil || root.Close() != nil {
		t.Fatal("root ownership not released")
	}
}

type sharedReadFunc func([]byte) (int, error)

func (f sharedReadFunc) Read(p []byte) (int, error) { return f(p) }

func TestSharedImmutableOwnedFailures(t *testing.T) {
	for _, point := range []string{"stage-close", "read-close", "parent-close", "remove", "link", "acquisition-close"} {
		t.Run(point, func(t *testing.T) {
			root, err := OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			sentinel := errors.New(point)
			ops := immutablePublicationOps{}
			closes, removes := 0, 0
			ops.closeFile = func(f *os.File) error {
				closes++
				err := f.Close()
				if point == "stage-close" && closes == 1 || point == "read-close" && closes == 2 {
					return errors.Join(err, sentinel)
				}
				return err
			}
			ops.closeRoot = func(r *os.Root) error {
				err := r.Close()
				if point == "parent-close" || point == "acquisition-close" {
					return errors.Join(err, sentinel)
				}
				return err
			}
			ops.remove = func(r *os.Root, name string) error {
				removes++
				err := r.Remove(name)
				if point == "remove" {
					return errors.Join(err, sentinel)
				}
				return err
			}
			if point == "link" {
				ops.link = func(*os.Root, string, string) error { return sentinel }
			}
			selector := "nested/out"
			if point == "acquisition-close" {
				selector = "nested/deep/out"
			}
			got := NewPublisher().publishContext(context.Background(), Request{Root: root, Selector: selector, Bytes: []byte("exact")}, ops)
			installed := point == "read-close" || point == "parent-close" || point == "remove"
			wantStage := map[string]string{"stage-close": "stage", "read-close": "reread", "parent-close": "cleanup", "remove": "cleanup", "link": "install", "acquisition-close": "selector"}[point]
			if got.Receipt != nil || got.Failure == nil || got.Failure.Stage != wantStage || got.Failure.AtomicRename != installed || !errors.Is(got.Err(), sentinel) {
				t.Fatalf("failure envelope: %+v / %v", got, got.Err())
			}
			if point != "link" && got.Failure.Cleanup {
				t.Fatal("failed close/remove reported complete")
			}
			if point != "acquisition-close" && removes != 1 {
				t.Fatalf("owned stage remove attempts = %d", removes)
			}
			raw, err := root.ReadSelectorWithAbsence(selector, 32)
			if installed && (err != nil || string(raw) != "exact") {
				t.Fatalf("installed bytes lost: %q %v", raw, err)
			}
			if !installed && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("preinstall failure installed a target: %v", err)
			}
			if err := root.ValidateDirectory(); err != nil {
				t.Fatalf("borrowed root closed: %v", err)
			}
		})
	}
}

func TestSharedImmutablePrimaryAndCleanupCancellation(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	primary, removeErr, closeErr := errors.New("link unsupported"), errors.New("remove failed"), errors.New("parent close failed")
	ops := immutablePublicationOps{
		link:      func(*os.Root, string, string) error { cancel(); return primary },
		remove:    func(r *os.Root, name string) error { return errors.Join(r.Remove(name), removeErr) },
		closeRoot: func(r *os.Root) error { return errors.Join(r.Close(), closeErr) },
	}
	result := NewPublisher().publishContext(ctx, Request{Root: root, Selector: "nested/out", Bytes: []byte("exact")}, ops)
	if result.Receipt != nil || result.Failure == nil || result.Failure.Stage != "install" || result.Failure.Code != CodePublicationFailed || result.Failure.Cleanup || result.Failure.AtomicRename {
		t.Fatalf("primary lost: %+v", result)
	}
	for _, e := range []error{primary, removeErr, closeErr, context.Canceled} {
		if !errors.Is(result.Err(), e) {
			t.Fatalf("lost %v: %v", e, result.Err())
		}
	}
	if _, err := root.handle.Lstat("nested/out"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsupported link fallback: %v", err)
	}
}

func TestSharedImmutableReadCancellationKeepsIOCause(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sentinel := errors.New("read failure")
	ops := immutablePublicationOps{reader: func(*os.File) io.Reader {
		return sharedReadFunc(func([]byte) (int, error) { cancel(); return 0, sentinel })
	}}
	result := NewPublisher().publishContext(ctx, Request{Root: root, Selector: "out", Bytes: []byte("exact")}, ops)
	if result.Receipt != nil || result.Failure == nil || result.Failure.Stage != "reread" || !result.Failure.AtomicRename || !errors.Is(result.Err(), sentinel) || !errors.Is(result.Err(), context.Canceled) {
		t.Fatalf("read/cancel causes: %+v / %v", result, result.Err())
	}
}

func TestSharedImmutableBoundedContextRead(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	raw := bytes.Repeat([]byte("a"), 128*1024)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	consumed := 0
	ops := immutablePublicationOps{reader: func(f *os.File) io.Reader {
		return sharedReadFunc(func(p []byte) (int, error) { n, e := f.Read(p); consumed += n; cancel(); return n, e })
	}}
	result := NewPublisher().publishContext(ctx, Request{Root: root, Selector: "out", Bytes: raw}, ops)
	if result.Receipt != nil || !errors.Is(result.Err(), context.Canceled) || consumed < 1 || consumed > 32*1024 {
		t.Fatalf("cancellation consumption=%d result=%+v", consumed, result)
	}
	got, err := root.ReadSelector("out", int64(len(raw))+1)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("complete installed bytes lost")
	}
}

func TestSharedImmutableGenerationCancellation(t *testing.T) {
	for index, suffix := range []string{"/artifact.json", "/receipt.json", ".selector.json"} {
		for _, boundary := range []string{"TEMP_CREATE", "NO_REPLACE"} {
			t.Run(fmt.Sprintf("%d-%s", index, boundary), func(t *testing.T) {
				root, err := OpenRoot(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				reached := false
				ops := immutablePublicationOps{trace: func(selector string, e TraceEvent) {
					if strings.HasSuffix(selector, suffix) && e.Stage == boundary {
						reached = true
						cancel()
					}
				}}
				result := NewPublisher().publishVerifiedGenerationContext(ctx, root, []byte("artifact"), "fixture", ops)
				if !reached || result.Receipt != nil || result.Failure == nil || !errors.Is(result.Err(), context.Canceled) || result.Partial == nil {
					t.Fatalf("generation cancellation: %+v / %v", result, result.Err())
				}
				installed := boundary == "NO_REPLACE"
				flags := []bool{result.Partial.ArtifactCommitted, result.Partial.ReceiptCommitted, result.Partial.SelectorCommitted}
				names := []string{result.Partial.Generation + "/artifact.json", result.Partial.Generation + "/receipt.json", result.Partial.Generation + ".selector.json"}
				for i, name := range names {
					want := i < index || i == index && installed
					_, err := root.handle.Lstat(name)
					if flags[i] != want || want && err != nil || !want && !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("partial[%d]=%v want=%v err=%v", i, flags[i], want, err)
					}
				}
				if err := root.ValidateDirectory(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestSharedImmutableGenerationLateCleanup(t *testing.T) {
	for index, suffix := range []string{"/artifact.json", "/receipt.json", ".selector.json"} {
		t.Run(suffix, func(t *testing.T) {
			root, err := OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			sentinel := errors.New("stage cleanup failed")
			active := false
			ops := immutablePublicationOps{
				trace: func(selector string, e TraceEvent) {
					if strings.HasSuffix(selector, suffix) && e.Stage == "NO_REPLACE" {
						active = true
					}
				},
				remove: func(r *os.Root, name string) error {
					err := r.Remove(name)
					if active {
						return errors.Join(err, sentinel)
					}
					return err
				},
			}
			result := NewPublisher().publishVerifiedGenerationContext(context.Background(), root, []byte("artifact"), "fixture", ops)
			if result.Receipt != nil || result.Failure == nil || result.Failure.Stage != "cleanup" || !result.Failure.AtomicRename || !errors.Is(result.Err(), sentinel) || result.Partial == nil {
				t.Fatalf("late generation cleanup: %+v", result)
			}
			flags := []bool{result.Partial.ArtifactCommitted, result.Partial.ReceiptCommitted, result.Partial.SelectorCommitted}
			for i, flag := range flags {
				if flag != (i <= index) {
					t.Fatalf("partial flags: %v", flags)
				}
			}
		})
	}
}

func TestSharedImmutableGenerationReuseChecked(t *testing.T) {
	for _, point := range []string{"artifact-read", "selector-close"} {
		t.Run(point, func(t *testing.T) {
			root, err := OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			p := NewPublisher()
			raw := []byte("artifact")
			if result := p.PublishVerifiedGeneration(root, raw, "fixture"); result.Err() != nil {
				t.Fatal(result.Err())
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			sentinel := errors.New("reuse IO failure")
			ops := immutablePublicationOps{
				reader: func(f *os.File) io.Reader {
					if point == "artifact-read" && strings.HasSuffix(f.Name(), "artifact.json") {
						return sharedReadFunc(func([]byte) (int, error) { cancel(); return 0, sentinel })
					}
					return f
				},
				closeFile: func(f *os.File) error {
					err := f.Close()
					if point == "selector-close" && strings.HasSuffix(f.Name(), ".selector.json") {
						cancel()
						return errors.Join(err, sentinel)
					}
					return err
				},
			}
			result := p.publishVerifiedGenerationContext(ctx, root, raw, "fixture", ops)
			if result.Receipt != nil || result.Failure == nil || result.Failure.Code != CodeTargetExists || !errors.Is(result.Err(), sentinel) || !errors.Is(result.Err(), context.Canceled) {
				t.Fatalf("reuse error/cancel lost: %+v / %v", result, result.Err())
			}
			if point == "selector-close" && result.Failure.Cleanup {
				t.Fatal("reuse close failure reported as complete cleanup")
			}
		})
	}
}

type sharedSyncHandle struct {
	info             os.FileInfo
	statErr, syncErr error
	calls            int
}

func (h *sharedSyncHandle) Stat() (os.FileInfo, error) { return h.info, h.statErr }
func (h *sharedSyncHandle) Sync() error                { h.calls++; return h.syncErr }
func TestSharedImmutableDirectorySyncOutcomes(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, err := root.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("sync unsupported")
	for _, syncErr := range []error{nil, sentinel} {
		h := &sharedSyncHandle{info: info, syncErr: syncErr}
		ok, err := syncDirectoryHandle(h)
		if ok != (syncErr == nil) || !errors.Is(err, syncErr) || h.calls != 1 {
			t.Fatalf("actual sync outcome: %v %v calls=%d", ok, err, h.calls)
		}
	}
	h := &sharedSyncHandle{statErr: sentinel}
	ok, err := syncDirectoryHandle(h)
	if ok || !errors.Is(err, sentinel) || h.calls != 0 {
		t.Fatal("stat failure ignored")
	}
	f, err := os.CreateTemp(root.Path(), "regular-")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if ok, err := syncDirectory(f); ok || err == nil {
		t.Fatal("regular file accepted as directory")
	}
}

func TestSharedImmutableProcessHelper(t *testing.T) {
	path := os.Getenv("LSP_SHARED_IMMUTABLE_ROOT")
	if path == "" {
		return
	}
	root, err := OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	result := NewPublisher().Publish(Request{Root: root, Selector: "winner", Bytes: []byte(os.Getenv("LSP_SHARED_IMMUTABLE_BYTES"))})
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	if result.Err() == nil {
		fmt.Println("RESULT OK")
	} else if result.Failure.Code == CodeTargetExists {
		fmt.Println("RESULT EXISTS")
	} else {
		t.Fatal(result.Err())
	}
}
func TestSharedImmutableTwoProcesses(t *testing.T) {
	for _, same := range []bool{false, true} {
		t.Run(fmt.Sprint(same), func(t *testing.T) {
			root, err := OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			payloads := []string{"first", "other"}
			if same {
				payloads[1] = "first"
			}
			var outputs [2]bytes.Buffer
			var commands [2]*exec.Cmd
			for i := range commands {
				commands[i] = exec.Command(os.Args[0], "-test.run=^TestSharedImmutableProcessHelper$")
				commands[i].Env = append(os.Environ(), "LSP_SHARED_IMMUTABLE_ROOT="+root.Path(), "LSP_SHARED_IMMUTABLE_BYTES="+payloads[i])
				commands[i].Stdout = &outputs[i]
				commands[i].Stderr = &outputs[i]
				if err := commands[i].Start(); err != nil {
					t.Fatal(err)
				}
			}
			wins, exists := 0, 0
			for i, cmd := range commands {
				if err := cmd.Wait(); err != nil {
					t.Fatalf("child: %v %s", err, &outputs[i])
				}
				if strings.Contains(outputs[i].String(), "RESULT OK") {
					wins++
				}
				if strings.Contains(outputs[i].String(), "RESULT EXISTS") {
					exists++
				}
			}
			if wins != 1 || exists != 1 {
				t.Fatalf("wins=%d exists=%d outputs=%s/%s", wins, exists, &outputs[0], &outputs[1])
			}
			raw, err := os.ReadFile(filepath.Join(root.Path(), "winner"))
			if err != nil || (string(raw) != "first" && string(raw) != "other") {
				t.Fatalf("winner %q %v", raw, err)
			}
			entries, err := os.ReadDir(root.Path())
			if err != nil || len(entries) != 1 {
				t.Fatalf("stage residue: %v %v", entries, err)
			}
		})
	}
}

func TestSharedImmutableGenerationRequiredSyncFailure(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	reached := false
	ops := immutablePublicationOps{trace: func(selector string, e TraceEvent) {
		if strings.HasSuffix(selector, "/artifact.json") && e.Stage == "EXIT" && e.Reason == "PUBLISHED" {
			reached = true
			if err := root.file.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}}
	result := NewPublisher().publishVerifiedGenerationContext(context.Background(), root, []byte("artifact"), "fixture", ops)
	root.file = nil // the test, not publication, closed this borrowed descriptor
	if !reached || result.Receipt != nil || result.Failure == nil || result.Failure.Stage != "root-sync" || !errors.Is(result.Err(), os.ErrClosed) || result.Partial == nil || !result.Partial.ArtifactCommitted || result.Partial.ReceiptCommitted || result.Partial.SelectorCommitted {
		t.Fatalf("required sync failure was skipped: %+v / %v", result, result.Err())
	}
	if _, err := root.handle.Lstat(result.Partial.Generation + "/artifact.json"); err != nil {
		t.Fatal("installed artifact lost", err)
	}
	if _, err := root.handle.Lstat(result.Partial.Generation + ".selector.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("selector installed despite required sync failure", err)
	}
}

func TestSharedImmutableGenerationIncompleteReuseRefused(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	p := NewPublisher()
	raw := []byte("artifact")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ops := immutablePublicationOps{trace: func(selector string, e TraceEvent) {
		if strings.HasSuffix(selector, "/artifact.json") && e.Stage == "NO_REPLACE" {
			cancel()
		}
	}}
	first := p.publishVerifiedGenerationContext(ctx, root, raw, "fixture", ops)
	if !errors.Is(first.Err(), context.Canceled) || first.Partial == nil || !first.Partial.ArtifactCommitted {
		t.Fatal("partial fixture not established")
	}
	second := p.PublishVerifiedGeneration(root, raw, "fixture")
	if second.Receipt != nil || second.Failure == nil || second.Failure.Code != CodeTargetExists {
		t.Fatalf("incomplete generation adopted: %+v", second)
	}
	if _, err := root.handle.Lstat(first.Partial.Generation + ".selector.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("incomplete generation exposed")
	}
}

func TestSharedImmutableConcurrentFaultIsolation(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			root, err := OpenRoot(t.TempDir())
			if err != nil {
				t.Error(err)
				return
			}
			defer root.Close()
			sentinel := fmt.Errorf("link-%d", i)
			ops := immutablePublicationOps{}
			if i%2 == 0 {
				ops.link = func(*os.Root, string, string) error { return sentinel }
			}
			result := NewPublisher().publishContext(context.Background(), Request{Root: root, Selector: "out", Bytes: []byte("exact")}, ops)
			if i%2 == 0 && !errors.Is(result.Err(), sentinel) || i%2 != 0 && result.Err() != nil {
				t.Errorf("isolated result %d: %v", i, result.Err())
			}
		}(i)
	}
	wg.Wait()
}
