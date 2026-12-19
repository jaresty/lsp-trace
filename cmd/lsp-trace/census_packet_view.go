//go:build darwin || linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
)

const packetViewLimit = 32768
const packetViewQualification = "PRESENTATION_ONLY;AUTHORITY_0;ACCEPTED_FALSE;PROVISIONAL;COMPLETENESS_UNKNOWN;ABSENCE_PROHIBITED;FEATURE_CONSUMER_UNRESOLVED;ANALYZED_VERSION_UNVERIFIED;NO_READING_CLAIM;FULL_ACCOUNTED_INPUT_READ_PER_PAGE;FULL_INPUT_READING_REQUIRED;UNTRUSTED_RETAINED_TEXT"

type packetViewPage struct {
	Schema               string
	RunID                string
	TaskID               string
	InputSHA256          string
	InputBytes           int
	RepresentationSHA256 string
	Offset, Next, Total  int
	Content              string
	NextOperation        []string
	Qualification        string
}

func censusPacketViewOperation(ctx context.Context, s censusSemanticStore, args []string, store string) ([]byte, error) {
	if len(args) != 7 || args[0] != "packet-view" {
		return nil, ai.ErrDurableInventory
	}
	offset, err := strconv.Atoi(args[5])
	if err != nil {
		return nil, ai.ErrDurableInventory
	}
	return censusPacketView(ctx, s, args[1], args[2], args[3], args[4], offset, args[6], store)
}

// The same native accounted packet is assembled on EVERY page. This is not a
// cache, a lease, or a semantic operation. Legacy tasks need not advertise a hash.
func censusPacketView(ctx context.Context, s censusSemanticStore, run, id, inputPin, viewPin string, offset int, format, store string) ([]byte, error) {
	if ctx == nil || run == "" || id == "" || store == "" || offset < 0 || inputPin == "" || viewPin == "" || (inputPin == "-" || viewPin == "-") && offset != 0 || format != "text" && format != "json" {
		return nil, ai.ErrDurableInventory
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t, err := s.Task(ctx, run, id)
	if err != nil {
		return nil, err
	}
	if t.RunID != run || t.TaskID != id || t.Status != "PENDING" || t.Phase != "Describe" {
		return nil, ai.ErrDurableInventory
	}
	raw, err := censusSemanticPacket(ctx, s, run, id)
	if err != nil {
		return nil, err
	}
	inputHash := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	if inputPin != "-" && inputPin != inputHash {
		return nil, ai.ErrDurableInventory
	}
	presentation, err := censusPacketPresentation(ctx, raw)
	if err != nil {
		return nil, err
	}
	hash := fmt.Sprintf("sha256:%x", sha256.Sum256(presentation))
	if viewPin != "-" && viewPin != hash {
		return nil, ai.ErrDurableInventory
	}
	if offset > len(presentation) || offset < len(presentation) && !utf8.RuneStart(presentation[offset]) {
		return nil, ai.ErrDurableInventory
	}
	p := packetViewPage{Schema: "lsp-trace.packet-view-page.v1", RunID: run, TaskID: id, InputSHA256: inputHash, InputBytes: len(raw), RepresentationSHA256: hash, Offset: offset, Total: len(presentation), Qualification: packetViewQualification}
	end := offset + min(24000, len(presentation)-offset)
	for end > offset && end < len(presentation) && !utf8.RuneStart(presentation[end]) {
		end--
	}
	var result []byte
	for {
		p.Next, p.Content, p.NextOperation = end, string(presentation[offset:end]), nil
		if end < len(presentation) {
			p.NextOperation = []string{"lsp-trace", "census", "durable", "packet-view", run, id, inputHash, hash, strconv.Itoa(end), format, "--store", store}
		}
		result, err = censusEncodePacketView(p, format)
		if err != nil {
			return nil, err
		}
		if len(result) <= packetViewLimit {
			break
		}
		if end == offset {
			return nil, ai.ErrDurableInventory
		}
		end = offset + (end-offset)/2
		for end > offset && end < len(presentation) && !utf8.RuneStart(presentation[end]) {
			end--
		}
		if end == offset {
			return nil, ai.ErrDurableInventory
		}
	}
	// Recheck AFTER rendering and final fitting too; mutable accounting fields are
	// deliberately not compared. A transition after this observation is not leased.
	final, err := s.Task(ctx, run, id)
	if err != nil {
		return nil, err
	}
	if final.RunID != run || final.TaskID != id || final.Status != "PENDING" || final.Phase != t.Phase || final.InputSHA256 != t.InputSHA256 || final.Sequence != t.Sequence || !packetViewInputLength(final, len(raw)) {
		return nil, ai.ErrDurableInventory
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func packetViewInputLength(t ai.DurableTask, n int) bool {
	for _, a := range t.Artifacts {
		if a.ID == "input" {
			return a.Bytes == n
		}
	}
	return false
}

func censusEncodePacketView(p packetViewPage, format string) ([]byte, error) {
	if format == "json" {
		b, err := packetViewJSON(p)
		return append(b, '\n'), err
	}
	// Metadata stays JSON-quoted (including untrusted identifiers/argv); only the
	// length-framed, already display-safe presentation is written as readable text.
	content := p.Content
	p.Content = ""
	b, err := packetViewJSON(p)
	if err != nil {
		return nil, err
	}
	b = append(b, []byte(fmt.Sprintf("\n--- Content: %d presentation bytes ---\n", len(content)))...)
	b = append(b, content...)
	return append(b, '\n'), nil
}

// Keep metadata/JSON transports terminal-safe too, including supplementary
// format characters. JSON surrogate pairs preserve the exact decoded text.
func packetViewJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	for _, r := range string(raw) {
		if r < 128 {
			b.WriteRune(r)
		} else if r <= 0xffff {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, hi, lo)
		}
	}
	return []byte(b.String()), nil
}
