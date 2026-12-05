//go:build darwin

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pilot "lsp-trace/internal/censuslineagepilot"
	"lsp-trace/internal/manageddiagnostic"
	product "lsp-trace/internal/privatehostproductv3"
)

const applicationFailureSecret = "CONTROLLED_SECRET_NOT_DIAGNOSTIC_CONTENT"

// Controlled Go stdio child only: no external provider, model or network.
func applicationFailureFixture(t *testing.T) (hostProductRequestV3, string, os.FileInfo) {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(root, 0700); e != nil {
		t.Fatal(e)
	}
	aux := filepath.Join(root, "auxiliary")
	if e = os.Mkdir(aux, 0700); e != nil {
		t.Fatal(e)
	}
	d := pilot.Digest([]byte("controlled failure binding"))
	r := hostProductRequestV3{AuxiliaryRoot: aux, Configuration: product.Config{Application: d, ScopeSHA256: d, ProducerConfigSHA256: d}}
	st, e := os.Lstat(root)
	if e != nil {
		t.Fatal(e)
	}
	return r, root, st
}
func writeApplicationFailureFixture(t *testing.T, r hostProductRequestV3, phase string, cause error) []byte {
	t.Helper()
	st, e := os.Lstat(r.AuxiliaryRoot)
	if e != nil {
		t.Fatal(e)
	}
	code := 1
	if e = publishApplicationFailure(context.Background(), r, st, newApplicationFailure(r), phase, cause, &code, 1, 1, true, false); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(r.AuxiliaryRoot, applicationFailureSelector))
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestApplicationFailureClosedReceipt(t *testing.T) {
	for _, phase := range []string{"ORIGINAL_SESSION_START", "ORIGINAL_SESSION_LEASE", "ORIGINAL_CENSUS_DISCOVERY", "ORIGINAL_DISCOVERY_BINDING", "ORIGINAL_CAPTURE_BATCH", "ORIGINAL_PAGED_OWNER", "ORIGINAL_PAGES", "ORIGINAL_CHECKPOINT_EXPORT", "ORIGINAL_TRANSFER"} {
		t.Run(phase, func(t *testing.T) {
			r, root, st := applicationFailureFixture(t)
			b := writeApplicationFailureFixture(t, r, phase, errors.New(applicationFailureSecret))
			p := loadApplicationFailure(root, st, r)
			if p.Status != "AVAILABLE" || p.Phase != phase || p.Class != "UNKNOWN" || p.StartupStatus != "UNAVAILABLE" || bytes.Contains(b, []byte(applicationFailureSecret)) {
				t.Fatalf("ASSERT_APPLICATION_FAILURE_CLOSED A-fail %+v", p)
			}
			t.Log("ASSERT_APPLICATION_FAILURE_CLOSED A-pass")
		})
	}
}
func TestApplicationFailureRejectsUnsafe(t *testing.T) {
	for _, kind := range []string{"missing", "foreign-request", "foreign-product", "foreign-scope", "foreign-producer", "unknown", "duplicate", "oversize", "wrong-mode", "symlink", "hardlink", "aux-symlink", "root-replaced", "aux-mode", "startup-foreign", "startup-duplicate", "startup-oversize"} {
		t.Run(kind, func(t *testing.T) {
			r, root, st := applicationFailureFixture(t)
			b := writeApplicationFailureFixture(t, r, "ORIGINAL_CAPTURE_BATCH", nil)
			path := filepath.Join(r.AuxiliaryRoot, applicationFailureSelector)
			var f applicationFailure
			_ = json.Unmarshal(b, &f)
			switch kind {
			case "missing":
				_ = os.Remove(path)
			case "foreign-request":
				f.RequestSHA256 = pilot.Digest([]byte("foreign"))
			case "foreign-product":
				f.ProductApplication = pilot.Digest([]byte("foreign"))
			case "foreign-scope":
				f.ScopeSHA256 = pilot.Digest([]byte("foreign"))
			case "foreign-producer":
				f.ProducerConfigSHA256 = pilot.Digest([]byte("foreign"))
			case "unknown":
				f.Phase = applicationFailureSecret
			case "duplicate":
				b = append([]byte(`{"Phase":"ORIGINAL_CAPTURE_BATCH",`), b[1:]...)
			case "oversize":
				b = bytes.Repeat([]byte("x"), 4097)
			case "wrong-mode":
				_ = os.Chmod(path, 0644)
			case "symlink":
				_ = os.Rename(path, path+".other")
				_ = os.Symlink(path+".other", path)
			case "hardlink":
				_ = os.Link(path, path+".other")
			case "aux-symlink":
				_ = os.Rename(r.AuxiliaryRoot, r.AuxiliaryRoot+".other")
				_ = os.Symlink(r.AuxiliaryRoot+".other", r.AuxiliaryRoot)
			case "root-replaced":
				_ = os.Rename(root, root+".other")
				t.Cleanup(func() { os.RemoveAll(root + ".other") })
				_ = os.Mkdir(root, 0700)
				_ = os.Mkdir(r.AuxiliaryRoot, 0700)
				_ = os.WriteFile(path, b, 0600)
			case "aux-mode":
				_ = os.Chmod(r.AuxiliaryRoot, 0755)
			case "startup-foreign", "startup-duplicate", "startup-oversize":
				f.StartupStatus = "AVAILABLE"
				f.StartupAttemptID = strings.Repeat("a", 64)
				f.StartupSHA256 = pilot.Digest([]byte("foreign"))
				raw := []byte(`{}`)
				if kind == "startup-duplicate" {
					raw = []byte(`{"attempt":{},"attempt":{}}`)
					f.StartupSHA256 = pilot.Digest(raw)
				}
				if kind == "startup-oversize" {
					raw = bytes.Repeat([]byte(" "), 65537)
					f.StartupSHA256 = pilot.Digest(raw)
				}
				_ = os.WriteFile(filepath.Join(r.AuxiliaryRoot, applicationStartupSelector), raw, 0600)
			}
			switch kind {
			case "foreign-request", "foreign-product", "foreign-scope", "foreign-producer", "unknown", "startup-foreign", "startup-duplicate", "startup-oversize":
				b, _ = json.Marshal(f)
			}
			switch kind {
			case "foreign-request", "foreign-product", "foreign-scope", "foreign-producer", "unknown", "duplicate", "oversize", "startup-foreign", "startup-duplicate", "startup-oversize":
				if e := os.WriteFile(path, b, 0600); e != nil {
					t.Fatal(e)
				}
			}
			p := loadApplicationFailure(root, st, r)
			if strings.HasPrefix(kind, "startup-") {
				if p.Status != "AVAILABLE" || p.StartupStatus != "UNAVAILABLE" || p.StartupOutcome != "UNKNOWN" {
					t.Fatalf("ASSERT_APPLICATION_FAILURE_REJECTION A-fail %+v", p)
				}
			} else if p.Status != "UNAVAILABLE" {
				t.Fatalf("ASSERT_APPLICATION_FAILURE_REJECTION A-fail kind=%s %+v", kind, p)
			}
			var out bytes.Buffer
			reportApplicationFailure(&out, root, st, r)
			if bytes.Contains(out.Bytes(), []byte(applicationFailureSecret)) {
				t.Fatal("unsafe output")
			}
			t.Log("ASSERT_APPLICATION_FAILURE_REJECTION A-pass")
		})
	}
}
func TestApplicationFailureCancellationAndFirstPublication(t *testing.T) {
	for _, expected := range []string{"ACTIVE", "CANCELLED", "DEADLINE_EXCEEDED"} {
		t.Run(expected, func(t *testing.T) {
			r, root, identity := applicationFailureFixture(t)
			st, _ := os.Lstat(r.AuxiliaryRoot)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if expected == "CANCELLED" {
				cancel()
			}
			if expected == "DEADLINE_EXCEEDED" {
				expired, done := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
				defer done()
				ctx = expired
			}
			code := 1
			if e := publishApplicationFailure(ctx, r, st, newApplicationFailure(r), "ORIGINAL_SESSION_LEASE", nil, &code, 1, 1, false, false); e != nil {
				t.Fatal(e)
			}
			before, e := os.ReadFile(filepath.Join(r.AuxiliaryRoot, applicationFailureSelector))
			if e != nil {
				t.Fatal(e)
			}
			if e = publishApplicationFailure(ctx, r, st, newApplicationFailure(r), "ORIGINAL_CAPTURE_BATCH", context.Canceled, &code, 1, 1, true, false); e == nil {
				t.Fatal("ASSERT_APPLICATION_FAILURE_IMMUTABLE A-fail overwrite")
			}
			after, _ := os.ReadFile(filepath.Join(r.AuxiliaryRoot, applicationFailureSelector))
			p := loadApplicationFailure(root, identity, r)
			if !bytes.Equal(before, after) || p.ContextStatus != expected || p.Phase != "ORIGINAL_SESSION_LEASE" || p.Class != "UNKNOWN" {
				t.Fatalf("ASSERT_APPLICATION_FAILURE_IMMUTABLE A-fail %+v", p)
			}
			t.Log("ASSERT_APPLICATION_FAILURE_IMMUTABLE A-pass")
		})
	}
	r, root, _ := applicationFailureFixture(t)
	st, _ := os.Lstat(r.AuxiliaryRoot)
	_ = os.Remove(r.AuxiliaryRoot)
	if publishApplicationFailure(context.Background(), r, st, newApplicationFailure(r), "ORIGINAL_SESSION_START", nil, nil, 0, 0, false, false) == nil {
		t.Fatal("unowned publication accepted")
	}
	if _, e := os.Stat(filepath.Join(root, "auxiliary")); !os.IsNotExist(e) {
		t.Fatal("unowned root created")
	}
}
func TestApplicationFailureConcurrentCreateOnly(t *testing.T) {
	r, _, _ := applicationFailureFixture(t)
	st, _ := os.Lstat(r.AuxiliaryRoot)
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code := 1
			results <- publishApplicationFailure(context.Background(), r, st, newApplicationFailure(r), "ORIGINAL_CAPTURE_BATCH", nil, &code, 1, 1, true, false)
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for e := range results {
		if e == nil {
			success++
		}
	}
	raw, e := readApplicationFailureFile(r.AuxiliaryRoot, applicationFailureSelector, 4096)
	if success != 1 || e != nil || validateApplicationFailure(raw) != nil {
		t.Fatalf("ASSERT_APPLICATION_FAILURE_CREATEONLY A-fail success=%d err=%v", success, e)
	}
	t.Log("ASSERT_APPLICATION_FAILURE_CREATEONLY A-pass")
}

func TestApplicationFailureDetachedV2RoundTrip(t *testing.T) {
	for _, ordinal := range []int{-1, 0, 15} {
		t.Run(fmt.Sprint(ordinal), func(t *testing.T) {
			r, root, identity := applicationFailureFixture(t)
			f := newApplicationFailure(r)
			o := pilot.ScopeFailureObservationPrivateV2{Stage: "ADAPTER_MEMBER_PREPARE", Class: "LIFECYCLE_CONFLICT", Subcause: "LEASE_TOKEN_MISMATCH", DiscoveryAvailability: "NOT_REACHED_DISCOVERY"}
			if ordinal >= 0 {
				o.MemberOrdinal = &ordinal
			}
			f.observeScopeFailure(o, true)
			if o.MemberOrdinal != nil {
				*o.MemberOrdinal = 99 // receipt owns a copy, not the caller's pointer
			}
			st, _ := os.Lstat(r.AuxiliaryRoot)
			if e := publishApplicationFailure(context.Background(), r, st, f, "ORIGINAL_CENSUS_DISCOVERY", nil, nil, 0, 0, false, false); e != nil {
				t.Fatal(e)
			}
			raw, e := readApplicationFailureFile(r.AuxiliaryRoot, applicationFailureSelector, applicationFailureMaxBytes)
			if e != nil || validateApplicationFailure(raw) != nil || !bytes.Contains(raw, []byte(applicationFailureSchemaV2)) {
				t.Fatalf("v2 canonical roundtrip err=%v", e)
			}
			p := loadApplicationFailure(root, identity, r)
			wantOrdinal := "UNKNOWN"
			if f.ScopeFailure.MemberOrdinal != nil {
				wantOrdinal = fmt.Sprint(*f.ScopeFailure.MemberOrdinal)
			}
			var out bytes.Buffer
			reportApplicationFailure(&out, root, identity, r)
			if p.Status != "AVAILABLE" || p.ScopeFailure.Status != "OBSERVATION_AVAILABLE" || p.ScopeFailure.Stage != o.Stage || p.ScopeFailure.Class != o.Class || p.ScopeFailure.Subcause != o.Subcause || p.ScopeFailure.DiscoveryAvailability != o.DiscoveryAvailability || !strings.Contains(out.String(), "MemberOrdinal="+wantOrdinal) {
				t.Fatalf("detached roundtrip %+v output=%s", p, out.String())
			}
			if (p.ScopeFailure.MemberOrdinal == nil) != (f.ScopeFailure.MemberOrdinal == nil) || (p.ScopeFailure.MemberOrdinal != nil && *p.ScopeFailure.MemberOrdinal != *f.ScopeFailure.MemberOrdinal) {
				t.Fatal("nullable ordinal changed")
			}
			if f.ScopeFailure.MemberOrdinal == nil && !bytes.Contains(raw, []byte(`"MemberOrdinal":null`)) {
				t.Fatal("unknown ordinal was not explicit null")
			}
			t.Log("ASSERT_APPLICATION_DETACHED_V2_ROUNDTRIP A-pass")
		})
	}
}

func TestApplicationFailureDetachedV2Controls(t *testing.T) {
	for _, kind := range []string{"stage", "class", "subcause", "availability", "status", "ordinal-negative", "ordinal-bound", "case-label", "duplicate", "case-alias", "unknown-field", "truncated", "foreign-v1", "request-arguments", "writer-secret", "absent"} {
		t.Run(kind, func(t *testing.T) {
			r, root, identity := applicationFailureFixture(t)
			f := newApplicationFailure(r)
			f.ScopeFailure = applicationScopeFailure{Status: "OBSERVATION_AVAILABLE", Stage: "DISCOVERY_ACCOUNTING", Class: "DISCOVERY_INCOMPLETE", Subcause: "UNKNOWN", DiscoveryAvailability: "AVAILABLE_ERROR_REPORT"}
			st, _ := os.Lstat(r.AuxiliaryRoot)
			if kind == "writer-secret" {
				f.ScopeFailure.Stage = applicationFailureSecret
			}
			if kind == "absent" {
				f.observeScopeFailure(pilot.ScopeFailureObservationPrivateV2{}, false)
			}
			if e := publishApplicationFailure(context.Background(), r, st, f, "ORIGINAL_CENSUS_DISCOVERY", pilot.ErrScopeDiscoveryIncompletePrivateV2, nil, 0, 0, false, false); e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(r.AuxiliaryRoot, applicationFailureSelector)
			raw, _ := os.ReadFile(path)
			_ = json.Unmarshal(raw, &f)
			rejectGeneral := false
			switch kind {
			case "stage":
				f.ScopeFailure.Stage = applicationFailureSecret
			case "class":
				f.ScopeFailure.Class = applicationFailureSecret
			case "subcause":
				f.ScopeFailure.Subcause = applicationFailureSecret
			case "availability":
				f.ScopeFailure.DiscoveryAvailability = applicationFailureSecret
			case "status":
				f.ScopeFailure.Status = applicationFailureSecret
			case "ordinal-negative", "ordinal-bound":
				n := -1
				if kind == "ordinal-bound" {
					n = 16
				}
				f.ScopeFailure.MemberOrdinal = &n
			case "case-label":
				f.ScopeFailure.Stage = "discovery_accounting"
			case "foreign-v1":
				f.Schema = "private-application-acquisition-failure.v1"
				rejectGeneral = true
			case "request-arguments":
				// No independent session/generation is claimed by detached accounting.
				r.CensusArguments = append(r.CensusArguments, "foreign-request")
				rejectGeneral = true
			}
			raw, _ = json.Marshal(f)
			switch kind {
			case "foreign-v1":
				// Exact former field set: no v2 observation member. Keep bytes immutable.
				i := bytes.Index(raw, []byte(`,"ScopeFailure":`))
				if i < 0 {
					t.Fatal("missing observation field")
				}
				raw = append(bytes.Clone(raw[:i]), '}')
			case "duplicate":
				raw = bytes.Replace(raw, []byte(`"Stage":"DISCOVERY_ACCOUNTING"`), []byte(`"Stage":"DISCOVERY_ACCOUNTING","Stage":"DISCOVERY_ACCOUNTING"`), 1)
				rejectGeneral = true
			case "case-alias":
				raw = bytes.Replace(raw, []byte(`"Stage":`), []byte(`"stage":`), 1)
				rejectGeneral = true
			case "unknown-field":
				raw = bytes.Replace(raw, []byte(`"ScopeFailure":{`), []byte(`"ScopeFailure":{"Unknown":true,`), 1)
				rejectGeneral = true
			case "truncated":
				raw = raw[:len(raw)-1]
				rejectGeneral = true
			}
			if e := os.WriteFile(path, raw, 0600); e != nil {
				t.Fatal(e)
			}
			before := bytes.Clone(raw)
			p := loadApplicationFailure(root, identity, r)
			var out bytes.Buffer
			reportApplicationFailure(&out, root, identity, r)
			if kind == "foreign-v1" && publishApplicationFailure(context.Background(), r, st, newApplicationFailure(r), "ORIGINAL_CENSUS_DISCOVERY", nil, nil, 0, 0, false, false) == nil {
				t.Fatal("v2 publisher overwrote historical v1")
			}
			after, _ := os.ReadFile(path)
			want := "AVAILABLE"
			if rejectGeneral {
				want = "UNAVAILABLE"
			}
			if p.Status != want || p.ScopeFailure.Status != "OBSERVATION_UNAVAILABLE" || p.ScopeFailure.Stage != "UNKNOWN" || p.ScopeFailure.MemberOrdinal != nil || bytes.Contains(out.Bytes(), []byte(applicationFailureSecret)) || !bytes.Equal(before, after) {
				t.Fatalf("ASSERT_APPLICATION_DETACHED_V2_CONTROL A-fail kind=%s projection=%+v output=%s", kind, p, out.String())
			}
			if !rejectGeneral && p.Class != "DISCOVERY_INCOMPLETE" {
				t.Fatal("invalid detached label erased general failure class")
			}
			if kind == "writer-secret" && bytes.Contains(raw, []byte(applicationFailureSecret)) {
				t.Fatal("writer leaked unknown label")
			}
			if kind == "foreign-v1" && validateApplicationFailure(raw) == nil {
				t.Fatal("v1 interpreted as v2")
			}
			t.Log("ASSERT_APPLICATION_DETACHED_V2_CONTROL A-pass")
		})
	}
}

func TestApplicationFailureStartupAttemptBinding(t *testing.T) {
	for _, kind := range []string{"own", "foreign-attempt", "publication-mode", "replaced-auxiliary", "duplicate-json"} {
		t.Run(kind, func(t *testing.T) {
			r, root, identity := applicationFailureFixture(t)
			auxIdentity, _ := os.Lstat(r.AuxiliaryRoot)
			attempt := strings.Repeat("a", 64)
			record := manageddiagnostic.StartupAttemptRecord{SchemaVersion: manageddiagnostic.StartupAttemptSchemaVersion, AttemptID: manageddiagnostic.StartupAttemptID(attempt), Sequence: 1, Outcome: manageddiagnostic.StartupFailed, Reason: manageddiagnostic.Fact[string]{Status: manageddiagnostic.Observed, Value: "process-start-failed"}, Stderr: manageddiagnostic.Stderr{Status: manageddiagnostic.Withheld}, ProcessExit: manageddiagnostic.ProcessExit{Status: manageddiagnostic.Unavailable}}
			if _, e := (manageddiagnostic.StartupDiagnosticSink{Root: r.AuxiliaryRoot, Selector: applicationStartupSelector}).Finalize(manageddiagnostic.StartupAttemptQuery{Status: manageddiagnostic.AttemptAvailable, Record: &record}, manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable}); e != nil {
				t.Fatal(e)
			}
			f := newApplicationFailure(r)
			f.StartupAttemptID = attempt
			if kind == "foreign-attempt" {
				f.StartupAttemptID = strings.Repeat("b", 64)
			}
			if kind == "duplicate-json" {
				p := filepath.Join(r.AuxiliaryRoot, applicationStartupSelector)
				raw, _ := os.ReadFile(p)
				raw = append([]byte(`{"attempt":{},`), raw[1:]...)
				if e := os.WriteFile(p, raw, 0600); e != nil {
					t.Fatal(e)
				}
			}
			if kind == "publication-mode" {
				_ = os.Chmod(r.AuxiliaryRoot, 0500)
				t.Cleanup(func() { os.Chmod(r.AuxiliaryRoot, 0700) })
			}
			if kind == "replaced-auxiliary" {
				_ = os.Rename(r.AuxiliaryRoot, r.AuxiliaryRoot+".old")
				_ = os.Mkdir(r.AuxiliaryRoot, 0700)
			}
			code := 1
			e := publishApplicationFailure(context.Background(), r, auxIdentity, f, "ORIGINAL_SESSION_START", nil, &code, 0, 0, false, true)
			p := loadApplicationFailure(root, identity, r)
			if kind == "publication-mode" || kind == "replaced-auxiliary" {
				if e == nil || p.Status != "UNAVAILABLE" {
					t.Fatalf("ASSERT_APPLICATION_FAILURE_STARTUP_BINDING A-fail %+v err=%v", p, e)
				}
			} else {
				want := "UNAVAILABLE"
				if kind == "own" {
					want = "AVAILABLE"
				}
				if e != nil || p.Status != "AVAILABLE" || p.StartupStatus != want {
					t.Fatalf("ASSERT_APPLICATION_FAILURE_STARTUP_BINDING A-fail %+v err=%v", p, e)
				}
			}
			t.Log("ASSERT_APPLICATION_FAILURE_STARTUP_BINDING A-pass")
		})
	}
}
