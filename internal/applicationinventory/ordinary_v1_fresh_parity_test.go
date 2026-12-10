package applicationinventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	pa "lsp-trace/internal/partitionaccounting"
)

func TestOrdinaryV1FreshParity(t *testing.T) {
	for _, n := range []int{1, 513} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			d := discoveryInventory{Schema: "lsp-trace.ordinary-discovery-inventory.v1", MixedTraces: map[string]json.RawMessage{"item-2": json.RawMessage(`{"text":"ok"}`), "item-10": json.RawMessage(`{"text":"\u003c"}`)}, PartitionAccounting: &pa.Coverage{}, EvidenceIDs: map[string]string{"item-2": "two", "item-10": "ten"}}
			if os.Getenv("PARITY_NONCANONICAL_RAW") == "1" {
				d.MixedTraces["item-10"] = json.RawMessage(`{ "text" : "<" }`)
			}
			useAdapter := os.Getenv("PARITY_ORDINARY_V1_ADAPTER") == "1"
			if useAdapter && os.Getenv("PARITY_NONCANONICAL_RAW") == "1" {
				d.MixedTraces["item-10"] = json.RawMessage(" \n{ \"text\" : \"<>&\u2028\u2029\" }\t")
			}
			raw := bytes.Clone(d.MixedTraces["item-10"])
			if !json.Valid(raw) {
				t.Fatal("fixture must contain validated JSON")
			}
			for i := 0; i < n; i++ {
				d.PartitionAccounting.Ranges = append(d.PartitionAccounting.Ranges, pa.Range{Ordinal: i, SelectionPartial: i%2 == 0, Selections: []pa.Selection{}, Members: []pa.Member{{File: strings.Repeat("<&", 105) + fmt.Sprint(i), EligibleSource: true}}})
			}
			want, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			if (len(want) > 131072) != (n == 513) {
				t.Fatalf("fixture size invalid: %d", len(want))
			}
			var got bytes.Buffer
			s := portableStream{model: d, upper: len(want) + 64, ordinaryV1: useAdapter}
			size, digest, err := s.pass(context.Background(), &got)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("ordinary-v1 byte parity: FAIL streamed=%d oracle=%d", size, len(want))
				return
			}
			if size != len(want) || digest != fmt.Sprintf("sha256:%x", sha256.Sum256(want)) {
				t.Fatal("wire size/digest differs from oracle")
			}
			if !bytes.Equal(raw, d.MixedTraces["item-10"]) {
				t.Fatal("original raw digest input changed")
			}
			t.Log("original raw digest input: PASS")
			t.Logf("ordinary-v1 byte parity: PASS bytes=%d digest=%s", size, digest)
			if useAdapter {
				got.Reset()
				s.ordinaryV1 = false
				if _, _, err := s.pass(context.Background(), &got); err != nil {
					t.Fatal(err)
				}
				if !bytes.Contains(got.Bytes(), raw) {
					t.Fatal("default v2 raw pass-through changed")
				}
				t.Log("default v2 raw pass-through: PASS")
			}
		})
	}
}

func TestOrdinaryV1RawRefusal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		raw     json.RawMessage
		refusal string
	}{
		{"at-limit", json.RawMessage(`"` + strings.Repeat("<", ordinaryV1FixtureRawMax-2) + `"`), ""},
		{"overbound", json.RawMessage(`"` + strings.Repeat("<", ordinaryV1FixtureRawMax-1) + `"`), "exceeds fixture byte bound"},
		{"invalid", json.RawMessage(`{"text":`), "invalid raw message"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got bytes.Buffer
			s := portableStream{model: tc.raw, upper: 6*ordinaryV1FixtureRawMax + 64, ordinaryV1: true}
			n, digest, err := s.pass(context.Background(), &got)
			if tc.refusal != "" {
				if !errors.Is(err, ErrDurableInventory) || !strings.Contains(err.Error(), tc.refusal) || n != 0 || digest != "" || got.Len() != 0 {
					t.Fatalf("refusal %s: FAIL n=%d digest=%q bytes=%d err=%v", tc.name, n, digest, got.Len(), err)
				}
				t.Logf("refusal %s: PASS", tc.name)
				return
			}
			want, marshalErr := json.Marshal(tc.raw)
			if marshalErr != nil || err != nil || !bytes.Equal(want, got.Bytes()) {
				t.Fatalf("at-limit parity: FAIL marshal=%v pass=%v", marshalErr, err)
			}
			t.Logf("at-limit parity: PASS input=%d output=%d", len(tc.raw), n)
		})
	}
}

func TestDenseRawBoundFocused(t *testing.T) {
	raw := json.RawMessage(`"` + strings.Repeat("<", 12286-2) + `"`)
	want, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		bound, upper int
		failure      string
	}{
		{"legacy", 0, 6 * len(raw), "exceeds fixture byte bound"},
		{"frozen-short", len(raw) - 1, 6 * len(raw), "exceeds fixture byte bound"},
		{"prepaid-short", len(raw), 6*len(raw) - 1, "expansion exceeds prepaid upper"},
		{"exact", len(raw), 6 * len(raw), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := portableStream{model: raw, upper: tc.upper, ordinaryV1: true, rawMax: tc.bound}
			var got bytes.Buffer
			n, d, err := s.pass(context.Background(), &got)
			if tc.failure != "" {
				if err == nil || !strings.Contains(err.Error(), tc.failure) || got.Len() != 0 {
					t.Fatalf("wrong refusal: bytes=%d err=%v", got.Len(), err)
				}
				t.Log(err)
				return
			}
			if err != nil || n != len(want) || !bytes.Equal(got.Bytes(), want) || d == "" {
				t.Fatalf("raw parity: n=%d oracle=%d digest=%s err=%v", n, len(want), d, err)
			}
			t.Logf("raw=%d escaped=%d upper=%d digest=%s", len(raw), n, tc.upper, d)
		})
	}
}
