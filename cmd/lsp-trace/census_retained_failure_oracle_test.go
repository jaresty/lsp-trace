//go:build darwin || linux

package main

// Pure standard-library oracle: explicit-file execution excludes CLI initializers.
import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type hostedControlledReceipt struct {
	Schema, Stage, Nonce, Run, Store, Head, URI, RequestID string
	PID, PPID                                              int
	Created                                                int64
}
type hostedControlledExpectation struct {
	Nonce, Run, Store, Head, URI string
	CLIPID                       int
	Started, Finished            int64
}

func hostedControlledConsume(raw []byte, e hostedControlledExpectation, consumed *bool) (hostedControlledReceipt, error) {
	var r hostedControlledReceipt
	if consumed == nil || *consumed {
		return r, errors.New("receipt already consumed")
	}
	*consumed = true // Every attempted consumption burns this one-use expectation.
	if len(raw) == 0 || len(raw) > 16384 {
		return r, errors.New("receipt size")
	}
	// Preserve the shared decoder's exact-duplicate and trailing-data checks,
	// but admit keys before struct decoding can apply case-insensitive aliases.
	var fields map[string]json.RawMessage
	if err := hostedRetainedDecode(raw, &fields); err != nil {
		return r, err
	}
	required := [...]string{"Schema", "Stage", "Nonce", "Run", "Store", "Head", "URI", "RequestID", "PID", "PPID", "Created"}
	if len(fields) != len(required) {
		return r, errors.New("receipt canonical field set")
	}
	for _, name := range required {
		if _, ok := fields[name]; !ok {
			return r, errors.New("receipt missing canonical field")
		}
	}
	// Cardinality plus membership excludes every unknown or alias key. Only
	// now is the typed decoder safe to use; binding and value checks stay below.
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, err
	}
	nonce, err := hex.DecodeString(e.Nonce)
	if err != nil || len(nonce) != 32 || e.Run == "" || e.Store == "" || e.Head == "" || e.URI == "" || e.CLIPID <= 0 || e.Started <= 0 || e.Finished < e.Started {
		return r, errors.New("invalid parent binding")
	}
	if r.Schema != "lsp-trace.controlled-start.v1" || r.Stage != "documentSymbol" || r.Nonce != e.Nonce || r.Run != e.Run || r.Store != e.Store || r.Head != e.Head || r.URI != e.URI || r.PID <= 0 || r.PID == e.CLIPID || r.PPID != e.CLIPID || r.Created < e.Started || r.Created > e.Finished || r.RequestID == "" || len(r.RequestID) > 128 || !json.Valid([]byte(r.RequestID)) || r.RequestID == "null" {
		return r, errors.New("receipt binding/stage mismatch")
	}
	if id, err := strconv.ParseUint(r.RequestID, 10, 64); err != nil || id == 0 {
		return r, errors.New("receipt request identity")
	}
	return r, nil
}

func hostedRetainedCLIFailed(r hostedRetainedCLIReceipt) error {
	if !r.Started || r.PID <= 0 || !r.Waited || r.WaitPID != r.PID || r.Exit <= 0 || r.TimedOut || r.Cancelled || r.StartError != "" || r.WaitError == "" {
		return errors.New("failure CLI lifecycle incomplete")
	}
	return nil
}

// Projection of public owner fields only; no private store or diagnostic API.
// Prefix is the refreshed inspection prefix, not the earlier acquisition record.
type hostedFailureState struct {
	Run, Store, Head, Denominator, Enumeration, Prefix, Next, JobExpiry string
	Retained, Selected                                                  uint64
	Admissions                                                          int
	Done                                                                bool
	Status, Capability, SlotURI, SlotParent, SlotDisposition            string
	AcquireAdvertised                                                   bool
}

func hostedRetainedFailureState(before, after hostedFailureState, member string) error {
	if before.Run == "" || before.Store == "" || before.Head == "" || before.Denominator == "" || before.Prefix == "" || before.Next == "" || before.Enumeration == "" || before.Retained != 1 || before.Selected != 2 || before.Done || before.Admissions != 0 || !before.AcquireAdvertised {
		return errors.New("invalid ordinary baseline")
	}
	if after.Run != before.Run || after.Store != before.Store || after.Head == "" || after.Head == before.Head || after.Denominator != before.Denominator || after.Enumeration != before.Enumeration || after.Prefix != before.Prefix || after.Next != before.Next || after.JobExpiry != before.JobExpiry || after.Retained != before.Retained || after.Selected != before.Selected || after.Done || after.Admissions != 0 || after.Status != "PARTIAL_UNCERTAIN" || after.Capability != "SPENT_OR_IN_PROGRESS_NO_REPLAY" || after.AcquireAdvertised || member == "" || after.SlotURI != member || after.SlotParent != before.Head || after.SlotDisposition != "UNCERTAIN_SPENT" {
		return errors.New("ordinary failure conservation/no-replay mismatch")
	}
	return nil
}

func TestHostedControlledReceiptPure(t *testing.T) {
	e := hostedControlledExpectation{strings.Repeat("ab", 32), "run", "/private/store", "head", "file:///private/b.go", 41, 100, 200}
	good := hostedControlledReceipt{"lsp-trace.controlled-start.v1", "documentSymbol", e.Nonce, e.Run, e.Store, e.Head, e.URI, "7", 42, 41, 150}
	check := func(r hostedControlledReceipt) error {
		raw, _ := json.Marshal(r)
		used := false
		_, err := hostedControlledConsume(raw, e, &used)
		return err
	}
	if err := check(good); err != nil {
		t.Fatal(err)
	}
	t.Log("receipt A-pass: independent valid baseline")
	cases := map[string]func(*hostedControlledReceipt){
		"nonce":      func(r *hostedControlledReceipt) { r.Nonce = strings.Repeat("cd", 32) },
		"URI":        func(r *hostedControlledReceipt) { r.URI += "wrong" },
		"PID":        func(r *hostedControlledReceipt) { r.PID = 0 },
		"PPID":       func(r *hostedControlledReceipt) { r.PPID++ },
		"stale":      func(r *hostedControlledReceipt) { r.Created = 99 },
		"future":     func(r *hostedControlledReceipt) { r.Created = 201 },
		"stage":      func(r *hostedControlledReceipt) { r.Stage = "entry" },
		"request-id": func(r *hostedControlledReceipt) { r.RequestID = "false" },
		"schema":     func(r *hostedControlledReceipt) { r.Schema = "other" },
		"head":       func(r *hostedControlledReceipt) { r.Head += "wrong" },
		"run":        func(r *hostedControlledReceipt) { r.Run += "wrong" },
		"store":      func(r *hostedControlledReceipt) { r.Store += "wrong" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			bad := good
			mutate(&bad)
			if check(bad) == nil {
				t.Fatal("receipt accepted violating state")
			}
			t.Log("receipt A-fail:", name)
		})
	}
	raw, _ := json.Marshal(good)
	for name, bad := range map[string][]byte{"missing": nil, "malformed": []byte("{"), "duplicate-key": append([]byte(`{"PID":42,`), raw[1:]...), "duplicate-object": append(append([]byte{}, raw...), raw...), "oversize": []byte(strings.Repeat(" ", 16385)), "unknown": append([]byte(`{"extra":1,`), raw[1:]...)} {
		t.Run(name, func(t *testing.T) {
			used := false
			if _, err := hostedControlledConsume(bad, e, &used); err == nil {
				t.Fatal("receipt accepted malformed state")
			}
			t.Log("receipt A-fail:", name)
		})
	}
	used := false
	if _, err := hostedControlledConsume(raw, e, &used); err != nil {
		t.Fatal(err)
	}
	if _, err := hostedControlledConsume(raw, e, &used); err == nil {
		t.Fatal("single-use accepted duplicate")
	}
	t.Log("receipt A-fail: duplicate consumption")
}

// The baseline is literal canonical wire JSON, independent of the receipt
// struct's encoder and the consumer's schema-admission implementation.
func TestHostedControlledReceiptCanonicalSchemaPure(t *testing.T) {
	nonce := strings.Repeat("ab", 32)
	e := hostedControlledExpectation{nonce, "run", "/private/store", "head", "file:///private/b.go", 41, 100, 200}
	baseline := `{"Schema":"lsp-trace.controlled-start.v1","Stage":"documentSymbol","Nonce":"` + nonce + `","Run":"run","Store":"/private/store","Head":"head","URI":"file:///private/b.go","RequestID":"7","PID":42,"PPID":41,"Created":150}`
	used := false
	got, err := hostedControlledConsume([]byte(baseline), e, &used)
	if err != nil || !used || got.PID != 42 || got.PPID != 41 || got.Created != 150 {
		t.Fatalf("independent canonical baseline rejected: receipt=%+v err=%v", got, err)
	}
	t.Log("canonical schema baseline accepted: PID=42 PPID=41 Created=150")
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(baseline), &fields); err != nil || len(fields) != 11 {
		t.Fatal("invalid test baseline", err)
	}
	for _, name := range []string{"Schema", "Stage", "Nonce", "Run", "Store", "Head", "URI", "RequestID", "PID", "PPID", "Created"} {
		t.Run(name, func(t *testing.T) {
			good := string(fields[name])
			bad := `""`
			if name == "PID" || name == "PPID" || name == "Created" {
				bad = "0"
			}
			original := `"` + name + `":` + good
			if strings.Count(baseline, original) != 1 {
				t.Fatal("counterfactual must replace exactly one canonical field")
			}
			reject := func(t *testing.T, raw string) {
				t.Helper()
				used := false
				receipt, err := hostedControlledConsume([]byte(raw), e, &used)
				if err == nil {
					t.Fatalf("canonical receipt schema accepted alias or incomplete field: %s; receipt=%+v", raw, receipt)
				}
				if !used {
					t.Fatal("rejected receipt did not burn its one-use expectation")
				}
				t.Log("canonical schema rejected:", t.Name())
			}
			alternate := strings.ToUpper(name)
			if alternate == name {
				alternate = strings.ToLower(name[:1]) + name[1:]
			}
			for _, alias := range []struct{ label, key string }{{"lower", strings.ToLower(name)}, {"alternate", alternate}} {
				t.Run(alias.label, func(t *testing.T) {
					canonicalGood, canonicalBad := `"`+name+`":`+good, `"`+name+`":`+bad
					aliasGood, aliasBad := `"`+alias.key+`":`+good, `"`+alias.key+`":`+bad
					for _, c := range []struct{ label, replacement string }{
						{"alias-only", aliasGood},
						{"canonical-bad-first", canonicalBad + "," + aliasGood},
						{"canonical-bad-last", aliasGood + "," + canonicalBad},
						{"alias-bad-first", aliasBad + "," + canonicalGood},
						{"alias-bad-last", canonicalGood + "," + aliasBad},
					} {
						t.Run(c.label, func(t *testing.T) { reject(t, strings.Replace(baseline, original, c.replacement, 1)) })
					}
				})
			}
			t.Run("missing", func(t *testing.T) {
				raw := strings.Replace(baseline, original+",", "", 1)
				if raw == baseline {
					raw = strings.Replace(baseline, ","+original, "", 1)
				}
				reject(t, raw)
			})
			t.Run("null", func(t *testing.T) { reject(t, strings.Replace(baseline, original, `"`+name+`":null`, 1)) })
			t.Run("exact-duplicate", func(t *testing.T) { reject(t, strings.Replace(baseline, original, original+","+original, 1)) })
		})
	}
}

func TestHostedRetainedFailureStatePure(t *testing.T) {
	before := hostedFailureState{Run: "run", Store: "store", Head: "head1", Denominator: "denominator", Enumeration: "frozen", Prefix: "inspection-prefix", Next: "member1", Retained: 1, Selected: 2, AcquireAdvertised: true}
	after := before
	after.Head = "head2"
	after.AcquireAdvertised = false
	after.Status = "PARTIAL_UNCERTAIN"
	after.Capability = "SPENT_OR_IN_PROGRESS_NO_REPLAY"
	after.SlotURI = "file:///b.go"
	after.SlotParent = before.Head
	after.SlotDisposition = "UNCERTAIN_SPENT"
	if err := hostedRetainedFailureState(before, after, "file:///b.go"); err != nil {
		t.Fatal(err)
	}
	t.Log("state A-pass: independent valid ordinary baseline")
	cases := map[string]func(*hostedFailureState){"false-completion": func(s *hostedFailureState) { s.Done = true }, "replay-advertised": func(s *hostedFailureState) { s.AcquireAdvertised = true }, "prefix": func(s *hostedFailureState) { s.Prefix = "other" }, "cursor": func(s *hostedFailureState) { s.Next = "advanced" }, "count": func(s *hostedFailureState) { s.Retained++ }, "denominator": func(s *hostedFailureState) { s.Denominator = "other" }, "population": func(s *hostedFailureState) { s.Enumeration = "changed" }, "admission": func(s *hostedFailureState) { s.Admissions++ }, "URI": func(s *hostedFailureState) { s.SlotURI = "file:///a.go" }, "slot-head": func(s *hostedFailureState) { s.SlotParent = "stale" }, "available": func(s *hostedFailureState) { s.Capability = "RETAINED_ACQUISITION_READY" }}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			bad := after
			mutate(&bad)
			if hostedRetainedFailureState(before, bad, "file:///b.go") == nil {
				t.Fatal("state accepted violating case")
			}
			if reflect.DeepEqual(bad, after) {
				t.Fatal("ineffective counterfactual")
			}
			t.Log("state A-fail:", name)
		})
	}
	badBefore := before
	badBefore.Done = true
	if hostedRetainedFailureState(badBefore, after, "file:///b.go") == nil {
		t.Fatal("invalid baseline accepted")
	}
}

func TestHostedRetainedFailureCLIPure(t *testing.T) {
	good := hostedRetainedCLIReceipt{PID: 41, WaitPID: 41, Exit: 1, Started: true, Waited: true, WaitError: "exit status 1"}
	if err := hostedRetainedCLIFailed(good); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*hostedRetainedCLIReceipt){func(r *hostedRetainedCLIReceipt) { r.Waited = false }, func(r *hostedRetainedCLIReceipt) { r.Exit = 0 }, func(r *hostedRetainedCLIReceipt) { r.TimedOut = true }, func(r *hostedRetainedCLIReceipt) { r.WaitPID++ }, func(r *hostedRetainedCLIReceipt) { r.Cancelled = true }} {
		bad := good
		mutate(&bad)
		if hostedRetainedCLIFailed(bad) == nil {
			t.Fatal("false CLI failure evidence")
		}
	}
}
