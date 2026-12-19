//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/inventoryview"
)

// This grammar is part of the hashed presentation, printed once, not per token.
// Literal JSON tokens retain spelling/order/duplicates. Only display whitespace
// is free; original JSON whitespace is explicitly framed for exact restoration.
const packetReadableGrammar = "Packet readable v2 — ordered JSON-like input; duplicate keys and array order retained.\n" +
	"Layout whitespace outside strings/blocks is display-only. ~space N preserves original whitespace.\n" +
	"~text N = JSON string; ~prompt P B = exact prefix + nested payload, encoded as a JSON string.\n" +
	"~lexeme L R = original JSON string token + auxiliary readable text (original token is authoritative).\n" +
	"Headers end LF; lengths count following UTF-8 display bytes; each body has one extra framing LF.\n" +
	"Inside display bodies: LF/TAB literal, \\\\ = backslash, \\uNNNN/\\UNNNNNNNN = control/format escape.\n" +
	"--- JSON-like input ---\n"

func packetDisplay(s string) string {
	return inventoryview.DisplaySafe(strings.ReplaceAll(s, `\`, `\\`))
}
func packetUndisplay(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) {
			return "", ai.ErrDurableInventory
		}
		if s[i+1] == '\\' {
			b.WriteByte('\\')
			i += 2
			continue
		}
		n := 6
		if s[i+1] == 'U' {
			n = 10
		} else if s[i+1] != 'u' {
			return "", ai.ErrDurableInventory
		}
		if i+n > len(s) {
			return "", ai.ErrDurableInventory
		}
		v, e := strconv.ParseUint(s[i+2:i+n], 16, 32)
		if e != nil || !utf8.ValidRune(rune(v)) {
			return "", ai.ErrDurableInventory
		}
		b.WriteRune(rune(v))
		i += n
	}
	return b.String(), nil
}

type packetPresenter struct {
	ctx context.Context
	raw []byte
	pos int
	out strings.Builder
}

func (p *packetPresenter) frame(kind string, bodies ...string) {
	p.out.WriteByte('~')
	p.out.WriteString(kind)
	for _, body := range bodies {
		fmt.Fprintf(&p.out, " %d", len(body))
	}
	p.out.WriteByte('\n')
	for _, body := range bodies {
		p.out.WriteString(body)
		p.out.WriteByte('\n')
	}
}
func (p *packetPresenter) space() {
	start := p.pos
	for p.pos < len(p.raw) && strings.ContainsRune(" \t\r\n", rune(p.raw[p.pos])) {
		p.pos++
	}
	if p.pos != start {
		p.frame("space", packetDisplay(string(p.raw[start:p.pos])))
	}
}
func (p *packetPresenter) line(depth int) {
	p.out.WriteByte('\n')
	p.out.WriteString(strings.Repeat("  ", min(depth, 8)))
}
func (p *packetPresenter) value(depth int) error {
	if e := p.ctx.Err(); e != nil {
		return e
	}
	if depth > 256 || p.pos >= len(p.raw) {
		return ai.ErrDurableInventory
	}
	p.space()
	if p.pos >= len(p.raw) {
		return ai.ErrDurableInventory
	}
	c := p.raw[p.pos]
	switch c {
	case '{', '[':
		close := byte('}')
		if c == '[' {
			close = ']'
		}
		p.out.WriteByte(c)
		p.pos++
		p.space()
		count := 0
		for p.pos < len(p.raw) && p.raw[p.pos] != close {
			// Object fields and container elements get ordinary readable lines; scalar
			// arrays stay compact. No occurrence IDs or punctuation labels are needed.
			if c == '{' || p.raw[p.pos] == '{' || p.raw[p.pos] == '[' {
				p.line(depth + 1)
			}
			if c == '{' {
				if p.raw[p.pos] != '"' {
					return ai.ErrDurableInventory
				}
				if e := p.value(depth + 1); e != nil {
					return e
				}
				p.space()
				if p.pos >= len(p.raw) || p.raw[p.pos] != ':' {
					return ai.ErrDurableInventory
				}
				p.out.WriteString(": ")
				p.pos++
			}
			if e := p.value(depth + 1); e != nil {
				return e
			}
			p.space()
			count++
			if p.pos < len(p.raw) && p.raw[p.pos] == ',' {
				p.out.WriteByte(',')
				p.pos++
				p.space()
				if c == '[' {
					p.out.WriteByte(' ')
				}
			} else {
				break
			}
		}
		if p.pos >= len(p.raw) || p.raw[p.pos] != close {
			return ai.ErrDurableInventory
		}
		if count > 0 && c == '{' {
			p.line(depth)
		}
		p.out.WriteByte(close)
		p.pos++
	case '"':
		start := p.pos
		p.pos++
		for p.pos < len(p.raw) && p.raw[p.pos] != '"' {
			if p.raw[p.pos] == '\\' {
				p.pos++
			}
			p.pos++
		}
		if p.pos >= len(p.raw) {
			return ai.ErrDurableInventory
		}
		p.pos++
		token := p.raw[start:p.pos]
		var text string
		if e := json.Unmarshal(token, &text); e != nil {
			return e
		}
		canonical, _ := json.Marshal(text)
		if !bytes.Equal(canonical, token) {
			// Keep simple, safe noncanonical scalar strings literal too. Expanded or
			// unsafe spellings need an explicit authoritative original lexeme.
			if !strings.ContainsAny(text, "\n\t") && inventoryview.DisplaySafe(string(token)) == string(token) {
				p.out.Write(token)
			} else {
				p.frame("lexeme", packetDisplay(string(token)), packetDisplay(text))
			}
			return nil
		}
		suffix, e := packetJSONSuffix(p.ctx, text)
		if e != nil {
			return e
		}
		if suffix >= 0 && depth < 256 {
			nested := packetPresenter{ctx: p.ctx, raw: []byte(text[suffix:])}
			if e := nested.value(depth + 1); e != nil {
				return e
			}
			nested.space()
			body := nested.out.String()
			restored, e := restorePacketReadableStream([]byte(body), 0)
			if e == nil && nested.pos == len(nested.raw) && text[:suffix]+string(restored) == text {
				p.frame("prompt", packetDisplay(text[:suffix]), body)
				return nil
			}
		}
		if strings.ContainsAny(text, "\n\t") || inventoryview.DisplaySafe(text) != text {
			p.frame("text", packetDisplay(text))
		} else {
			p.out.Write(token)
		}
	default:
		start := p.pos
		for p.pos < len(p.raw) && !strings.ContainsRune(" \t\r\n,]}", rune(p.raw[p.pos])) {
			p.pos++
		}
		if p.pos == start {
			return ai.ErrDurableInventory
		}
		p.out.Write(p.raw[start:p.pos])
	}
	return nil
}

// Retained instructions may contain complete schema/example JSON before the
// actual packet. Skip complete values, but expand only an exact JSON suffix.
func packetJSONSuffix(ctx context.Context, text string) (int, error) {
	for offset := 0; offset < len(text); {
		if e := ctx.Err(); e != nil {
			return -1, e
		}
		next := strings.IndexAny(text[offset:], "{[")
		if next < 0 {
			return -1, nil
		}
		start := offset + next
		d := json.NewDecoder(strings.NewReader(text[start:]))
		var raw json.RawMessage
		if d.Decode(&raw) == nil {
			end := start + int(d.InputOffset())
			if strings.Trim(text[end:], " \t\r\n") == "" {
				return start, nil
			}
			offset = end
		} else {
			offset = start + 1
		}
	}
	return -1, nil
}

func censusPacketPresentation(ctx context.Context, raw []byte) ([]byte, error) {
	if ctx == nil || !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, ai.ErrDurableInventory
	}
	p := packetPresenter{ctx: ctx, raw: raw}
	if e := p.value(0); e != nil {
		return nil, e
	}
	p.space()
	result := []byte(packetReadableGrammar + p.out.String() + "\n")
	restored, e := censusRestorePacketPresentation(result)
	if e != nil || p.pos != len(raw) || !bytes.Equal(restored, raw) {
		return nil, ai.ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	return result, nil
}

func censusRestorePacketPresentation(view []byte) ([]byte, error) {
	if !bytes.HasPrefix(view, []byte(packetReadableGrammar)) || !utf8.Valid(view) {
		return nil, ai.ErrDurableInventory
	}
	return restorePacketReadableStream(view[len(packetReadableGrammar):], 0)
}

// Frame bodies are opaque and length-framed, so source containing quotes,
// tildes, fake headers, braces or any number of newlines cannot terminate one.
func restorePacketReadableStream(view []byte, depth int) ([]byte, error) {
	if depth > 256 {
		return nil, ai.ErrDurableInventory
	}
	var out bytes.Buffer
	for len(view) > 0 {
		if strings.ContainsRune(" \t\r\n", rune(view[0])) {
			view = view[1:]
			continue
		}
		if view[0] == '"' {
			end := 1
			for end < len(view) && view[end] != '"' {
				if view[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(view) {
				return nil, ai.ErrDurableInventory
			}
			end++
			out.Write(view[:end])
			view = view[end:]
			continue
		}
		if view[0] != '~' {
			out.WriteByte(view[0])
			view = view[1:]
			continue
		}
		end := bytes.IndexByte(view, '\n')
		if end < 0 {
			return nil, ai.ErrDurableInventory
		}
		fields := strings.Fields(string(view[:end]))
		view = view[end+1:]
		if len(fields) < 2 {
			return nil, ai.ErrDurableInventory
		}
		kind := fields[0]
		want := 2
		if kind == "~prompt" || kind == "~lexeme" {
			want = 3
		} else if kind != "~text" && kind != "~space" {
			return nil, ai.ErrDurableInventory
		}
		if len(fields) != want {
			return nil, ai.ErrDurableInventory
		}
		bodies := make([][]byte, 0, want-1)
		for _, field := range fields[1:] {
			n, e := strconv.Atoi(field)
			if e != nil || n < 0 || n >= len(view) || view[n] != '\n' {
				return nil, ai.ErrDurableInventory
			}
			bodies = append(bodies, view[:n])
			view = view[n+1:]
		}
		text, e := packetUndisplay(string(bodies[0]))
		if e != nil {
			return nil, e
		}
		switch kind {
		case "~text":
			b, _ := json.Marshal(text)
			out.Write(b)
		case "~space":
			if strings.Trim(text, " \t\r\n") != "" {
				return nil, ai.ErrDurableInventory
			}
			out.WriteString(text)
		case "~lexeme":
			if len(text) < 2 || text[0] != '"' || !json.Valid([]byte(text)) {
				return nil, ai.ErrDurableInventory
			}
			if _, e := packetUndisplay(string(bodies[1])); e != nil {
				return nil, e
			}
			out.WriteString(text)
		case "~prompt":
			payload, e := restorePacketReadableStream(bodies[1], depth+1)
			if e != nil {
				return nil, e
			}
			b, _ := json.Marshal(text + string(payload))
			out.Write(b)
		}
	}
	raw := out.Bytes()
	if !json.Valid(raw) {
		return nil, ai.ErrDurableInventory
	}
	return raw, nil
}
