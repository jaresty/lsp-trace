//go:build darwin || linux

package applicationinventory

import (
	"encoding/json"
	"strings"
	"testing"
)

func narrativeFixture(t *testing.T, text string) ([]byte, []byte) {
	t.Helper()
	input, err := json.Marshal(map[string]any{"Unit": map[string]string{"URI": "file:///frozen/pkg/nested.ts", "Workspace": "/frozen", "Body": "", "PositionEncoding": "utf-16"}})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := json.Marshal(map[string]any{"Judgment": map[string]any{"target_role": text, "provided_behavior": map[string]string{"value": text}, "boundary_contribution": text, "consumer_need": map[string]string{"status": "UNRESOLVED"}, "limitations": []string{text}}})
	if err != nil {
		t.Fatal(err)
	}
	return input, receipt
}

func TestPortableNarrativeWhitespace(t *testing.T) {
	for _, text := range []string{"first\n\nsecond", "first\r\nsecond", "first\tsecond", "first\rsecond", strings.Repeat("x", 4095) + "\n"} {
		input, receipt := narrativeFixture(t, text)
		got, err := makePortableItem("/frozen", input, receipt)
		if err != nil {
			t.Errorf("P1: rejected narrative whitespace %q: %v", text[:min(len(text), 32)], err)
			continue
		}
		if got.Judgment.Role != text || got.Judgment.Behavior != text || got.Judgment.Boundary != text || len(got.Judgment.Limitations) != 1 || got.Judgment.Limitations[0] != text {
			t.Errorf("P1: narrative bytes changed")
		}
	}
}

func TestPortableNarrativeRestrictions(t *testing.T) {
	for _, text := range []string{"a\x00b", "a\x1bb", "a\vb", "a\fb", "a\u0085b", "a\x7fb", "see /Users/me", "file:///private/tmp/a", `C:\home\a`, strings.Repeat("x", 4097)} {
		input, receipt := narrativeFixture(t, text)
		if _, err := makePortableItem("/frozen", input, receipt); err == nil {
			t.Errorf("P2: accepted restricted narrative %q", text[:min(len(text), 32)])
		}
	}
	for _, text := range []string{"first\nsecond", "first\rsecond", "first\tsecond", "a\x00b", "a\x1bb"} {
		if portableText(text) {
			t.Errorf("P2: accepted control-bearing identifier %q", text)
		}
	}
}
