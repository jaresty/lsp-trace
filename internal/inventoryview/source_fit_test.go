package inventoryview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func sourceFitFixture(body string) object {
	v := presentationFixture()
	v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)["Body"] = body
	return v
}
func sourceFitPage(t *testing.T, p string, args ...string) (object, int, int) {
	t.Helper()
	v := run(t, p, args...)
	page := v["page"].(map[string]any)
	return v, int(page["returned"].(float64)), int(page["total"].(float64))
}
func TestInventorySourceAutoWhole(t *testing.T) {
	body := strings.Repeat("界", 6000)
	p := file(t, sourceFitFixture(body))
	v, n, total := sourceFitPage(t, p, "source", "a")
	if n != 6000 || total != 6000 || v["data"].(map[string]any)["body"] != body || v["data"].(map[string]any)["complete"] != true || v["page"].(map[string]any)["next_offset"] != nil {
		t.Errorf("fitting whole body split: returned=%d total=%d", n, total)
	}
	h := humanRun(t, p, "source", "a")
	if !strings.Contains(h, body) || !strings.Contains(h, "Complete embedded body in this response: true") || strings.Contains(h, "Continue:") {
		t.Error("fitting human body was split")
	}
	hash := v["snapshot"].(string)
	v, n, _ = sourceFitPage(t, p, "source", "a", "--offset", "11", "--snapshot", hash)
	if n != 5989 || v["data"].(map[string]any)["body"] != strings.Repeat("界", 5989) || v["page"].(map[string]any)["next_offset"] != nil {
		t.Error("fitting remainder was split")
	}
	if v["data"].(map[string]any)["complete"] != false {
		t.Error("tail response incorrectly claims entire embedded body")
	}
	_, n, _ = sourceFitPage(t, p, "source", "a", "--limit", "20")
	if n != 20 {
		t.Error("explicit 20 changed")
	}
	_, n, _ = sourceFitPage(t, p, "source", "a", "--limit", "4096")
	if n != 4096 {
		t.Error("explicit 4096 changed")
	}
}
func TestInventorySourceAutoEncodingSpecific(t *testing.T) {
	body := strings.Repeat("<>&", 4500)
	p := file(t, sourceFitFixture(body))
	h := humanRun(t, p, "source", "a")
	if !strings.Contains(h, body) || !strings.Contains(h, "Complete embedded body in this response: true") {
		t.Error("fitting human response incorrectly limited by JSON escaping")
	}
	v, n, total := sourceFitPage(t, p, "source", "a")
	if n <= 0 || n >= total || v["page"].(map[string]any)["next_offset"] == nil {
		t.Error("JSON did not account for HTML escaping")
	}
	// Safe human escaping itself must also fit, not just the raw UTF-8 body.
	p = file(t, sourceFitFixture(strings.Repeat("\x1b", 12000)))
	h = humanRun(t, p, "source", "a")
	if strings.ContainsRune(h, '\x1b') || !strings.Contains(h, `\u001b`) || !strings.Contains(h, "Continue:") {
		t.Error("human control escaping/bound is incorrect")
	}
	if strings.Contains(h, "--limit") {
		t.Error("automatic continuation leaked a character limit")
	}
}
func TestInventorySourceAutoJSONReconstruction(t *testing.T) {
	body := strings.Repeat("\t<&界🙂\n", 8000)
	p := file(t, sourceFitFixture(body))
	hash := ""
	offset := 0
	var got strings.Builder
	for pageNumber := 0; pageNumber < 200; pageNumber++ {
		args := []string{"source", "a", "--offset", fmt.Sprint(offset)}
		if hash != "" {
			args = append(args, "--snapshot", hash)
		}
		v, n, total := sourceFitPage(t, p, args...)
		hash = v["snapshot"].(string)
		data := v["data"].(map[string]any)
		chunk := data["body"].(string)
		if n <= 0 || n != utf8.RuneCountInString(chunk) || total != utf8.RuneCountInString(body) {
			t.Fatalf("no progress or wrong counts: %d/%d", n, total)
		}
		if data["complete"] != false {
			t.Fatal("partial page claimed entire body")
		}
		got.WriteString(chunk)
		next := v["page"].(map[string]any)["next_offset"]
		if next == nil {
			if got.String() != body {
				t.Fatal("gaps, duplicates or changed body")
			}
			return
		}
		if int(next.(float64)) != offset+n {
			t.Fatal("incorrect continuation")
		}
		offset += n
		again := run(t, p, args...)
		if again["data"].(map[string]any)["body"] != chunk {
			t.Fatal("page nondeterministic")
		}
	}
	t.Fatal("automatic source did not terminate")
}
func humanSourcePage(t *testing.T, s string) (int, int, int, string) {
	t.Helper()
	offset, returned, total := -1, -1, -1
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "Page: offset ") {
			if _, e := fmt.Sscanf(line, "Page: offset %d; returned %d of %d", &offset, &returned, &total); e != nil {
				t.Fatal(e)
			}
		}
	}
	begin := strings.Index(s, "--- BEGIN RETAINED BODY ---\n")
	if begin < 0 || returned < 0 {
		t.Fatal("missing human body/page")
	}
	rest := []rune(s[begin+len("--- BEGIN RETAINED BODY ---\n"):])
	if returned > len(rest) {
		t.Fatal("body/count mismatch")
	}
	return offset, returned, total, string(rest[:returned])
}
func TestInventorySourceAutoHumanReconstruction(t *testing.T) {
	body := strings.Repeat("line🙂界\n", 12000)
	p := file(t, sourceFitFixture(body))
	hash := run(t, p, "overview")["snapshot"].(string)
	offset := 0
	var got strings.Builder
	for i := 0; i < 100; i++ {
		args := []string{"source", "a", "--offset", fmt.Sprint(offset), "--snapshot", hash}
		h := humanRun(t, p, args...)
		off, n, total, chunk := humanSourcePage(t, h)
		if off != offset || n <= 0 || total != utf8.RuneCountInString(body) {
			t.Fatal("human progress/count mismatch")
		}
		if h != humanRun(t, p, args...) {
			t.Fatal("human page nondeterministic")
		}
		got.WriteString(chunk)
		if strings.Contains(h, "--limit") {
			t.Fatal("automatic command must omit --limit")
		}
		if !strings.Contains(h, "Continue:") {
			if got.String() != body || offset+n != total {
				t.Fatal("human gaps/duplicates or early termination")
			}
			return
		}
		if !strings.HasSuffix(chunk, "\n") {
			t.Fatal("available nearby natural line boundary was not used")
		}
		if !strings.Contains(h, fmt.Sprintf("--offset %d", offset+n)) || !strings.Contains(h, "--snapshot '"+hash+"'") {
			t.Fatal("unusable continuation")
		}
		offset += n
	}
	t.Fatal("human source did not terminate")
}
func TestInventorySourceAutoNoProgressAndEmpty(t *testing.T) {
	for _, machine := range []bool{false, true} {
		v := sourceFitFixture("body")
		v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)["ClaimCeiling"] = strings.Repeat("fixed metadata", 5000)
		p := file(t, v)
		args := []string{p, "source", "a"}
		if machine {
			args = append(args, "--json")
		}
		var out bytes.Buffer
		err := Run(args, &out)
		if err == nil || out.Len() != 0 || !strings.Contains(err.Error(), "metadata") {
			t.Errorf("no-progress metadata refusal: %v stdout=%d", err, out.Len())
		}
		p = file(t, sourceFitFixture(""))
		if machine {
			v, n, total := sourceFitPage(t, p, "source", "a")
			if n != 0 || total != 0 || v["data"].(map[string]any)["complete"] != true || v["page"].(map[string]any)["next_offset"] != nil {
				t.Error("empty body is not complete")
			}
		} else {
			h := humanRun(t, p, "source", "a")
			if !strings.Contains(h, "Complete embedded body in this response: true") || strings.Contains(h, "Continue:") {
				t.Error("empty human body is not complete")
			}
		}
	}
	if MaxInput != 64<<20 || MaxOutput != 48<<10 || MaxValues != 1_000_000 {
		t.Fatal("caps changed")
	}
}

// These measured-boundary guards also exercise the final newline and the
// disappearance of continuation metadata when the complete body fits.
func TestInventorySourceAutoMeasuredBoundary(t *testing.T) {
	body := strings.Repeat("a", 6000)
	p := file(t, sourceFitFixture(body))
	for _, extra := range []int{0, 1} {
		result := run(t, p, "source", "a", "--limit", "20")
		unit := obj(obj(obj(result["data"])["identity"])["RootUnit"])
		unit["ClaimCeiling"] = ""
		setSourcePage(result, body, len(body), 0)
		base, err := encodeView(result, p, 0, true)
		if err != nil {
			t.Fatal(err)
		}
		unit["ClaimCeiling"] = strings.Repeat("m", MaxOutput-len(base)+extra)
		whole, err := encodeView(result, p, 0, true)
		if err != nil || len(whole) != MaxOutput+extra {
			t.Fatal("invalid boundary fixture")
		}
		got, err := fitSourceResponse(result, p, true, body, len(body), 0)
		if err != nil || len(got) > MaxOutput {
			t.Fatalf("boundary fit: %v, %d bytes", err, len(got))
		}
		var decoded object
		if err := json.Unmarshal(got, &decoded); err != nil {
			t.Fatal(err)
		}
		complete := obj(decoded["data"])["complete"]
		if complete != (extra == 0) {
			t.Fatalf("final newline boundary ignored: extra=%d complete=%v", extra, complete)
		}
	}
}
func TestInventorySourceAutoWholeBeforeMinimum(t *testing.T) {
	body := "short body"
	p := file(t, sourceFitFixture(body))
	result := run(t, p, "source", "a", "--limit", "1")
	unit := obj(obj(obj(result["data"])["identity"])["RootUnit"])
	unit["ClaimCeiling"] = ""
	setSourcePage(result, body, len(body), 0)
	base, err := encodeView(result, p, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	unit["ClaimCeiling"] = strings.Repeat("m", MaxOutput-len(base))
	setSourcePage(result, body[:1], len(body), 0)
	minimum, err := encodeView(result, p, 0, false)
	if err != nil || len(minimum) <= MaxOutput {
		t.Fatal("fixture must exceed cap only with continuation metadata")
	}
	got, err := fitSourceResponse(result, p, false, body, len(body), 0)
	if err != nil || len(got) != MaxOutput || !bytes.Contains(got, []byte("Complete embedded body in this response: true")) {
		t.Fatalf("whole body was incorrectly rejected by partial metadata: %v", err)
	}
}

func TestInventorySourceAutoLargeCandidate(t *testing.T) {
	// A large input must not be repeatedly rendered in full to find one page.
	body := strings.Repeat("a", 1<<20)
	p := file(t, sourceFitFixture(body))
	v, n, total := sourceFitPage(t, p, "source", "a")
	if n <= 4096 || n >= total || v["page"].(map[string]any)["next_offset"] == nil {
		t.Fatalf("automatic page should use available bytes, not a character default: %d", n)
	}
}
