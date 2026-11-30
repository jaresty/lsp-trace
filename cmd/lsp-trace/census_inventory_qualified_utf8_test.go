//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// Keep the selected encoding/json implementation authoritative: legacy and
// JSONv2 may represent a malformed byte differently without changing its rune.
func TestQualifiedSerialization114UTF8Operation(t *testing.T) {
	fields, ok := censusInventoryQualifiedSchema()
	if !ok {
		t.Fatal("schema")
	}
	makeHeader := func(text string) censusInventoryHeader {
		h := censusInventoryHeader{QualifiedAdmission: &censusInventoryQualifiedAdmission{}, UntouchedGaps: make([]string, 100000), Exclusions: []string{text}}
		for i := range h.UntouchedGaps {
			h.UntouchedGaps[i] = text
		}
		h.QualifiedAdmission.Envelope.Universe.Claim = text
		return h
	}
	for _, tc := range []struct {
		name, text string
		minusOne   bool
	}{
		{"valid", "\ufffd", false},
		{"accepted", "\xff", false},
		{"minus_one", "\xff", true},
		{"over_ceiling", strings.Repeat("\xff", 14), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := makeHeader(tc.text)
			want, err := json.Marshal(h)
			if err != nil {
				t.Fatal(err)
			}
			limit := min(len(want), 4<<20)
			if tc.minusOne {
				limit--
			}
			admitted := len(want) <= limit
			wantCalls := 1
			if tc.name == "valid" {
				wantCalls = 0
			}
			// Two independent traversals must each start cold; nested fields
			// and separate slices share only their own operation's instance.
			for operation := 0; operation < 2; operation++ {
				calls := 0
				s := censusInventoryQualifiedSizer{left: limit, fields: fields, invalidUTF8Probe: func() ([]byte, error) {
					calls++
					return json.Marshal("\xff")
				}}
				accepted := s.value(reflect.ValueOf(h), 0)
				serialization114Assert(t, "operation probe bound", calls == wantCalls, []any{calls, wantCalls})
				serialization114Assert(t, "operation exact admission", accepted == admitted && (!accepted || limit-s.left == len(want)), []any{accepted, admitted, limit - s.left, len(want)})
				t.Logf("PROBE114 case=%s operation=%d fanout=100000 probes=%d accepted=%t", tc.name, operation, calls, accepted)
			}
			got, err := censusInventoryQualifiedMarshal(h, limit)
			serialization114Assert(t, "fanout header bytes or refusal", (admitted && err == nil && bytes.Equal(got, want)) || (!admitted && err != nil && got == nil), err)
			unchanged := h.Exclusions[0] == tc.text && h.QualifiedAdmission.Envelope.Universe.Claim == tc.text
			for _, text := range h.UntouchedGaps {
				unchanged = unchanged && text == tc.text
			}
			serialization114Assert(t, "fanout raw inputs unchanged", unchanged, nil)
			// Measure the actual public sizing entry, not the injected seam.
			// Equivalent encoded valid text controls for schema/reflection cost.
			clean := makeHeader(strings.ToValidUTF8(tc.text, "\ufffd"))
			if tc.name == "over_ceiling" {
				clean = makeHeader(strings.Repeat("\ufffd", 14))
			}
			var sizingErr error
			cleanAllocs := testing.AllocsPerRun(3, func() { _, sizingErr = censusInventoryQualifiedSize(clean, limit) })
			actualAllocs := testing.AllocsPerRun(3, func() { _, sizingErr = censusInventoryQualifiedSize(h, limit) })
			serialization114Assert(t, "fanout constant extra probe allocations", actualAllocs <= cleanAllocs+8 && (sizingErr == nil) == admitted, []any{actualAllocs, cleanAllocs, sizingErr})
			t.Logf("ALLOC114 case=%s valid=%g actual=%g extra_bound=8", tc.name, cleanAllocs, actualAllocs)
			if !admitted {
				// Same finite two-call/<1MiB witness as the standing ASCII
				// guard, now on the malformed high-fanout branch. This is
				// not a universal heap or logical-work accounting theorem.
				_, _ = censusInventoryQualifiedMarshal(h, limit)
				runtime.GC()
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				for i := 0; i < 2; i++ {
					_, _ = censusInventoryQualifiedMarshal(h, limit)
				}
				runtime.ReadMemStats(&after)
				allocated := after.TotalAlloc - before.TotalAlloc
				serialization114Assert(t, "malformed refusal before whole-body allocation", allocated < 1<<20, allocated)
				t.Logf("MEM114 case=%s body=%d calls=2 allocated=%d bound=1048576", tc.name, len(want), allocated)
			}
		})
	}
	t.Run("probe_error", func(t *testing.T) {
		calls := 0
		s := censusInventoryQualifiedSizer{left: 4 << 20, fields: fields, invalidUTF8Probe: func() ([]byte, error) {
			calls++
			return nil, errCensusInventoryPrivate
		}}
		accepted := s.value(reflect.ValueOf(makeHeader("\xff")), 0)
		serialization114Assert(t, "probe error fails closed once", !accepted && calls == 1, []any{accepted, calls})
	})
	t.Run("empty_probe_result", func(t *testing.T) {
		calls := 0
		s := censusInventoryQualifiedSizer{left: 4 << 20, fields: fields, invalidUTF8Probe: func() ([]byte, error) {
			calls++
			return []byte(`""`), nil
		}}
		accepted := s.value(reflect.ValueOf(makeHeader("\xff")), 0)
		serialization114Assert(t, "empty probe result fails closed once", !accepted && calls == 1, []any{accepted, calls})
	})
	t.Run("early_refusal", func(t *testing.T) {
		calls := 0
		s := censusInventoryQualifiedSizer{left: 1, fields: fields, invalidUTF8Probe: func() ([]byte, error) {
			calls++
			return json.Marshal("\xff")
		}}
		serialization114Assert(t, "early refusal does not probe", !s.value(reflect.ValueOf(makeHeader("\xff")), 0) && calls == 0, calls)
	})
}

func TestQualifiedSerialization114UTF8Counter(t *testing.T) {
	replacement, err := json.Marshal("\xff")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ENCODER114 malformed=%x bytes=%d", replacement, len(replacement))
	cases := []struct{ name, text string }{
		{"malformed", "\xff\xc0\xaf\xe2\x82"},
		{"literal_replacement", "\ufffd"},
		{"mixed", "\xff\ufffd\xe2\x82"},
		{"escapes", "\x00\b\f\n\r\t\"\\<>&\u2028\u2029"},
		{"valid", "é e\u0301 😀"},
		{"empty", ""},
	}
	for i := 0; i < 256; i++ {
		cases = append(cases, struct{ name, text string }{fmt.Sprintf("byte_%02x", i), string([]byte{byte(i)})})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := []byte(tc.text)
			want, err := json.Marshal(tc.text)
			if err != nil {
				t.Fatal(err)
			}
			n, err := censusInventoryQualifiedSize(tc.text, len(want))
			serialization114Assert(t, "scalar exact encoder size", err == nil && n == len(want), []any{n, len(want), err})
			_, err = censusInventoryQualifiedSize(tc.text, len(want)-1)
			serialization114Assert(t, "scalar minus one refused", err != nil, err)
			h := censusInventoryHeader{QualifiedAdmission: &censusInventoryQualifiedAdmission{}, UntouchedGaps: []string{tc.text}}
			body, err := json.Marshal(h)
			if err != nil {
				t.Fatal(err)
			}
			got, err := censusInventoryQualifiedMarshal(h, len(body))
			serialization114Assert(t, "header exact cap encoder bytes", err == nil && bytes.Equal(got, body), err)
			got, err = censusInventoryQualifiedMarshal(h, len(body)-1)
			serialization114Assert(t, "header minus one refused", err != nil && got == nil, err)
			serialization114Assert(t, "raw input bytes unchanged", bytes.Equal([]byte(h.UntouchedGaps[0]), before) && bytes.Equal([]byte(tc.text), before), nil)
		})
	}
	for _, amount := range []int{-1, math.MinInt, math.MaxInt} {
		s := censusInventoryQualifiedSizer{left: 8}
		serialization114Assert(t, "invalid take preserves budget", !s.take(amount) && s.left == 8, amount)
	}
}
