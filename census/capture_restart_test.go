package census

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

func restartFixture(t *testing.T) (Dependencies, string, string, RestartPointer, *provider.CaptureSession) {
	t.Helper()
	d := captureTestDeps(t)
	scope, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scope, "x.go"), []byte("package p\n"), 0600); err != nil {
		t.Fatal(err)
	}
	captureCommitFixture(t, scope)
	previous := filepath.Join(t.TempDir(), "capture.json")
	raw, _ := json.Marshal(CaptureManifest{Version: CaptureVersion, Status: "acquiring", Qualification: CaptureQualification})
	if err := os.WriteFile(previous, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p, err := ReadRestartPredecessor(ctx, previous, CaptureSnapshotToken(raw), d)
	if err != nil {
		t.Fatal(err)
	}
	destination, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	intent := RestartIntent{Version: RestartVersion, Request: "unit", Destination: destination, Previous: p.Snapshot, Mode: "explicit-fresh", ProviderSelector: "controlled-peer", Scope: provider.Scope{Workspace: scope, Roots: []string{"."}}}
	id, err := RestartExecutionBinding(intent)
	if err != nil {
		t.Fatal(err)
	}
	selected := intent.Scope
	selected.Context.ID = id
	session, err := provider.PrepareCapture(ctx, selected, nil, d.Objects.Publish)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := session.PreparedInvocation()
	if err != nil {
		t.Fatal(err)
	}
	pointer, err := ReserveRestart(ctx, d, p, intent, inv)
	if err != nil {
		t.Fatal(err)
	}
	return d, previous, destination, pointer, session
}

// These mutants retain valid object digests and matching pointers. They exercise
// preparation semantics, not accidental corruption of the publication envelope.
func restartPreparationMutants() map[string]func(*provider.CaptureInvocation) {
	return map[string]func(*provider.CaptureInvocation){
		"missing-repository":    func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository = nil },
		"clean-diagnostic":      func(inv *provider.CaptureInvocation) { inv.GitBefore.Diagnostic = "contradiction" },
		"masking-unchecked":     func(inv *provider.CaptureInvocation) { inv.GitBefore.MaskingClear = false },
		"tracked-unchecked":     func(inv *provider.CaptureInvocation) { inv.GitBefore.TrackedChecked = false },
		"tracked-status":        func(inv *provider.CaptureInvocation) { inv.GitBefore.TrackedStatus = []byte("changed") },
		"repository-version":    func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository.Version = "invalid" },
		"repository-root":       func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository.Root = "relative" },
		"repository-git-dir":    func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository.GitDir = "relative" },
		"repository-common-dir": func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository.CommonDir = "relative" },
		"repository-workspace":  func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository.Workspace = "relative" },
		"repository-requested-workspace": func(inv *provider.CaptureInvocation) {
			inv.GitBefore.Repository.RequestedWorkspace = filepath.Dir(inv.Scope.Workspace)
		},
		"repository-prefix":         func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository.Prefix = "../escape" },
		"repository-format":         func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository.ObjectFormat = "invalid" },
		"repository-commit":         func(inv *provider.CaptureInvocation) { inv.GitBefore.Repository.Commit = "invalid" },
		"missing-selected-source":   func(inv *provider.CaptureInvocation) { inv.Sources = nil },
		"enumeration-outside-scope": func(inv *provider.CaptureInvocation) { inv.Files[0].Path = "../escape" },
		"selected-file":             func(inv *provider.CaptureInvocation) { inv.Sources[0].File.Path = "other.go" },
		"object-digest":             func(inv *provider.CaptureInvocation) { inv.Sources[0].Object.Digest = "invalid" },
		"source-git":                func(inv *provider.CaptureInvocation) { inv.Sources[0].Git = nil },
		"source-path":               func(inv *provider.CaptureInvocation) { inv.Sources[0].Git.Path = "other.go" },
		"source-mode":               func(inv *provider.CaptureInvocation) { inv.Sources[0].Git.Mode = "120000" },
		"source-blob":               func(inv *provider.CaptureInvocation) { inv.Sources[0].Git.Blob = "invalid" },
		"source-length":             func(inv *provider.CaptureInvocation) { inv.Sources[0].Git.ByteLength++ },
		"source-digest":             func(inv *provider.CaptureInvocation) { inv.Sources[0].Git.Digest = identity([]byte("different")).ID },
		"retention-error":           func(inv *provider.CaptureInvocation) { inv.Sources[0].RetentionError = "failed" },
	}
}

func restartTestCommand(t *testing.T, name string, args ...string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("test command timed out: %s %v: %s", name, args, output)
	}
	return output, err
}

func TestRestartMalformedPreparedInvocation(t *testing.T) {
	binary := os.Getenv("MINIMAL_CLI_BINARY")
	if binary == "" {
		suffix, err := restartTestCommand(t, "go", "env", "GOEXE")
		if err != nil {
			t.Fatalf("go env GOEXE: %v %s", err, suffix)
		}
		binary = filepath.Join(t.TempDir(), "lsp-trace"+strings.TrimSpace(string(suffix)))
		if output, err := restartTestCommand(t, "go", "build", "-o", binary, "../cmd/lsp-trace"); err != nil {
			t.Fatalf("build inspection CLI: %v %s", err, output)
		}
	}
	if _, err := exec.LookPath(binary); err != nil {
		t.Fatalf("inspection CLI unavailable (no fallback): %v", err)
	}
	for name, mutate := range restartPreparationMutants() {
		for _, partial := range []bool{false, true} {
			t.Run(name+"/"+map[bool]string{false: "complete-request", true: "sidecar-gap"}[partial], func(t *testing.T) {
				d, previous, dest, pointer, _ := restartFixture(t)
				ctx := context.Background()
				requestPath, err := RestartRequestPath(d.Artifacts, "unit")
				if err != nil {
					t.Fatal(err)
				}
				if partial {
					if err = os.Remove(requestPath); err != nil {
						t.Fatal(err)
					}
				}
				for _, path := range []string{requestPath + ".inventory-writer", filepath.Join(dest, "capture.json.inventory-writer"), previous + ".inventory-writer"} {
					if err = os.WriteFile(path, []byte("stale owner; never take over"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				roots := []string{d.Artifacts.Path(), dest, filepath.Dir(previous)}
				healthyBefore := restartTree(t, roots...)
				healthy, err := RecoverRestart(ctx, dest, "unit", d)
				if err != nil || healthy.Status != "UNKNOWN" || healthy.Receipt != nil {
					t.Fatalf("healthy UNKNOWN control: %+v %v", healthy, err)
				}
				healthyOutput, cliErr := restartTestCommand(t, binary, "census", "inspect", dest)
				var inspected struct{ Successor *RestartRecovery }
				if cliErr != nil || json.Unmarshal(healthyOutput, &inspected) != nil || inspected.Successor == nil || inspected.Successor.Status != "UNKNOWN" || inspected.Successor.Receipt != nil {
					t.Fatalf("healthy CLI UNKNOWN control: %v %s", cliErr, healthyOutput)
				}
				if after := restartTree(t, roots...); !reflect.DeepEqual(healthyBefore, after) {
					t.Fatal("healthy recovery/inspection wrote fixture")
				}
				raw, err := publication.ReadObjectExactContext(ctx, d.Artifacts, restartReservationPrefix, pointer.Reservation)
				if err != nil {
					t.Fatal(err)
				}
				var reservation RestartReservation
				if err = json.Unmarshal(raw, &reservation); err != nil {
					t.Fatal(err)
				}
				mutate(&reservation.Invocation)
				raw, err = json.Marshal(reservation)
				if err != nil {
					t.Fatal(err)
				}
				pointer.Reservation, err = publication.StoreObjectContext(ctx, d.Artifacts, restartReservationPrefix, raw)
				if err != nil {
					t.Fatal(err)
				}
				raw, err = json.Marshal(pointer)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dest, RestartSidecar), raw, 0600); err != nil {
					t.Fatal(err)
				}
				if !partial {
					if err = os.WriteFile(requestPath, raw, 0600); err != nil {
						t.Fatal(err)
					}
				}
				before := restartTree(t, roots...)
				publishes := 0
				d.Objects = restartObservedObjects{d.Objects, &publishes}
				got, err := RecoverRestart(ctx, dest, "unit", d)
				if err == nil || got.Receipt != nil {
					t.Errorf("malformed preparation accepted: status=%s receipt=%v error=%v", got.Status, got.Receipt, err)
				}
				output, cliErr := restartTestCommand(t, binary, "census", "inspect", dest)
				var exitErr *exec.ExitError
				if !errors.As(cliErr, &exitErr) || json.Valid(output) {
					t.Errorf("malformed CLI inspection succeeded: error=%v output=%s", cliErr, output)
				}
				if after := restartTree(t, roots...); !reflect.DeepEqual(before, after) || publishes != 0 {
					t.Fatal("rejected recovery/inspection mutated fixture")
				}
			})
		}
	}
}

func TestRestartReserveRejectsMalformedPreparation(t *testing.T) {
	for name, mutate := range restartPreparationMutants() {
		t.Run(name, func(t *testing.T) {
			oldDeps, previous, _, _, session := restartFixture(t)
			raw, err := os.ReadFile(previous)
			if err != nil {
				t.Fatal(err)
			}
			p, err := ReadRestartPredecessor(context.Background(), previous, CaptureSnapshotToken(raw), oldDeps)
			if err != nil {
				t.Fatal(err)
			}
			inv, err := session.PreparedInvocation()
			if err != nil {
				t.Fatal(err)
			}
			d := captureTestDeps(t)
			dest, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			intent := RestartIntent{Version: RestartVersion, Request: "invalid", Destination: dest, Previous: p.Snapshot, Mode: "explicit-fresh", ProviderSelector: "controlled-peer", Scope: inv.Scope}
			inv.Scope.Context.ID, err = RestartExecutionBinding(intent)
			if err != nil {
				t.Fatal(err)
			}
			mutate(&inv)
			before := restartTree(t, d.Artifacts.Path(), dest)
			if _, err = ReserveRestart(context.Background(), d, p, intent, inv); err == nil {
				t.Error("malformed preparation reserved")
			}
			if after := restartTree(t, d.Artifacts.Path(), dest); !reflect.DeepEqual(before, after) {
				t.Fatal("invalid preparation published snapshot/reservation/pointers")
			}
		})
	}
}

func TestRestartStrictPredecessor(t *testing.T) {
	d := captureTestDeps(t)
	path := filepath.Join(t.TempDir(), "capture.json")
	valid, _ := json.Marshal(CaptureManifest{Version: CaptureVersion, Status: "acquiring", Qualification: CaptureQualification})
	for name, raw := range map[string][]byte{
		"duplicate":             append([]byte(`{"Status":"acquiring",`), valid[1:]...),
		"unknown":               append([]byte(`{"Unknown":true,`), valid[1:]...),
		"null-status":           bytes.Replace(valid, []byte(`"Status":"acquiring"`), []byte(`"Status":null`), 1),
		"null-failure":          bytes.Replace(valid, []byte(`"Failure":""`), []byte(`"Failure":null`), 1),
		"unsupported":           bytes.Replace(valid, []byte(CaptureVersion), []byte("unsupported"), 1),
		"missing-field":         bytes.Replace(valid, []byte(`"Failure":"",`), nil, 1),
		"completed-without-ref": bytes.Replace(valid, []byte("acquiring"), []byte("completed"), 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadRestartPredecessor(context.Background(), path, CaptureSnapshotToken(raw), d); err == nil {
				t.Fatal("P1 malformed predecessor admitted")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(after, raw) {
				t.Fatal("P4 changed predecessor")
			}
		})
	}
	if err := os.WriteFile(path, valid, 0600); err != nil {
		t.Fatal(err)
	}
	ref := identity(valid)
	for name, tokenRaw := range map[string][]byte{
		"length":    []byte(`{"ID":"` + ref.ID + `","Bytes":1}`),
		"hash":      []byte(`{"ID":"` + identity([]byte("other")).ID + `","Bytes":` + jsonNumber(ref.Bytes) + `}`),
		"null":      []byte(`{"ID":"` + ref.ID + `","Bytes":null}`),
		"unknown":   []byte(`{"ID":"` + ref.ID + `","Bytes":` + jsonNumber(ref.Bytes) + `,"Unknown":1}`),
		"duplicate": []byte(`{"ID":"` + ref.ID + `","Bytes":` + jsonNumber(ref.Bytes) + `,"Bytes":` + jsonNumber(ref.Bytes) + `}`),
	} {
		t.Run("token-"+name, func(t *testing.T) {
			if _, err := ReadRestartPredecessor(context.Background(), path, base64.RawURLEncoding.EncodeToString(tokenRaw), d); err == nil {
				t.Fatal("P1 invalid token admitted")
			}
		})
	}
}
func jsonNumber(n int) string { raw, _ := json.Marshal(n); return string(raw) }

func TestRestartRecoveryCorrespondence(t *testing.T) {
	ctx := context.Background()
	d, previous, dest, pointer, session := restartFixture(t)
	old, _ := os.ReadFile(previous)
	unknown, err := RecoverRestart(ctx, dest, "unit", d)
	if err != nil || unknown.Status != "UNKNOWN" || unknown.Receipt != nil {
		t.Fatalf("P3 unknown: %+v %v", unknown, err)
	}
	manifest, err := CaptureIndependent(ctx, filepath.Join(dest, "capture.json"), d, func(context.Context) (provider.CaptureResult, error) {
		e := errors.New("controlled no-provider failure")
		return session.Finish(e), e
	})
	if err == nil || manifest.Status != "failed" || manifest.Evidence == nil {
		t.Fatalf("P4 failed retention: %+v %v", manifest, err)
	}
	recovery, err := PublishRestartReceipt(ctx, dest, "unit", d)
	if err != nil || recovery.Status != "failed" || recovery.Receipt.EvidenceStatus != "AVAILABLE" {
		t.Fatalf("P3 failed recovery: %+v %v", recovery, err)
	}
	if _, err := RecoverRestart(ctx, dest, "other", d); err == nil {
		t.Fatal("P1 wrong request admitted")
	}
	// Ordinary mutation of any referenced layer is detected by exact digest/length.
	reqName, _ := RestartRequestName("unit")
	paths := []string{
		filepath.Join(dest, RestartSidecar),
		filepath.Join(d.Artifacts.Path(), reqName),
		filepath.Join(d.Artifacts.Path(), restartReservationPrefix+pointer.Reservation.ID+".json"),
		filepath.Join(d.Artifacts.Path(), restartSnapshotPrefix+identity(old).ID+".json"),
		filepath.Join(d.Artifacts.Path(), CaptureArtifactPrefix+manifest.Evidence.ID+".json"),
		filepath.Join(d.Artifacts.Path(), restartReceiptPrefix+pointer.Reservation.ID+".json"),
		filepath.Join(dest, "capture.json"),
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			raw, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(path, append(raw, []byte(`null`)...), 0600); e != nil {
				t.Fatal(e)
			}
			if _, e = RecoverRestart(ctx, dest, "unit", d); e == nil {
				t.Fatal("P3 corrupt layer admitted")
			}
			if e = os.WriteFile(path, raw, 0600); e != nil {
				t.Fatal(e)
			}
		})
	}
	// A coherent new reservation with a changed invocation must not bind the old
	// terminal capture. Updating all reservation references cannot bypass equality.
	resRaw, err := publication.ReadObjectExactContext(ctx, d.Artifacts, restartReservationPrefix, pointer.Reservation)
	if err != nil {
		t.Fatal(err)
	}
	var r RestartReservation
	if err = json.Unmarshal(resRaw, &r); err != nil {
		t.Fatal(err)
	}
	originalPointer, _ := json.Marshal(pointer)
	originalRequest, _ := os.ReadFile(filepath.Join(d.Artifacts.Path(), reqName))
	for _, change := range []string{"context", "source-pin", "plan-limit"} {
		t.Run(change, func(t *testing.T) {
			var changed RestartReservation
			_ = json.Unmarshal(resRaw, &changed)
			switch change {
			case "context":
				changed.Invocation.Scope.Context.ID = "wrong"
			case "source-pin":
				changed.Invocation.Sources[0].Git.Blob = identity([]byte("wrong")).ID
			case "plan-limit":
				changed.Intent.Scope.Limits.MaxNodes++
				changed.Invocation.Scope.Limits.MaxNodes++
				binding, e := RestartExecutionBinding(changed.Intent)
				if e != nil {
					t.Fatal(e)
				}
				changed.Execution = binding
				changed.Invocation.Scope.Context.ID = binding
			}
			raw, _ := json.Marshal(changed)
			ref, e := publication.StoreObjectContext(ctx, d.Artifacts, restartReservationPrefix, raw)
			if e != nil {
				t.Fatal(e)
			}
			p := pointer
			p.Reservation = ref
			b, _ := json.Marshal(p)
			for _, path := range []string{filepath.Join(dest, RestartSidecar), filepath.Join(d.Artifacts.Path(), reqName)} {
				if e = os.WriteFile(path, b, 0600); e != nil {
					t.Fatal(e)
				}
			}
			if _, e = RecoverRestart(ctx, dest, "unit", d); e == nil {
				t.Fatal("P3 changed reservation/terminal binding admitted")
			}
			if e = os.WriteFile(filepath.Join(dest, RestartSidecar), originalPointer, 0600); e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(filepath.Join(d.Artifacts.Path(), reqName), originalRequest, 0600); e != nil {
				t.Fatal(e)
			}
		})
	}
	again, err := RecoverRestart(ctx, dest, "unit", d)
	if err != nil || !reflectReceipt(again, recovery) {
		t.Fatalf("P3 restore failed: %v", err)
	}
	after, _ := os.ReadFile(previous)
	if !bytes.Equal(old, after) {
		t.Fatal("P4 predecessor changed")
	}
}
func reflectReceipt(a, b RestartRecovery) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// restartTree records contents and metadata, including directories, so recovery
// cannot silently create an artifact or touch a stale guard. Access time is not
// included: reading is allowed. The roots are disposable fixture paths only.
func restartTree(t *testing.T, roots ...string) map[string]struct {
	Mode     os.FileMode
	Modified time.Time
	Raw      string
} {
	t.Helper()
	out := make(map[string]struct {
		Mode     os.FileMode
		Modified time.Time
		Raw      string
	})
	for _, root := range roots {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			var raw []byte
			if info.Mode().IsRegular() {
				raw, err = os.ReadFile(path)
				if err != nil {
					return err
				}
			}
			out[path] = struct {
				Mode     os.FileMode
				Modified time.Time
				Raw      string
			}{info.Mode(), info.ModTime(), string(raw)}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestRestartIncompletePublication(t *testing.T) {
	d, previous, dest, _, _ := restartFixture(t)
	requestPath, err := RestartRequestPath(d.Artifacts, "unit")
	if err != nil {
		t.Fatal(err)
	}
	// ReserveRestart produced legitimate exact snapshot/reservation and both
	// pointers. Remove only the store pointer to model the publication cutpoint.
	if err = os.Remove(requestPath); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{requestPath + ".inventory-writer", filepath.Join(dest, "capture.json.inventory-writer"), previous + ".inventory-writer"} {
		if err = os.WriteFile(path, []byte("stale owner; never take over"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	roots := []string{d.Artifacts.Path(), dest, filepath.Dir(previous)}
	before := restartTree(t, roots...)
	publishes := 0
	d.Objects = restartObservedObjects{d.Objects, &publishes}
	t.Cleanup(func() {
		if after := restartTree(t, roots...); !reflect.DeepEqual(before, after) {
			t.Error("P2 recovery changed fixture bytes, membership, modes or mtimes")
		}
		if publishes != 0 {
			t.Errorf("P2 recovery published %d source objects", publishes)
		}
	})
	var first RestartRecovery
	for i := 0; i < 3; i++ {
		got, err := RecoverRestart(context.Background(), dest, "unit", d)
		if err != nil || got.Status != "UNKNOWN" || got.Receipt != nil || got.Qualification == "" {
			t.Fatalf("P1 cutpoint: want explicit UNKNOWN without receipt, got %+v error %v", got, err)
		}
		if i == 0 {
			first = got
		} else if !reflectReceipt(first, got) {
			t.Fatal("P2 repeated recovery changed output")
		}
		if after := restartTree(t, roots...); !reflect.DeepEqual(before, after) {
			t.Fatal("P2 recovery changed fixture bytes, membership, modes or mtimes")
		}
	}
}

type restartObservedObjects struct {
	Objects
	publishes *int
}

func (o restartObservedObjects) Publish(raw []byte) (sourceobject.Identity, error) {
	(*o.publishes)++
	return o.Objects.Publish(raw)
}

// Exercise the read-result seam without mode-bit assumptions (which fail under
// elevated users), numeric errno values, or platform dispatch. Actual nonregular
// request reads are also exercised through RecoverRestart below.
func TestRestartRequestAbsence(t *testing.T) {
	name, _ := RestartRequestName("unit")
	missing := &os.PathError{Op: "read", Path: name, Err: os.ErrNotExist}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"missing-request", missing, true},
		{"permission", &os.PathError{Op: "read", Path: name, Err: os.ErrPermission}, false},
		{"other-io", &os.PathError{Op: "read", Path: name, Err: errors.New("controlled read failure")}, false},
		{"other-path", &os.PathError{Op: "read", Path: "dependency", Err: os.ErrNotExist}, false},
		{"joined-close", errors.Join(missing, errors.New("close failed")), false},
		{"joined-only", errors.Join(missing), false},
		{"joined-cause", &os.PathError{Op: "read", Path: name, Err: errors.Join(os.ErrNotExist, os.ErrPermission)}, false},
		{"bare-missing", os.ErrNotExist, false},
		{"canceled", context.Canceled, false},
		{"no-error", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := restartRequestAbsent(tc.err, name); got != tc.want {
				t.Fatalf("P1 absence classification = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRestartIncompleteRejected(t *testing.T) {
	// Rebind edited reservation/snapshot objects through the normal immutable
	// publisher, so malformed canonical fields cannot hide behind digest failure.
	mutateLayer := func(t *testing.T, d Dependencies, dest string, p RestartPointer, layer string, change func([]byte) []byte) {
		t.Helper()
		res, err := publication.ReadObjectExactContext(context.Background(), d.Artifacts, restartReservationPrefix, p.Reservation)
		if err != nil {
			t.Fatal(err)
		}
		var r RestartReservation
		if err = json.Unmarshal(res, &r); err != nil {
			t.Fatal(err)
		}
		switch layer {
		case "sidecar":
			raw, _ := json.Marshal(p)
			if err = os.WriteFile(filepath.Join(dest, RestartSidecar), change(raw), 0600); err != nil {
				t.Fatal(err)
			}
			return
		case "snapshot":
			old, e := publication.ReadObjectExactContext(context.Background(), d.Artifacts, restartSnapshotPrefix, r.Intent.Previous)
			if e != nil {
				t.Fatal(e)
			}
			r.Intent.Previous, err = publication.StoreObjectContext(context.Background(), d.Artifacts, restartSnapshotPrefix, change(old))
			if err != nil {
				t.Fatal(err)
			}
			r.Execution, err = RestartExecutionBinding(r.Intent)
			if err != nil {
				t.Fatal(err)
			}
			r.Invocation.Scope.Context.ID = r.Execution
			res, _ = json.Marshal(r)
		case "reservation":
			res = change(res)
		default:
			t.Fatal("unknown fixture layer")
		}
		p.Reservation, err = publication.StoreObjectContext(context.Background(), d.Artifacts, restartReservationPrefix, res)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(p)
		if err = os.WriteFile(filepath.Join(dest, RestartSidecar), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	type control struct {
		name    string
		change  func(*testing.T, Dependencies, string, string, RestartPointer)
		request string
	}
	var controls []control
	for _, layer := range []string{"sidecar", "reservation", "snapshot"} {
		version := RestartVersion
		if layer == "snapshot" {
			version = CaptureVersion
		}
		for name, change := range map[string]func([]byte) []byte{
			"duplicate": func(raw []byte) []byte { return append([]byte(`{"Version":"`+version+`",`), raw[1:]...) },
			"unknown":   func(raw []byte) []byte { return append([]byte(`{"Unknown":true,`), raw[1:]...) },
			"null": func(raw []byte) []byte {
				return bytes.Replace(raw, []byte(`"Version":"`+version+`"`), []byte(`"Version":null`), 1)
			},
			"missing":   func(raw []byte) []byte { return bytes.Replace(raw, []byte(`"Version":"`+version+`",`), nil, 1) },
			"malformed": func(raw []byte) []byte { return append(raw, 'x') },
		} {
			controls = append(controls, control{name: layer + "-" + name, change: func(t *testing.T, d Dependencies, dest, _ string, p RestartPointer) {
				mutateLayer(t, d, dest, p, layer, change)
			}})
		}
	}
	for _, layer := range []string{"sidecar", "reservation", "snapshot"} {
		for _, defect := range []string{"absent", "length", "digest"} {
			controls = append(controls, control{name: layer + "-" + defect, change: func(t *testing.T, d Dependencies, dest, previous string, p RestartPointer) {
				path := filepath.Join(dest, RestartSidecar)
				if layer == "reservation" {
					path = filepath.Join(d.Artifacts.Path(), restartReservationPrefix+p.Reservation.ID+".json")
				}
				if layer == "snapshot" {
					old, err := os.ReadFile(previous)
					if err != nil {
						t.Fatal(err)
					}
					path = filepath.Join(d.Artifacts.Path(), restartSnapshotPrefix+identity(old).ID+".json")
				}
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				switch defect {
				case "absent":
					err = os.Remove(path)
				case "length":
					err = os.WriteFile(path, append(raw, 'x'), 0600)
				case "digest":
					raw[0] = '['
					err = os.WriteFile(path, raw, 0600)
				}
				if err != nil {
					t.Fatal(err)
				}
			}})
		}
	}
	for _, field := range []string{"request", "destination", "execution", "invocation", "comparison", "previous-length", "previous-digest", "previous-raw"} {
		controls = append(controls, control{name: "reservation-" + field, change: func(t *testing.T, d Dependencies, dest, _ string, p RestartPointer) {
			mutateLayer(t, d, dest, p, "reservation", func(raw []byte) []byte {
				var r RestartReservation
				if err := json.Unmarshal(raw, &r); err != nil {
					t.Fatal(err)
				}
				switch field {
				case "request":
					r.Intent.Request = "other"
				case "destination":
					r.Intent.Destination = filepath.Dir(dest)
				case "execution":
					r.Execution = "wrong"
				case "invocation":
					r.Invocation.Scope.Context.ID = "wrong"
				case "comparison":
					r.SelectionComparison = "SAME"
				case "previous-length":
					r.Intent.Previous.Bytes++
				case "previous-digest":
					r.Intent.Previous.ID = identity([]byte("different")).ID
				case "previous-raw":
					path := filepath.Join(d.Artifacts.Path(), restartSnapshotPrefix+r.Intent.Previous.ID+".json")
					old, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					// Semantically equivalent whitespace is not the exact old raw snapshot.
					if err = os.WriteFile(path, append([]byte(" "), old...), 0600); err != nil {
						t.Fatal(err)
					}
					r.Intent.Previous.Bytes++
				}
				changed, _ := json.Marshal(r)
				return changed
			})
		}})
	}
	controls = append(controls,
		control{name: "wrong-request", request: "other"},
		control{name: "wrong-store", change: func(t *testing.T, d Dependencies, dest, _ string, p RestartPointer) {
			mutateLayer(t, d, dest, p, "sidecar", func(raw []byte) []byte { p.Store = filepath.Dir(p.Store); b, _ := json.Marshal(p); return b })
		}},
		control{name: "request-directory", change: func(t *testing.T, d Dependencies, _, _ string, _ RestartPointer) {
			path, _ := RestartRequestPath(d.Artifacts, "unit")
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
		}},
		control{name: "request-conflict", change: func(t *testing.T, d Dependencies, _, _ string, p RestartPointer) {
			path, _ := RestartRequestPath(d.Artifacts, "unit")
			p.Request = "evil"
			raw, _ := json.Marshal(p)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}},
	)
	for _, tc := range controls {
		t.Run(tc.name, func(t *testing.T) {
			d, previous, dest, p, _ := restartFixture(t)
			path, _ := RestartRequestPath(d.Artifacts, "unit")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if tc.change != nil {
				tc.change(t, d, dest, previous, p)
			}
			request := tc.request
			if request == "" {
				request = "unit"
			}
			roots := []string{d.Artifacts.Path(), dest, filepath.Dir(previous)}
			before := restartTree(t, roots...)
			got, err := RecoverRestart(context.Background(), dest, request, d)
			if err == nil || got.Receipt != nil {
				t.Fatalf("P1 corrupt/inaccessible correspondence admitted: %+v %v", got, err)
			}
			if after := restartTree(t, roots...); !reflect.DeepEqual(before, after) {
				t.Fatal("P2 rejected recovery mutated fixture")
			}
		})
	}
}

func TestRestartIncompleteTerminal(t *testing.T) {
	for _, status := range []string{"acquiring", "completed", "failed", "canceled", "malformed"} {
		for _, storedReceipt := range []bool{false, true} {
			t.Run(status+"/receipt-"+map[bool]string{false: "absent", true: "present"}[storedReceipt], func(t *testing.T) {
				d, previous, dest, p, _ := restartFixture(t)
				m := CaptureManifest{Version: CaptureVersion, Status: status, Qualification: CaptureQualification}
				if status == "failed" || status == "canceled" {
					m.Failure = "controlled unavailable terminal"
				}
				raw, _ := json.Marshal(m)
				if status == "malformed" {
					raw = []byte("{")
				}
				if err := os.WriteFile(filepath.Join(dest, "capture.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
				if storedReceipt {
					if err := os.WriteFile(filepath.Join(d.Artifacts.Path(), restartReceiptPrefix+p.Reservation.ID+".json"), []byte(`{}`), 0600); err != nil {
						t.Fatal(err)
					}
				}
				path, _ := RestartRequestPath(d.Artifacts, "unit")
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				roots := []string{d.Artifacts.Path(), dest, filepath.Dir(previous)}
				before := restartTree(t, roots...)
				got, err := RecoverRestart(context.Background(), dest, "unit", d)
				if err == nil || got.Receipt != nil {
					t.Fatalf("P1 contradictory terminal became recovery: %+v %v", got, err)
				}
				if after := restartTree(t, roots...); !reflect.DeepEqual(before, after) {
					t.Fatal("P2 terminal recovery mutated fixture")
				}
			})
		}
	}
	// A receipt by itself contradicts the incomplete publication as well.
	t.Run("receipt-only", func(t *testing.T) {
		d, _, dest, p, _ := restartFixture(t)
		path, _ := RestartRequestPath(d.Artifacts, "unit")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d.Artifacts.Path(), restartReceiptPrefix+p.Reservation.ID+".json"), []byte(`{}`), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := RecoverRestart(context.Background(), dest, "unit", d); err == nil || got.Receipt != nil {
			t.Fatalf("P1 receipt-only admitted: %+v %v", got, err)
		}
	})
}

func TestRestartCompleteReceipts(t *testing.T) {
	for _, status := range []string{"completed", "failed", "canceled"} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			var d Dependencies
			var previous, dest string
			var p RestartPointer
			callbackCalls := 0
			if status == "completed" {
				// Reuse the controlled in-memory protocol fixture; no installed or
				// external provider is launched. Bind its actual invocation to this
				// intent before execution, then retain its exact terminal bytes.
				var err error
				dest, err = filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				previous = filepath.Join(t.TempDir(), "capture.json")
				old, _ := json.Marshal(CaptureManifest{Version: CaptureVersion, Status: "acquiring", Qualification: CaptureQualification})
				if err = os.WriteFile(previous, old, 0600); err != nil {
					t.Fatal(err)
				}
				intent := RestartIntent{Version: RestartVersion, Request: "unit", Destination: dest, Previous: identity(old), Mode: "explicit-fresh", ProviderSelector: "controlled-peer"}
				var manifestPath string
				d, manifestPath, _ = captureSymbolFixtureConfigured(t, "package p\n", `{}`, false, nil, nil, func(scope *provider.Scope, _ *provider.CapturePlan) {
					callbackCalls++
					intent.Scope = *scope
					id, err := RestartExecutionBinding(intent)
					if err != nil {
						t.Fatal(err)
					}
					scope.Context.ID = id
				})
				predecessor, err := ReadRestartPredecessor(ctx, previous, CaptureSnapshotToken(old), d)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := os.ReadFile(manifestPath)
				if err != nil {
					t.Fatal(err)
				}
				inspection, err := restartManifest(ctx, raw, d)
				if err != nil || inspection.Invocation == nil || inspection.Manifest.Status != status {
					t.Fatalf("complete fixture: %+v %v", inspection, err)
				}
				p, err = ReserveRestart(ctx, d, predecessor, intent, *inspection.Invocation)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dest, "capture.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				var session *provider.CaptureSession
				d, previous, dest, p, session = restartFixture(t)
				cause := errors.New("controlled terminal failure")
				captureCtx, cancel := context.WithCancel(ctx)
				defer cancel()
				if status == "canceled" {
					inv, err := session.PreparedInvocation()
					if err != nil {
						t.Fatal(err)
					}
					session, err = provider.PrepareCapture(captureCtx, inv.Scope, inv.Plan, d.Objects.Publish)
					if err != nil {
						t.Fatal(err)
					}
					cause = context.Canceled
				}
				manifest, err := CaptureIndependent(captureCtx, filepath.Join(dest, "capture.json"), d, func(context.Context) (provider.CaptureResult, error) {
					callbackCalls++
					if status == "canceled" {
						cancel()
					}
					return session.Finish(cause), cause
				})
				if err == nil || manifest.Status != status || manifest.Evidence == nil {
					t.Fatalf("terminal fixture: %+v %v", manifest, err)
				}
			}
			// Compare both reconstruction before publication and exact published
			// receipts. Recovery itself must not invoke any setup callback again.
			first, err := RecoverRestart(ctx, dest, "unit", d)
			if err != nil || first.Status != status || first.Receipt == nil {
				t.Fatalf("P1 complete terminal: %+v %v", first, err)
			}
			published, err := PublishRestartReceipt(ctx, dest, "unit", d)
			if err != nil || !reflectReceipt(first, published) {
				t.Fatalf("P1 published receipt changed: %+v %v", published, err)
			}
			stored, err := os.ReadFile(filepath.Join(d.Artifacts.Path(), restartReceiptPrefix+p.Reservation.ID+".json"))
			if err != nil {
				t.Fatal(err)
			}
			expected, _ := json.Marshal(first.Receipt)
			if !bytes.Equal(stored, expected) {
				t.Fatal("P1 stored receipt differs")
			}
			roots := []string{d.Artifacts.Path(), dest, filepath.Dir(previous)}
			before := restartTree(t, roots...)
			publishes := 0
			d.Objects = restartObservedObjects{d.Objects, &publishes}
			for i := 0; i < 3; i++ {
				got, err := RecoverRestart(ctx, dest, "unit", d)
				if err != nil || !reflectReceipt(first, got) {
					t.Fatalf("P1 complete recovery changed: %+v %v", got, err)
				}
			}
			if publishes != 0 || callbackCalls != 1 {
				t.Fatalf("P2 recovery effects: publishes=%d fixture callbacks=%d", publishes, callbackCalls)
			}
			if after := restartTree(t, roots...); !reflect.DeepEqual(before, after) {
				t.Fatal("P2 complete recovery mutated fixture")
			}
			// Even an otherwise fully valid terminal and receipt cannot make an
			// absent store request pointer successful (or error-free UNKNOWN).
			path, _ := RestartRequestPath(d.Artifacts, "unit")
			if err = os.Remove(path); err != nil {
				t.Fatal(err)
			}
			before = restartTree(t, roots...)
			got, err := RecoverRestart(ctx, dest, "unit", d)
			if err == nil || got.Receipt != nil {
				t.Fatalf("P1 valid terminal without correspondence admitted: %+v %v", got, err)
			}
			if after := restartTree(t, roots...); !reflect.DeepEqual(before, after) {
				t.Fatal("P2 incomplete terminal recovery mutated fixture")
			}
		})
	}
}

func TestRestartCompleteAcquiring(t *testing.T) {
	d, _, dest, _, _ := restartFixture(t)
	raw, _ := json.Marshal(CaptureManifest{Version: CaptureVersion, Status: "acquiring", Qualification: CaptureQualification})
	if err := os.WriteFile(filepath.Join(dest, "capture.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := RecoverRestart(context.Background(), dest, "unit", d)
	if err != nil || got.Status != "UNKNOWN" || got.Receipt != nil {
		t.Fatalf("P1 complete acquiring: %+v %v", got, err)
	}
}

func TestRestartUnavailableFailure(t *testing.T) {
	d, _, dest, _, _ := restartFixture(t)
	raw, _ := json.Marshal(CaptureManifest{Version: CaptureVersion, Status: "failed", Failure: "capture retention failed; no usable reference", Qualification: CaptureQualification})
	if err := os.WriteFile(filepath.Join(dest, "capture.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := RecoverRestart(context.Background(), dest, "unit", d)
	if err != nil || r.Status != "failed" || r.Receipt == nil || r.Receipt.EvidenceStatus != "UNAVAILABLE" {
		t.Fatalf("P3 unavailable failure: %+v %v", r, err)
	}
}
