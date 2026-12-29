package census

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/sourceposition"
)

func readingFixture(t *testing.T, body, diagnostic string) (Dependencies, string, string) {
	t.Helper()
	d := captureTestDeps(t)
	root := t.TempDir()
	for name, text := range map[string]string{"x.go": body, "y.go": "unrelated source\n"} {
		if e := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	captureCommitFixture(t, root)
	manifest := filepath.Join(t.TempDir(), "capture.json")
	m, e := CaptureIndependent(context.Background(), manifest, d, func(ctx context.Context) (provider.CaptureResult, error) {
		s, e := provider.PrepareCapture(ctx, provider.Scope{Workspace: root, Roots: []string{"."}}, nil, d.Objects.Publish)
		if e != nil {
			t.Fatal("fixture prepare", e)
		}
		failure := errors.New(diagnostic)
		return s.Finish(failure), failure
	})
	if e == nil || m.Evidence == nil {
		t.Fatal("fixture retention", e)
	}
	return d, manifest, root
}
func readingSource(end sourceposition.Position) *CaptureReadingSelection {
	return &CaptureReadingSelection{Mode: "source", Source: &CaptureSourceRequest{Path: "x.go", Encoding: "utf-16", Range: sourceposition.Range{End: end}}}
}
func readingPage(t *testing.T, d Dependencies, m string, q CaptureReadingRequest) CaptureReadingPage {
	t.Helper()
	p, e := ReadCaptureReading(context.Background(), m, d, q)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func TestCaptureReadingSource(t *testing.T) {
	body := strings.Repeat("A😀B\r\n", 2100) + strings.Repeat("é", 20000)
	d, m, root := readingFixture(t, body, "controlled provider failure")
	q := CaptureReadingRequest{Selection: readingSource(sourceposition.Position{Line: 2100, Character: 20000})}
	first := readingPage(t, d, m, q)
	if first.Replay == "" || first.Next == "" || first.Position != 0 || first.Total < 4 || first.Source == nil || first.Source.ByteLength != uint64(len(body)) {
		t.Fatal("P2 missing initial replay, bounded parts or source metadata")
	}
	if first.SourceVerification != "VERIFIED_SELECTED_SOURCE_ONLY" || first.Capture.Status != "failed" {
		t.Fatal("P4 source qualification/provider failure lost")
	}
	replay := readingPage(t, d, m, CaptureReadingRequest{After: first.Replay})
	if !reflect.DeepEqual(first, replay) {
		t.Fatal("P3 initial replay differs")
	}
	matched := readingPage(t, d, m, CaptureReadingRequest{Selection: q.Selection, After: first.Replay})
	if !reflect.DeepEqual(first, matched) {
		t.Fatal("P1 matching explicit selectors")
	}
	if e := os.Remove(filepath.Join(root, "x.go")); e != nil {
		t.Fatal(e)
	}
	var joined string
	offset := 0
	p := first
	for {
		for _, part := range p.Parts {
			if part.Section != "source" || part.Offset != offset || part.ByteLength != uint64(len(body)) || part.SHA256 != capturegit.Digest([]byte(body)) || len(part.Text) > 16384 || strings.Count(part.Text, "\n") > 1000 || !utf8.ValidString(part.Text) {
				t.Fatal("P2 exact source part identity/bounds")
			}
			joined += part.Text
			offset += len(part.Text)
		}
		if p.Next == "" {
			if !p.End {
				t.Fatal("P3 missing terminal marker")
			}
			break
		}
		next := p.Next
		p = readingPage(t, d, m, CaptureReadingRequest{After: next, Size: 2})
		again := readingPage(t, d, m, CaptureReadingRequest{After: p.Replay, Size: 2})
		if !reflect.DeepEqual(p, again) {
			t.Fatal("P3 later replay differs")
		}
	}
	if joined != body {
		t.Fatal("P2 source concatenation changed")
	}
	large := readingPage(t, d, m, CaptureReadingRequest{After: first.Next, Size: int(^uint(0) >> 1)})
	if large.Position != 1 || !large.End || len(large.Parts) != first.Total-1 {
		t.Fatal("P3 size changed position or overflowed")
	}
	c, e := decodeCaptureReadingCursor(first.Replay)
	if e != nil {
		t.Fatal(e)
	}
	c.Offset = first.Total
	terminal := readingPage(t, d, m, CaptureReadingRequest{After: encodeCaptureReadingCursor(c)})
	if !terminal.End || len(terminal.Parts) != 0 || terminal.Next != "" {
		t.Fatal("P3 exhausted cursor")
	}
	empty := readingPage(t, d, m, CaptureReadingRequest{Selection: readingSource(sourceposition.Position{})})
	if empty.Total != 1 || len(empty.Parts) != 1 || empty.Parts[0].Text != "" || empty.Parts[0].ByteLength != 0 || empty.Parts[0].SHA256 != capturegit.Digest(nil) {
		t.Fatal("P2 empty available source lost")
	}
}
func TestCaptureReadingEvidence(t *testing.T) {
	d, m, root := readingFixture(t, "package p\n", strings.Repeat("日本語😀\r\n", 9000))
	view, e := InspectCapture(context.Background(), m, d)
	if e != nil {
		t.Fatal(e)
	}
	original, e := json.Marshal(view)
	if e != nil {
		t.Fatal(e)
	}
	projected, e := readablejson.Build(context.Background(), original)
	if e != nil {
		t.Fatal(e)
	}
	want, records, e := readablejson.Reading(context.Background(), projected)
	if e != nil {
		t.Fatal(e)
	}
	if e := os.RemoveAll(root); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", t.TempDir())
	p := readingPage(t, d, m, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "evidence"}})
	if p.Total < 3 || p.Source != nil || p.SourceVerification != "DEFERRED" || p.Capture.Status != "failed" {
		t.Fatal("P4 evidence accessed source or changed qualifications")
	}
	for _, q := range []string{"ANALYZED_VERSION_UNVERIFIED", "authority=0", "accepted=false", "completeness=UNKNOWN", "absence=PROHIBITED", "NOT_ADMITTED"} {
		if !strings.Contains(p.Qualification, q) {
			t.Fatal("P4 missing qualification", q)
		}
	}
	var joined []byte
	continued := false
	for {
		for _, part := range p.Parts {
			if part.Offset != len(joined) || part.SHA256 != capturegit.Digest(want) || part.ByteLength != uint64(len(want)) || !reflect.DeepEqual(part.Records, readablejson.RecordsForPart(records, len(joined), len(part.Text))) {
				t.Fatal("P2 producer context or evidence identity changed")
			}
			for _, r := range part.Records {
				if r.Start < part.Offset && r.End > part.Offset+len(part.Text) {
					continued = true
				}
			}
			joined = append(joined, part.Text...)
		}
		if p.Next == "" {
			break
		}
		p = readingPage(t, d, m, CaptureReadingRequest{After: p.Next})
	}
	restored, e := readablejson.Restore(context.Background(), joined)
	if e != nil || !bytes.Equal(joined, want) || !bytes.Equal(restored, original) || !continued {
		t.Fatal("P2 reversible evidence/oversized span reconstruction", e)
	}
}
func TestCaptureReadingCursor(t *testing.T) {
	d, m, _ := readingFixture(t, "abc\n", "failure")
	s := readingSource(sourceposition.Position{Character: 2})
	first := readingPage(t, d, m, CaptureReadingRequest{Selection: s})
	base, e := decodeCaptureReadingCursor(first.Replay)
	if e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"version", "negative", "beyond", "revision", "mode", "path", "range", "encoding", "partial", "duplicate", "unknown", "case", "null", "missing-offset", "overflow", "trailing", "base64"} {
		t.Run(kind, func(t *testing.T) {
			raw, _ := json.Marshal(base)
			var c captureReadingCursor
			if e := json.Unmarshal(raw, &c); e != nil {
				t.Fatal(e)
			}
			switch kind {
			case "version":
				c.Version = "future"
			case "negative":
				c.Offset = -1
			case "beyond":
				c.Offset = first.Total + 1
			case "revision":
				c.Revision = strings.Repeat("0", 64)
			case "mode":
				c.Selection = CaptureReadingSelection{Mode: "evidence"}
			case "path":
				c.Selection.Source.Path = "y.go"
			case "range":
				c.Selection.Source.Range.End.Character = 1
			case "encoding":
				c.Selection.Source.Encoding = "utf-8"
			case "partial":
				c.Selection.Source.Encoding = ""
			}
			token := encodeCaptureReadingCursor(c)
			raw, _ = base64.RawURLEncoding.DecodeString(token)
			switch kind {
			case "duplicate":
				raw = bytes.Replace(raw, []byte(`"Offset":0`), []byte(`"Offset":0,"Offset":0`), 1)
			case "unknown":
				raw = append(raw[:len(raw)-1], []byte(`,"Extra":true}`)...)
			case "case":
				raw = bytes.Replace(raw, []byte(`"Offset"`), []byte(`"offset"`), 1)
			case "null":
				raw = bytes.Replace(raw, []byte(`"Offset":0`), []byte(`"Offset":null`), 1)
			case "missing-offset":
				raw = bytes.Replace(raw, []byte(`,"Offset":0`), nil, 1)
			case "overflow":
				raw = bytes.Replace(raw, []byte(`"Offset":0`), []byte(`"Offset":18446744073709551616`), 1)
			case "trailing":
				raw = append(raw, []byte(`{}`)...)
			}
			token = base64.RawURLEncoding.EncodeToString(raw)
			if kind == "base64" {
				token += "="
			}
			got, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: token})
			if e == nil || !reflect.DeepEqual(got, CaptureReadingPage{}) {
				t.Fatal("P1/P3 invalid cursor returned a page", kind, e)
			}
		})
	}
	for _, q := range []CaptureReadingRequest{{}, {Selection: &CaptureReadingSelection{Mode: "evidence", Source: s.Source}}, {Selection: s, Size: -1}, {After: first.Replay, Selection: &CaptureReadingSelection{Mode: "evidence"}}} {
		if _, e := ReadCaptureReading(context.Background(), m, d, q); e == nil {
			t.Fatal("P1 invalid request accepted")
		}
	}
	otherDeps, other, _ := readingFixture(t, "abc\n", "other capture")
	if _, e := ReadCaptureReading(context.Background(), other, otherDeps, CaptureReadingRequest{After: first.Replay}); e == nil {
		t.Fatal("P3 cross-capture token accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p, e := ReadCaptureReading(ctx, m, d, CaptureReadingRequest{After: first.Replay}); !errors.Is(e, context.Canceled) || !reflect.DeepEqual(p, CaptureReadingPage{}) {
		t.Fatal("P4 cancellation returned success", e)
	}
}

type readingObjects struct {
	Objects
	corrupt sourceobject.Identity
	onGet   func()
}

func (o *readingObjects) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if o.onGet != nil {
		f := o.onGet
		o.onGet = nil
		f()
	}
	v, e := o.Objects.Get(id)
	if e == nil && id == o.corrupt {
		v.Bytes = append(append([]byte(nil), v.Bytes...), byte('!'))
	}
	return v, e
}
func TestCaptureReadingFresh(t *testing.T) {
	d, m, root := readingFixture(t, "abcdef\n", "failure")
	q := CaptureReadingRequest{Selection: readingSource(sourceposition.Position{Character: 6})}
	first := readingPage(t, d, m, q)
	raw, e := publication.ReadObjectExactContext(context.Background(), d.Artifacts, CaptureArtifactPrefix, *first.Capture.Evidence)
	if e != nil {
		t.Fatal(e)
	}
	var carrier CaptureCarrier
	if e := json.Unmarshal(raw, &carrier); e != nil {
		t.Fatal(e)
	}
	objects := &readingObjects{Objects: d.Objects}
	d.Objects = objects
	objects.corrupt = carrier.Originals.Initialization
	for _, req := range []CaptureReadingRequest{{After: first.Replay}, {Selection: &CaptureReadingSelection{Mode: "evidence"}}} {
		if p, e := ReadCaptureReading(context.Background(), m, d, req); e == nil || len(p.Parts) != 0 {
			t.Fatal("P3 corrupt global original accepted")
		}
	}
	objects.corrupt = sourceobject.Identity{}
	if p := readingPage(t, d, m, CaptureReadingRequest{After: first.Replay}); !reflect.DeepEqual(p, first) {
		t.Fatal("P3 restored originals did not replay")
	}
	blob := filepath.Join(root, ".git", "objects", first.Source.Source.Blob[:2], first.Source.Source.Blob[2:])
	saved, e := os.ReadFile(blob)
	if e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(blob); e != nil {
		t.Fatal(e)
	}
	if _, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: first.Replay}); e == nil {
		t.Fatal("P3 missing selected blob accepted on replay")
	}
	readingPage(t, d, m, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "evidence"}})
	if e := os.WriteFile(blob, saved, 0600); e != nil {
		t.Fatal(e)
	}
	if p := readingPage(t, d, m, CaptureReadingRequest{After: first.Replay}); !reflect.DeepEqual(p, first) {
		t.Fatal("P3 selected-blob restoration failed")
	}
	view, e := InspectCapture(context.Background(), m, d)
	if e != nil {
		t.Fatal(e)
	}
	for _, src := range view.Invocation.Sources {
		if src.File.Path == "y.go" {
			oid := src.Git.Blob
			if e := os.Remove(filepath.Join(root, ".git", "objects", oid[:2], oid[2:])); e != nil {
				t.Fatal(e)
			}
		}
	}
	readingPage(t, d, m, CaptureReadingRequest{After: first.Replay})
	// A controlled actor changes the manifest during the first global object read.
	// The returned page must remain entirely bound to the one inspection already begun.
	manifest, e := os.ReadFile(m)
	if e != nil {
		t.Fatal(e)
	}
	objects.onGet = func() {
		if e := os.WriteFile(m, []byte(`{}`), 0600); e != nil {
			t.Fatal(e)
		}
	}
	p := readingPage(t, d, m, CaptureReadingRequest{After: first.Replay})
	if !reflect.DeepEqual(p, first) {
		t.Fatal("P3 mixed capture/source inspections")
	}
	if e := os.WriteFile(m, manifest, 0600); e != nil {
		t.Fatal(e)
	}
	// No reading cursor/session is persisted in the capture directory.
	entries, e := os.ReadDir(filepath.Dir(m))
	if e != nil || len(entries) != 1 || entries[0].Name() != "capture.json" {
		t.Fatal("P4 reading wrote state", e)
	}
}
func TestCaptureReadingUnavailable(t *testing.T) {
	d, m, _ := sourceFixture(t, []byte("x\n"), true)
	if _, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: readingSource(sourceposition.Position{})}); e == nil {
		t.Fatal("P3 failed postcheck accepted")
	}
	p := readingPage(t, d, m, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "evidence"}})
	if p.SourceVerification != "DEFERRED" {
		t.Fatal("P4 evidence upgraded source verification")
	}
	raw, _ := json.Marshal(CaptureManifest{Version: CaptureVersion, Status: "acquiring", Qualification: CaptureQualification})
	if e := os.WriteFile(m, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if p, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "evidence"}}); e == nil || len(p.Parts) != 0 {
		t.Fatal("P2 unavailable evidence fabricated as empty")
	}
}
