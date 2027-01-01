package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"lsp-trace/internal/testgit"
	inv "lsp-trace/inventory"
)

// Mandatory current-native composition, not a historical two-binary benchmark.
// TestReadLifetimePairedMetrics separately requires ordinary > scoped Git calls
// and exact Views in all four modes; this test proves fresh CLI composition and
// full-output parity. Historical binary/count claims remain archived, not rerun.
func TestInventoryReadLifetimeNative(t *testing.T) {
	candidate := os.Getenv("TRIAGE_REVIEW_BINARY")
	if candidate == "" {
		t.Fatal("required current native binary missing: TRIAGE_REVIEW_BINARY; run python scripts/check_native_contracts.py")
	}
	baseline := candidate // Equivalent current operations, never a no-reuse baseline.
	dir, _ := workCLIFixture(t)
	snapshotPath := filepath.Join(dir, "inventory.json")
	initial, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	counter := filepath.Join(t.TempDir(), "calls")
	testgit.Install(t, testgit.Config{Git: realGit, Counter: counter})
	// Fixture-owned snapshot descriptors bind each selected ID to its known text.
	var frozen struct {
		State struct {
			Partition struct{ Members []inv.ReferenceMember } `json:"Preparation"`
		}
	}
	if err := json.Unmarshal(initial, &frozen); err != nil || len(frozen.State.Partition.Members) == 0 {
		t.Fatal("fixture member oracle", err)
	}
	bodies := map[string]string{}
	for _, member := range frozen.State.Partition.Members {
		if member.Provenance == nil {
			t.Fatal("fixture provenance missing")
		}
		if member.Provenance.Name == "Context" {
			bodies[member.ID] = "func Context() {}"
			continue
		}
		var n int
		if _, err := fmt.Sscanf(member.Provenance.Name, "F%d", &n); err != nil || n < 0 || n >= 8 {
			t.Fatal("unexpected fixture member")
		}
		bodies[member.ID] = fmt.Sprintf("func F%d() { F%d() }", n, n^1)
	}
	artifacts := os.Getenv("INVENTORY_LIFETIME_ARTIFACTS")
	run := func(binary, label string, args []string) ([]byte, time.Duration, int) {
		t.Helper()
		if err := os.WriteFile(counter, nil, 0600); err != nil {
			t.Fatal(err)
		}
		command := exec.Command(binary, append([]string{"inventory"}, args...)...)
		var stderr bytes.Buffer
		command.Stderr = &stderr
		start := time.Now()
		raw, err := command.Output()
		elapsed := time.Since(start)
		calls, e := os.ReadFile(counter)
		if e != nil {
			t.Fatal(e)
		}
		if artifacts != "" {
			if e := os.WriteFile(filepath.Join(artifacts, label+".json"), raw, 0600); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(filepath.Join(artifacts, label+".stderr"), stderr.Bytes(), 0600); e != nil {
				t.Fatal(e)
			}
		}
		if err != nil {
			t.Fatalf("%s native error: %v %s", label, err, stderr.String())
		}
		count := bytes.Count(calls, []byte("git\n"))
		if count == 0 {
			t.Fatal("fresh native operation performed no observed Git checks", label)
		}
		return raw, elapsed, count
	}
	claim := []string{"read", dir, "--worker", "native-lifetime", "--request", "one"}
	before, oldTime, oldGit := run(baseline, "native-first-baseline", claim)
	if err = os.WriteFile(snapshotPath, initial, 0600); err != nil {
		t.Fatal(err)
	}
	after, newTime, newGit := run(candidate, "native-first-candidate", claim)
	var oldWork, newWork inventoryWorkResult
	if json.Unmarshal(before, &oldWork) != nil || json.Unmarshal(after, &newWork) != nil || oldWork.Assignment == nil || newWork.Assignment == nil || newWork.Selection == nil || newWork.View == nil {
		t.Fatal("native claim shape")
	}
	normalizedOld, err := normalizeInventoryClaimRaw(before)
	if err != nil {
		t.Fatal("baseline normalization", err)
	}
	normalizedNew, err := normalizeInventoryClaimRaw(after)
	if err != nil {
		t.Fatal("candidate normalization", err)
	}
	if !bytes.Equal(normalizedOld, normalizedNew) {
		t.Fatal("P3 first claim differs beyond assignment ID/nonce")
	}
	t.Logf("CURRENT NATIVE first-claim equivalent_a_git=%d equivalent_b_git=%d a_wall=%s b_wall=%s normalization=assignment.ID,assignment.Nonce; strict cost oracle=TestReadLifetimePairedMetrics", oldGit, newGit, oldTime, newTime)
	claimed, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"retry", "continuation", "explicit"} {
		t.Run(mode, func(t *testing.T) {
			args := claim
			if mode != "retry" {
				selection := *newWork.Selection
				packet := *selection.Packet
				selection.Packet = &packet
				if mode == "continuation" {
					if newWork.View.Page == nil || newWork.View.Page.Next == "" {
						t.Fatal("missing native continuation")
					}
					packet.Page.After = newWork.View.Page.Next
				} else {
					if newWork.View.Packet == nil || len(newWork.View.Packet.Members) == 0 {
						t.Fatal("missing native member")
					}
					packet.Members = []string{newWork.View.Packet.Members[0]}
					packet.Sections = nil
					packet.Page.After = ""
					packet.Page.Size = 1
				}
				raw, e := json.Marshal(selection)
				if e != nil {
					t.Fatal(e)
				}
				args = []string{"read", dir, string(raw)}
			}
			a, at, ac := run(baseline, "native-"+mode+"-baseline", args)
			b, bt, bc := run(candidate, "native-"+mode+"-candidate", args)
			if !bytes.Equal(a, b) {
				t.Fatal("P3 native exact output differs", mode)
			}
			unchanged, err := os.ReadFile(snapshotPath)
			if err != nil || !bytes.Equal(unchanged, claimed) {
				t.Fatal("native read changed claimed snapshot", mode, err)
			}
			if mode == "retry" && !bytes.Equal(b, after) {
				t.Fatal("retry changed claim identity or output")
			}
			if mode == "explicit" {
				var view inv.View
				id := newWork.View.Packet.Members[0]
				if json.Unmarshal(b, &view) != nil || view.Packet == nil || len(view.Packet.Parts) != 1 {
					t.Fatal("explicit native body shape")
				}
				part := view.Packet.Parts[0]
				want, ok := bodies[id]
				if !ok || part.MemberID != id || part.Section != "member" || part.Offset != 0 || part.Total != len(want) || string(part.Content) != want {
					t.Fatal("selected native body differs from fixture-owned exact bytes")
				}
			}
			t.Logf("CURRENT NATIVE mode=%s equivalent_a_git=%d equivalent_b_git=%d a_wall=%s b_wall=%s output_bytes=%d exact=true; strict cost oracle=TestReadLifetimePairedMetrics", mode, ac, bc, at, bt, len(a))
		})
	}
}

// Locate one direct object field by decoder offsets, not by matching its value.
// RawMessage preserves the exact value bytes; subtracting its length from the
// post-value offset excludes preceding colon/whitespace from the replacement.
func inventoryRawField(raw []byte, name string) (start, end int, err error) {
	if !json.Valid(raw) {
		return 0, 0, fmt.Errorf("invalid JSON")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return 0, 0, fmt.Errorf("expected object for %s", name)
	}
	count := 0
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return 0, 0, err
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return 0, 0, err
		}
		if key == name {
			count++
			end = int(d.InputOffset())
			start = end - len(value)
		}
	}
	if count != 1 {
		return 0, 0, fmt.Errorf("expected exactly one %s field, got %d", name, count)
	}
	return start, end, nil
}

func normalizeInventoryClaimRaw(raw []byte) ([]byte, error) {
	start, end, err := inventoryRawField(raw, "Assignment")
	if err != nil {
		return nil, err
	}
	type replacement struct {
		start, end int
		value      []byte
	}
	var spans []replacement
	for _, name := range []string{"ID", "Nonce"} {
		a, b, err := inventoryRawField(raw[start:end], name)
		if err != nil {
			return nil, err
		}
		value := raw[start+a : start+b]
		if len(value) == 0 || value[0] != '"' {
			return nil, fmt.Errorf("Assignment.%s must be a string", name)
		}
		spans = append(spans, replacement{start + a, start + b, []byte(`"<assignment-` + name + `>"`)})
	}
	// Apply from right to left so original offsets remain valid regardless of
	// field order or the lengths/escaping of the original string values.
	if spans[0].start < spans[1].start {
		spans[0], spans[1] = spans[1], spans[0]
	}
	out := bytes.Clone(raw)
	for _, span := range spans {
		next := append([]byte(nil), out[:span.start]...)
		next = append(next, span.value...)
		out = append(next, out[span.end:]...)
	}
	return out, nil
}

func TestInventoryClaimRawNormalization(t *testing.T) {
	// Identical values elsewhere, unknown fields, spacing, and key spelling
	// must survive; only the two actual direct Assignment values may change.
	raw := []byte(" {\n \"ID\":\"same\", \"Assignment\" : { \"Nonce\" : \"same\", \"unknown\": {\"ID\":\"same\"}, \"I\\u0044\":\"same\" }, \"future\": [1,  2] }\n")
	want := []byte(" {\n \"ID\":\"same\", \"Assignment\" : { \"Nonce\" : \"<assignment-Nonce>\", \"unknown\": {\"ID\":\"same\"}, \"I\\u0044\":\"<assignment-ID>\" }, \"future\": [1,  2] }\n")
	original := bytes.Clone(raw)
	got, err := normalizeInventoryClaimRaw(raw)
	if err != nil || !bytes.Equal(got, want) || !bytes.Equal(raw, original) {
		t.Fatalf("exact spans/input preservation: %s, %v", got, err)
	}
	base := []byte(`{"Assignment":{"ID":"old","Nonce":"old-nonce"},"future":1}`)
	normalized, err := normalizeInventoryClaimRaw(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, raw string
		equal     bool
	}{
		{"only-targets", `{"Assignment":{"ID":"new\\\"value","Nonce":"new\u006eonce"},"future":1}`, true},
		{"whitespace", `{"Assignment": {"ID":"old","Nonce":"old-nonce"},"future":1}`, false},
		{"unknown-value", `{"Assignment":{"ID":"old","Nonce":"old-nonce"},"future":2}`, false},
		{"unknown-field", `{"Assignment":{"ID":"old","Nonce":"old-nonce"},"future":1,"added":true}`, false},
		{"other-assignment-field", `{"Assignment":{"ID":"old","Nonce":"old-nonce","Other":1},"future":1}`, false},
		{"order", `{"future":1,"Assignment":{"ID":"old","Nonce":"old-nonce"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeInventoryClaimRaw([]byte(tc.raw))
			if err != nil || bytes.Equal(got, normalized) != tc.equal {
				t.Fatalf("raw equality=%v, want %v, error=%v", bytes.Equal(got, normalized), tc.equal, err)
			}
		})
	}
	for _, raw := range []string{
		`{`, `[]`, `{}`, `{"Assignment":null}`, `{"Assignment":[]}`,
		`{"Assignment":{"ID":"a"}}`, `{"Assignment":{"Nonce":"b"}}`,
		`{"Assignment":{"ID":null,"Nonce":"b"}}`,
		`{"Assignment":{"ID":"a","Nonce":1}}`,
		`{"Assignment":{"ID":"a","ID":"b","Nonce":"c"}}`,
		`{"Assignment":{"ID":"a","Nonce":"b","N\u006fnce":"c"}}`,
		`{"Assignment":{"ID":"a","Nonce":"b"},"Assignment":{"ID":"c","Nonce":"d"}}`,
	} {
		t.Run("reject/"+raw, func(t *testing.T) {
			if _, err := normalizeInventoryClaimRaw([]byte(raw)); err == nil {
				t.Fatal("accepted missing, non-string, or ambiguous normalization target")
			}
		})
	}
}
