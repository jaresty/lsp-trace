//go:build darwin || linux

package main

// This file is deliberately standard-library-only: its pure tests can be run as
// an explicit file set without linking package init, SELF, HTTP or native tests.
import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

type hostedRetainedCLIReceipt struct {
	PID, WaitPID, Exit                   int
	Started, Waited, TimedOut, Cancelled bool
	StartError, WaitError                string
}

func (r hostedRetainedCLIReceipt) success() error {
	if !r.Started || r.PID <= 0 || !r.Waited || r.WaitPID != r.PID || r.Exit != 0 || r.TimedOut || r.Cancelled || r.StartError != "" || r.WaitError != "" {
		return fmt.Errorf("incomplete or unsuccessful CLI receipt: %+v", r)
	}
	return nil
}

// Values are supplied unchanged from hostedRetainedFixtureOptions. No defaults,
// timeout flags, server overrides, shell parsing or extra funding live here.
func hostedRetainedStartArgv(workspace, root, profile, interpreter, reviewer string, storage, h, batches, queries uint64, sources []string) []string {
	a := []string{"lsp-trace", "census", workspace, "--publication-root", root, "--profile", profile, "--interpreter", interpreter, "--reviewer", reviewer,
		"--storage-bytes", strconv.FormatUint(storage, 10), "--acquisition-bytes", strconv.FormatUint(h, 10), "--acquisition-batches", strconv.FormatUint(batches, 10), "--acquisition-queries", strconv.FormatUint(queries, 10)}
	for _, source := range sources {
		a = append(a, "--source", source)
	}
	return a
}

// The fixture supplies its canonical publication parent and the production
// namespace constant, never a path taken from an unvalidated owner response.
func hostedRetainedExpectedStore(publicationRoot, namespace string) string {
	return filepath.Join(publicationRoot, namespace)
}

func hostedRetainedStoreMatches(actual, expected string) bool {
	return actual == expected
}

func hostedRetainedOperationArgv(actual, expected []string) ([]string, error) {
	if len(actual) < 2 || actual[0] != "lsp-trace" || !reflect.DeepEqual(actual, expected) {
		return nil, errors.New("operation argv binding mismatch")
	}
	return append([]string(nil), actual...), nil
}

// The caller supplies the actual production envelope type. Reject unknown
// fields, duplicate object keys (including nested keys), null and trailing data.
func hostedRetainedDecode(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	var value func() error
	value = func() error {
		token, err := d.Token()
		if err != nil {
			return err
		}
		delimiter, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delimiter {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return err
				}
				k, ok := key.(string)
				if !ok || seen[k] {
					return errors.New("duplicate JSON key")
				}
				seen[k] = true
				if err := value(); err != nil {
					return err
				}
			}
		case '[':
			for d.More() {
				if err := value(); err != nil {
					return err
				}
			}
		default:
			return errors.New("unexpected JSON delimiter")
		}
		_, err = d.Token()
		return err
	}
	if err := value(); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	if b := bytes.TrimSpace(raw); len(b) == 0 || b[0] != '{' {
		return errors.New("expected JSON object envelope")
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	return nil
}

func hostedRetainedBinding(run, head, wantRun, wantHead string) error {
	if run == "" || head == "" || run != wantRun || head != wantHead {
		return errors.New("run/head binding mismatch")
	}
	return nil
}

// Progress is acquisition credit only, not semantic authority or downstream
// completion. Unknown is transported unchanged, never interpreted as zero.
func hostedRetainedProgress(retained, selected uint64, done bool) error {
	if retained > selected || done != (retained == selected) {
		return errors.New("false acquisition completion")
	}
	return nil
}

func TestHostedRetainedCLIReceiptPure(t *testing.T) {
	good := hostedRetainedCLIReceipt{PID: 41, WaitPID: 41, Exit: 0, Started: true, Waited: true}
	if err := good.success(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*hostedRetainedCLIReceipt){
		"pid-mismatch":  func(r *hostedRetainedCLIReceipt) { r.WaitPID++ },
		"missing-pid":   func(r *hostedRetainedCLIReceipt) { r.PID = 0 },
		"unjoined":      func(r *hostedRetainedCLIReceipt) { r.Waited = false },
		"timeout":       func(r *hostedRetainedCLIReceipt) { r.TimedOut = true },
		"cancelled":     func(r *hostedRetainedCLIReceipt) { r.Cancelled = true },
		"start-failure": func(r *hostedRetainedCLIReceipt) { r.Started = false; r.StartError = "start failed" },
		"wait-error":    func(r *hostedRetainedCLIReceipt) { r.WaitError = "wait failed" },
		"nonzero":       func(r *hostedRetainedCLIReceipt) { r.Exit = 1 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			bad := good
			mutate(&bad)
			if bad.success() == nil {
				t.Fatal("receipt accepted violating state")
			}
			t.Log("receipt rejected:", name)
		})
	}
}

func TestHostedRetainedCLIArgvPure(t *testing.T) {
	a := hostedRetainedStartArgv("/private/work space", "/private/store", "gopls", "unused", "unused-reviewer", 4<<30, 123, 72, 16, []string{"."})
	want := []string{"lsp-trace", "census", "/private/work space", "--publication-root", "/private/store", "--profile", "gopls", "--interpreter", "unused", "--reviewer", "unused-reviewer", "--storage-bytes", "4294967296", "--acquisition-bytes", "123", "--acquisition-batches", "72", "--acquisition-queries", "16", "--source", "."}
	if !reflect.DeepEqual(a, want) {
		t.Fatalf("argv %q", a)
	}
	if _, err := hostedRetainedOperationArgv(a, want); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 2, 4, 14, 16, 18} {
		bad := append([]string(nil), a...)
		bad[i] += "-wrong"
		if _, err := hostedRetainedOperationArgv(bad, want); err == nil {
			t.Fatal("argv accepted drift", i)
		}
	}
}

func TestHostedRetainedCLIStorePure(t *testing.T) {
	// Fixture-equivalent canonical parents: hostedRetainedFixturePrivateRoot
	// creates the publication directory, not the durable-quota-v1 child.
	for _, fixture := range []struct{ parent, owned string }{
		{"/private/fixture/publication", "/private/fixture/publication/durable-quota-v1"},
		{"/private/fixture/nested parent/publication", "/private/fixture/nested parent/publication/durable-quota-v1"},
	} {
		t.Run(fixture.parent, func(t *testing.T) {
			want := hostedRetainedExpectedStore(fixture.parent, "durable-quota-v1")
			if want != fixture.owned || !hostedRetainedStoreMatches(fixture.owned, want) {
				t.Fatalf("initial owned store: got %q want %q", want, fixture.owned)
			}
			for _, wrong := range []string{fixture.parent, "/private/other/publication/durable-quota-v1", fixture.owned + "/child", fixture.owned + "-wrong", ""} {
				if hostedRetainedStoreMatches(wrong, want) {
					t.Fatalf("wrong owner store accepted: %q", wrong)
				}
			}
		})
	}
}

func TestHostedRetainedCLIOperationStorePure(t *testing.T) {
	const parent = "/private/fixture/publication"
	const owned = "/private/fixture/publication/durable-quota-v1"
	// Independent literal argv mirrors censusOwnerArgv's public grammar. All
	// later operations take the owned child directly; none appends it again.
	for name, operation := range map[string][]string{
		"acquire":          {"acquire", "run", "head"},
		"status":           {"status", "run"},
		"inspect-retained": {"inspect-retained", "run", "head"},
		"inspect-previous": {"inspect-retained", "run", "head", "previous-id", "42"},
	} {
		t.Run(name, func(t *testing.T) {
			want := append([]string{"lsp-trace", "census", "durable"}, operation...)
			want = append(want, "--store", owned)
			actual := append([]string(nil), want...)
			if _, err := hostedRetainedOperationArgv(actual, want); err != nil {
				t.Fatal(err)
			}
			for _, wrong := range []string{parent, "/private/other/publication/durable-quota-v1", owned + "/durable-quota-v1"} {
				bad := append([]string(nil), actual...)
				bad[len(bad)-1] = wrong
				if _, err := hostedRetainedOperationArgv(bad, want); err == nil {
					t.Fatalf("wrong operation store accepted: %q", wrong)
				}
			}
			// Run and, where present, head/previous selectors remain exact too.
			for i := 4; i < len(actual)-2; i++ {
				bad := append([]string(nil), actual...)
				bad[i] += "-wrong"
				if _, err := hostedRetainedOperationArgv(bad, want); err == nil {
					t.Fatalf("operation identity drift accepted at %d", i)
				}
			}
		})
	}
}

func TestHostedRetainedCLIDecodePure(t *testing.T) {
	// Generic parser contract only; the native root instantiates this decoder with
	// censusOwnerView and the actual InventoryRetainedInspectionDataV1 envelope.
	type envelope struct {
		RunID, Head string
		Operations  map[string][]string
	}
	valid := `{"RunID":"run","Head":"head","Operations":{"status":["lsp-trace","census"]}}`
	var got envelope
	if err := hostedRetainedDecode([]byte(valid), &got); err != nil {
		t.Fatal(err)
	}
	if err := hostedRetainedBinding(got.RunID, got.Head, "run", "head"); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{"malformed": "{", "trailing": valid + ` {}`, "unknown": `{"RunID":"run","Head":"head","unexpected":1}`, "duplicate": `{"RunID":"run","RunID":"other"}`, "nested-duplicate": `{"Operations":{"status":[],"status":[]}}`, "null": "null"} {
		t.Run(name, func(t *testing.T) {
			var v envelope
			if hostedRetainedDecode([]byte(raw), &v) == nil {
				t.Fatal("decoder accepted violating state")
			}
			t.Log("decoder rejected:", name)
		})
	}
	for _, pair := range [][2]string{{"other", "head"}, {"run", "other"}, {"", "head"}, {"run", ""}} {
		if hostedRetainedBinding(pair[0], pair[1], "run", "head") == nil {
			t.Fatal("binding accepted drift", pair)
		}
	}
}

func TestHostedRetainedCLIProgressPure(t *testing.T) {
	for _, n := range []uint64{0, 1, 2} {
		if err := hostedRetainedProgress(n, 2, n == 2); err != nil {
			t.Fatal(err)
		}
		if hostedRetainedProgress(n, 2, n != 2) == nil {
			t.Fatal("false completion accepted", n)
		}
	}
	if hostedRetainedProgress(3, 2, true) == nil {
		t.Fatal("overcount accepted")
	}
}
