//go:build darwin || linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Fixtures are benign control characters, not terminal command sequences.
func TestRecordViewSafeDisplay(t *testing.T) {
	decodeText := func(t *testing.T, raw []byte) (censusRecordViewPage, string) {
		t.Helper()
		header, rest, ok := strings.Cut(string(raw), "\n--- Content (")
		if !ok {
			t.Fatal("missing content marker")
		}
		_, body, ok := strings.Cut(rest, "\n")
		if !ok {
			t.Fatal("missing content separator")
		}
		var p censusRecordViewPage
		if err := json.Unmarshal([]byte(header), &p); err != nil {
			t.Fatal(err)
		}
		return p, strings.TrimSuffix(body, "\n")
	}
	safe := func(t *testing.T, raw []byte) {
		t.Helper()
		for _, r := range string(raw) {
			if (unicode.IsControl(r) && r != '\n' && r != '\t') || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
				t.Errorf("ASSERT_SAFE_TEXT: unescaped U+%04X in complete response", r)
				return
			}
		}
	}
	document := func(source, format string) censusRecordViewDocument {
		return censusRecordViewDocument{Format: format, Content: source, Page: censusRecordViewPage{Section: "root", MemberID: "fixture", ContentSHA256: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(source))), Coverage: censusViewCoverage, Assignment: censusRecordAssignment{Operations: map[string][]string{"record_root": {"lsp-trace", "census", "durable", "record-view"}}}}}
	}
	t.Run("policy-and-label", func(t *testing.T) {
		source := "first\n\té\x00\x07\x1b\r\x7f\u0085\u200e\u2028\u2029\U000e0001last\n"
		expected := "first\n\té\\u0000\\u0007\\u001b\\u000d\\u007f\\u0085\\u200e\\u2028\\u2029\\U000e0001last\n"
		d := document(source, "text")
		// Exercise metadata as well as source; text metadata is display-safe, not
		// the machine contract. JSON remains the exact structured representation.
		d.Page.Coverage += "\u200e"
		raw, err := censusBoundRecordView(d, 0, "/synthetic/store")
		if err != nil {
			t.Fatal(err)
		}
		safe(t, raw)
		p, body := decodeText(t, raw)
		if body != expected {
			t.Error("ASSERT_ESCAPED_CONTENT: display does not match existing escape policy")
		}
		if !strings.Contains(string(raw), "display-escaped") || !strings.Contains(string(raw), "original UTF-8") {
			t.Error("ASSERT_DISPLAY_LABEL: escaped text/source coordinates not labeled")
		}
		if p.Offset != 0 || p.Next != len(source) || p.Total != len(source) || p.ContentSHA256 != d.Page.ContentSHA256 || len(p.NextOperation) != 0 {
			t.Error("ASSERT_ORIGINAL_COORDINATES: fitting escaped source lost original identity or was paged")
		}
		// All C0/C1 controls are prohibited except the existing readable LF/TAB policy.
		var controls strings.Builder
		for r := rune(0); r <= 0x9f; r++ {
			if unicode.IsControl(r) {
				controls.WriteRune(r)
			}
		}
		raw, err = censusBoundRecordView(document(controls.String(), "text"), 0, "/synthetic/\U000e0001store")
		if err != nil {
			t.Fatal(err)
		}
		safe(t, raw)
	})
	t.Run("ordinary-multiline-whole", func(t *testing.T) {
		source := "func café() {\n\treturn \"😀\"\n}\n"
		d := document(source, "text")
		raw, err := censusBoundRecordView(d, 0, "/synthetic/store")
		if err != nil {
			t.Fatal(err)
		}
		p, body := decodeText(t, raw)
		if body != source || p.Next != len(source) || len(p.NextOperation) != 0 {
			t.Fatal("ASSERT_READABLE_WHOLE: ordinary fitting multiline source changed or paged")
		}
		safe(t, raw)
	})
	t.Run("escaped-bound-deterministic-pages", func(t *testing.T) {
		source := strings.Repeat("\x1b\u200e😀\n\t", 6000)
		d := document(source, "text")
		expected := strings.NewReplacer("\x1b", `\u001b`, "\u200e", `\u200e`)
		pages := 0
		for offset := 0; offset < len(source); {
			raw, err := censusBoundRecordView(d, offset, "/synthetic/store")
			if err != nil || len(raw) > censusRecordViewBytes {
				t.Fatalf("ASSERT_ESCAPED_BOUND: bytes=%d error=%v", len(raw), err)
			}
			again, e := censusBoundRecordView(d, offset, "/synthetic/store")
			if e != nil || !bytes.Equal(raw, again) {
				t.Fatal("ASSERT_DETERMINISTIC_TEXT: repeated pagination differs")
			}
			safe(t, raw)
			p, body := decodeText(t, raw)
			if p.Offset != offset || p.Next <= offset || p.Next > len(source) || p.Total != len(source) || !utf8.ValidString(source[offset:p.Next]) || p.ContentSHA256 != d.Page.ContentSHA256 {
				t.Fatal("ASSERT_ORIGINAL_COORDINATES: invalid source offsets/digest")
			}
			if body != expected.Replace(source[offset:p.Next]) {
				t.Fatal("ASSERT_ESCAPED_CONTENT: escaped page does not correspond to original source slice")
			}
			if p.Next < p.Total && (len(p.NextOperation) < 9 || p.NextOperation[8] != strconv.Itoa(p.Next)) {
				t.Fatal("ASSERT_ORIGINAL_COORDINATES: continuation is not source-based")
			}
			offset = p.Next
			pages++
		}
		if pages < 2 {
			t.Fatal("oversized specimen did not page")
		}
		t.Logf("ASSERT_ESCAPED_BOUND: %d deterministic text pages, all final responses <=32768 bytes", pages)
	})
	t.Run("json-lossless-unicode-pages", func(t *testing.T) {
		source := strings.Repeat("é\x00\x1b\u200e\U000e0001😀\n\t", 6000)
		d := document(source, "json")
		var joined strings.Builder
		for offset := 0; offset < len(source); {
			raw, err := censusBoundRecordView(d, offset, "/synthetic/store")
			if err != nil || len(raw) > censusRecordViewBytes {
				t.Fatal("JSON response bound", err)
			}
			var p censusRecordViewPage
			if json.Unmarshal(raw, &p) != nil || p.Offset != offset || p.Next != offset+len(p.Content) || p.Next <= offset || p.Total != len(source) || p.ContentSHA256 != d.Page.ContentSHA256 || !utf8.ValidString(p.Content) {
				t.Fatal("ASSERT_LOSSLESS_JSON: invalid original-source page")
			}
			joined.WriteString(p.Content)
			offset = p.Next
		}
		if joined.String() != source {
			t.Fatal("ASSERT_LOSSLESS_JSON: original control-bearing Unicode source changed")
		}
	})
}
