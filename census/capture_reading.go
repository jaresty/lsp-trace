package census

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/readablejson"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/sourceposition"
)

const CaptureReadingVersion = "lsp-trace.capture-reading.v1"
const captureReadingCursorVersion = "lsp-trace.capture-reading-cursor.v1"
const CaptureRelationshipReadingVersion = "lsp-trace.capture-relationship-reading.v2"
const captureRelationshipReadingCursorVersion = "lsp-trace.capture-relationship-reading-cursor.v2"
const CaptureSymbolReadingVersion = "lsp-trace.capture-symbol-reading.v1"
const captureSymbolReadingCursorVersion = "lsp-trace.capture-symbol-reading-cursor.v1"
const captureReadingMaxBytes = 16384
const captureReadingMaxLF = 1000

// Selection is complete and mutually exclusive. A cursor carries this selection;
// it is navigation data, not authenticated read/work/acquisition authority.
type CaptureReadingSelection struct {
	Mode         string
	Source       *CaptureSourceRequest
	Symbol       string `json:",omitempty"` // occurrence token; omitted to preserve legacy cursor bytes
	Relationship string `json:",omitempty"` // exact relationship component token
}
type CaptureReadingRequest struct {
	Selection *CaptureReadingSelection
	After     string
	Size      int // zero defaults to one; explicit CLI sizes must be positive
	// Optional consumer identity is navigation binding, never source authority.
	// The consumer must validate it; the shared reader always revalidates capture.
	ConsumerRevision *sourceobject.Identity
}
type CaptureReadingPresentation struct {
	Version, Format, Grammar, Reading string
	MaxBytes, MaxLF                   int
}

// Source metadata complements Selection.Source and Capture; exact text is only
// in Parts, never repeated as an unbounded source body in the page header.
type CaptureReadingSource struct {
	Repository         capturegit.Repository
	Source             capturegit.Source
	StartByte, EndByte int
	ByteLength         uint64
}
type CaptureReadingPart struct {
	Section    string
	SHA256     string // complete section digest, not the fragment digest
	ByteLength uint64 // complete section length
	Offset     int    // section-relative UTF-8 byte offset
	Text       string
	Records    []readablejson.Record `json:",omitempty"` // intersecting producer spans, not semantic citations
}
type CaptureReadingPage struct {
	Selection                                            CaptureReadingSelection
	Capture                                              CaptureManifest
	Presentation                                         CaptureReadingPresentation
	Qualification, SourceVerification, ConsumerReadiness string
	Source                                               *CaptureReadingSource       `json:",omitempty"`
	Symbol                                               *CaptureSymbol              `json:",omitempty"`
	Relationship                                         *CaptureRelationshipReading `json:",omitempty"`
	Revision                                             string
	ConsumerRevision                                     *sourceobject.Identity `json:",omitempty"`
	Position, Total                                      int                    // part ordinals; Size is deliberately not revision material
	Replay                                               string
	Next                                                 string `json:",omitempty"`
	End                                                  bool   // navigation exhaustion only, never reading/review completion
	Parts                                                []CaptureReadingPart
}
type captureReadingCursor struct {
	Version   string
	Selection CaptureReadingSelection
	Revision  string
	Offset    int
}

func validCaptureReadingSelection(s CaptureReadingSelection) bool {
	if s.Mode == "relationship" {
		return s.Relationship != "" && s.Source == nil && s.Symbol == ""
	}
	if s.Relationship != "" {
		return false
	}
	if s.Mode == "symbol" {
		return s.Source == nil && s.Symbol != ""
	}
	if s.Symbol != "" {
		return false
	}
	if s.Mode == "evidence" {
		return s.Source == nil
	}
	return s.Mode == "source" && s.Source != nil && fileuri.RetainedRelativePath(s.Source.Path) && sourceposition.Supported(s.Source.Encoding)
}
func validCaptureReadingCursorVersion(c captureReadingCursor) bool {
	if c.Selection.Mode == "relationship" {
		return c.Version == captureRelationshipReadingCursorVersion
	}
	if c.Selection.Mode == "symbol" {
		return c.Version == captureSymbolReadingCursorVersion
	}
	return c.Version == captureReadingCursorVersion
}
func encodeCaptureReadingCursor(c captureReadingCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}
func decodeCaptureReadingCursor(token string) (captureReadingCursor, error) {
	var c captureReadingCursor
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return c, errors.New("capture reading: malformed cursor")
	}
	// Require the exact emitted schema/shape, including all zero-valued fields.
	// Round-trip equality rejects duplicate/unknown/case-folded/missing keys, null
	// for required values, alternate numeric spellings and trailing documents.
	if encodeCaptureReadingCursor(c) != token || !validCaptureReadingCursorVersion(c) || !validCaptureReadingSelection(c.Selection) || c.Offset < 0 || len(c.Revision) != 64 {
		return c, errors.New("capture reading: invalid cursor shape or version")
	}
	for _, ch := range c.Revision {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return c, errors.New("capture reading: invalid revision")
		}
	}
	return c, nil
}

// ReadCaptureReading reconstructs a selected presentation on every call. There is
// no reading store or cursor advancement. Errors never return a partial page.
func ReadCaptureReading(ctx context.Context, manifest string, d Dependencies, request CaptureReadingRequest) (CaptureReadingPage, error) {
	if ctx == nil {
		return CaptureReadingPage{}, ErrInvalid
	}
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		return CaptureReadingPage{}, err
	}
	return readCaptureReadingView(ctx, view, request)
}

// ReadCaptureReadingReference never reopens a mutable manifest. The occurrence
// and pager retain the same exact-reference and selected/support source checks.
func ReadCaptureReadingReference(ctx context.Context, ref Reference, d Dependencies, request CaptureReadingRequest) (CaptureReadingPage, error) {
	if ctx == nil {
		return CaptureReadingPage{}, ErrInvalid
	}
	view, err := InspectCaptureReference(ctx, ref, d)
	if err != nil {
		return CaptureReadingPage{}, err
	}
	return readCaptureReadingView(ctx, view, request)
}

func readCaptureReadingView(ctx context.Context, view CaptureInspection, request CaptureReadingRequest) (CaptureReadingPage, error) {
	fail := func(err error) (CaptureReadingPage, error) { return CaptureReadingPage{}, err }
	if ctx == nil || request.Size < 0 {
		return fail(ErrInvalid)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	var cursor captureReadingCursor
	selection := request.Selection
	if request.After != "" {
		var err error
		cursor, err = decodeCaptureReadingCursor(request.After)
		if err != nil {
			return fail(err)
		}
		if selection != nil {
			a, _ := json.Marshal(selection)
			b, _ := json.Marshal(cursor.Selection)
			if !bytes.Equal(a, b) {
				return fail(errors.New("capture reading: conflicting selection"))
			}
		}
		selection = &cursor.Selection
	}
	if selection == nil || !validCaptureReadingSelection(*selection) {
		return fail(errors.New("capture reading: complete symbol, source or evidence selection required"))
	}
	if view.Manifest.Evidence == nil {
		return fail(errors.New("capture reading: retained evidence unavailable"))
	}
	page := CaptureReadingPage{Selection: *selection, Capture: view.Manifest, Qualification: CaptureQualification, SourceVerification: view.SourceVerification, ConsumerReadiness: view.ConsumerReadiness, Presentation: CaptureReadingPresentation{CaptureReadingVersion, readablejson.Format, readablejson.Grammar, readablejson.ReadingFormat, captureReadingMaxBytes, captureReadingMaxLF}}
	if request.ConsumerRevision != nil {
		revision := *request.ConsumerRevision
		page.ConsumerRevision = &revision
	}
	var raw []byte
	var records []readablejson.Record
	if selection.Mode == "relationship" {
		row, src, e := readCaptureRelationshipView(ctx, view, selection.Relationship)
		if e != nil {
			return fail(e)
		}
		page.Relationship = &row
		page.Presentation.Version = CaptureRelationshipReadingVersion
		raw = []byte(src.Text)
		page.Source = &CaptureReadingSource{src.Repository, src.Source, src.StartByte, src.EndByte, src.ByteLength}
		page.SourceVerification = "VERIFIED_SELECTED_SOURCE_ONLY"
		if row.Component.SourceResolution == "verified-support-source" {
			page.SourceVerification = "VERIFIED_SUPPORT_SOURCE_ONLY"
		}
	} else if selection.Mode == "symbol" {
		row, src, e := readCaptureSymbolView(ctx, view, selection.Symbol)
		if e != nil {
			return fail(e)
		}
		page.Symbol = &row
		page.Presentation.Version = CaptureSymbolReadingVersion
		raw = []byte(src.Text)
		page.Source = &CaptureReadingSource{src.Repository, src.Source, src.StartByte, src.EndByte, src.ByteLength}
		page.SourceVerification = "VERIFIED_SELECTED_SOURCE_ONLY"
		if row.SourceResolution == "verified-support-source" {
			page.SourceVerification = "VERIFIED_SUPPORT_SOURCE_ONLY"
		}
	} else if selection.Mode == "source" {
		src, e := readCaptureSourceView(ctx, view, *selection.Source)
		if e != nil {
			return fail(e)
		}
		raw = []byte(src.Text)
		page.Source = &CaptureReadingSource{src.Repository, src.Source, src.StartByte, src.EndByte, src.ByteLength}
		page.SourceVerification = "VERIFIED_SELECTED_SOURCE_ONLY"
	} else {
		original, e := json.Marshal(view)
		if e != nil {
			return fail(e)
		}
		projected, e := readablejson.Build(ctx, original)
		if e != nil {
			return fail(e)
		}
		raw, records, e = readablejson.Reading(ctx, projected)
		if e != nil {
			return fail(e)
		}
	}
	chunks, err := inventoryreading.SplitRecords(raw, records, captureReadingMaxBytes, captureReadingMaxLF)
	if err != nil {
		return fail(err)
	}
	section := CaptureReadingPart{Section: selection.Mode, SHA256: capturegit.Digest(raw), ByteLength: uint64(len(raw)), Records: records}
	// The header has no cursors, revision or navigation position yet. Hash complete
	// ordered section identities/metadata, not page size or offset. The retained
	// capture reference binds ID, digest AND byte length, not just its pathname.
	revisionBytes, err := json.Marshal(struct {
		Header   CaptureReadingPage
		Sections []CaptureReadingPart
	}{page, []CaptureReadingPart{section}})
	if err != nil {
		return fail(err)
	}
	page.Revision = identity(revisionBytes).ID
	if request.After != "" && cursor.Revision != page.Revision {
		return fail(errors.New("capture reading: stale revision"))
	}
	page.Total = len(chunks)
	start := cursor.Offset
	if start > page.Total {
		return fail(errors.New("capture reading: offset beyond selection"))
	}
	size := request.Size
	if size == 0 {
		size = 1
	}
	end := start + min(size, page.Total-start) // subtraction before addition avoids overflow
	page.Position = start
	page.End = end == page.Total
	cursorVersion := captureReadingCursorVersion
	if selection.Mode == "relationship" {
		cursorVersion = captureRelationshipReadingCursorVersion
	}
	if selection.Mode == "symbol" {
		cursorVersion = captureSymbolReadingCursorVersion
	}
	page.Replay = encodeCaptureReadingCursor(captureReadingCursor{cursorVersion, *selection, page.Revision, start})
	if !page.End {
		page.Next = encodeCaptureReadingCursor(captureReadingCursor{cursorVersion, *selection, page.Revision, end})
	}
	page.Parts = make([]CaptureReadingPart, 0, end-start)
	offset := 0
	for i, chunk := range chunks {
		if i >= start && i < end {
			part := section
			part.Offset = offset
			part.Text = string(chunk)
			part.Records = readablejson.RecordsForPart(records, offset, len(chunk))
			page.Parts = append(page.Parts, part)
		}
		offset += len(chunk)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	return page, nil
}
