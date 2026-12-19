package inventoryview

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Human rendering is a projection of the already selected, validated result.
// It does not select evidence, fetch backing data, or change the JSON contract.
func renderHuman(result object, path string, limit int) ([]byte, error) {
	h := humanWriter{path: path, snapshot: str(result["snapshot"])}
	view := str(result["view"])
	data := obj(result["data"])
	h.line("Offline inventory — %s", view)
	h.field("", "Snapshot", result["snapshot"])
	h.field("", "Selection scope", result["selection_scope"])
	if selector := str(result["selector"]); selector != "" {
		h.field("", "Exact selector", selector)
	}
	switch view {
	case "overview":
		h.overview(data)
	case "group":
		h.group(data)
	case "symbol":
		h.symbol(data)
	case "source":
		h.source(data)
	case "rationale":
		h.rationale(data)
	case "scope":
		h.scope(data)
	}
	h.pagination(obj(result["page"]), view, str(result["selector"]), limit)
	h.section("Global qualifications (retained, unauthenticated)")
	h.fields(obj(result["global"]))
	h.line("%s", str(result["ceiling"]))
	h.section("Navigate with this snapshot")
	for _, v := range []string{"overview", "rationale", "scope"} {
		h.line("%s: %s", v, h.command(v, ""))
	}
	if view == "source" {
		h.line("Symbol: %s", h.command("symbol", str(result["selector"])))
	}
	if view == "symbol" || view == "source" {
		h.section("Optional attached evidence navigation")
		h.line("%s", attachmentHint)
		argv := attachmentArgv(path, str(result["selector"]), h.snapshot)
		words := []string{"lsp-trace", "census", "durable", "inventory-context"}
		for i, arg := range argv[4:] {
			if i == 2 || i == 4 {
				words = append(words, arg)
			} else {
				words = append(words, shellWord(arg))
			}
		}
		h.line("Attach: %s", strings.Join(words, " "))
		h.line("%s", consumerAttachmentHint)
		consumerWords := []string{}
		for _, arg := range consumerAttachmentArgv(path, str(result["selector"]), h.snapshot) {
			consumerWords = append(consumerWords, shellWord(arg))
		}
		h.line("Consumer: %s", strings.Join(consumerWords, " "))
	}
	h.line("Human display escapes control/format characters; source newlines and tabs are preserved. Use --json for exact strings.")
	if h.err != nil {
		return nil, h.err
	}
	// Escape only after the complete view is assembled. Run enforces the same
	// byte cap on these escaped bytes, before the first write to the output sink.
	return []byte(displaySafe(h.String())), nil
}

type humanWriter struct {
	strings.Builder
	path, snapshot string
	err            error
}

func (h *humanWriter) line(format string, args ...any) { fmt.Fprintf(&h.Builder, format+"\n", args...) }
func (h *humanWriter) section(title string)            { h.line("\n%s", title) }
func keys(m object) []string {
	k := make([]string, 0, len(m))
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}
func (h *humanWriter) plain(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, e := json.Marshal(v)
	if e != nil {
		h.err = e
		return ""
	}
	return string(b)
}
func (h *humanWriter) fields(m object) {
	if len(m) == 0 {
		h.line("(not supplied)")
		return
	}
	for _, k := range keys(m) {
		h.field("", k, m[k])
	}
}

// Metadata keeps original field labels and values, with sorted map keys and
// retained array order. It is not an inferred semantic summary.
func (h *humanWriter) field(indent, label string, v any) {
	switch x := v.(type) {
	case map[string]any:
		h.line("%s%s:", indent, label)
		if len(x) == 0 {
			h.line("%s  (empty object)", indent)
		}
		for _, k := range keys(x) {
			h.field(indent+"  ", k, x[k])
		}
	case []any:
		h.line("%s%s:", indent, label)
		if len(x) == 0 {
			h.line("%s  (empty list)", indent)
		}
		for i, v := range x {
			switch v.(type) {
			case map[string]any, []any:
				h.field(indent+"  ", fmt.Sprintf("[%d]", i), v)
			default:
				h.line("%s  - %s", indent, h.plain(v))
			}
		}
	default:
		h.line("%s%s: %s", indent, label, h.plain(v))
	}
}
func (h *humanWriter) command(view, selector string) string {
	s := "lsp-trace census inventory " + shellWord(h.path) + " " + view
	if selector != "" {
		s += " " + shellWord(selector)
	}
	return s + " --snapshot " + shellWord(h.snapshot)
}
func (h *humanWriter) pagination(p object, view, selector string, limit int) {
	h.section("Page and continuation")
	if p == nil {
		h.line("No paginated selection supplied for this view.")
		return
	}
	h.line("Page: offset %s; returned %s of %s %s.", h.plain(p["offset"]), h.plain(p["returned"]), h.plain(p["total"]), h.plain(p["unit"]))
	if p["next_offset"] == nil {
		h.line("Continuation: none (end of selection).")
		return
	}
	// Zero is an internal automatic-source sentinel, never a public --limit.
	// Automatic continuations must measure their own response, not reuse the
	// previous computed prefix length as an explicit character limit.
	if limit == 0 {
		h.line("Continue: %s --offset %s", h.command(view, selector), h.plain(p["next_offset"]))
	} else {
		h.line("Continue: %s --offset %s --limit %d", h.command(view, selector), h.plain(p["next_offset"]), limit)
	}
}
func (h *humanWriter) overview(data object) {
	h.section("Groups")
	h.line("Inventory counts: %s groups; %s members.", h.plain(data["group_count"]), h.plain(data["member_count"]))
	rows := array(data["groups"])
	if len(rows) == 0 {
		h.line("(no groups on this page)")
	}
	for _, v := range rows {
		g := obj(v)
		h.line("\nGroup: %s", h.plain(g["ID"]))
		h.field("", "Name", g["Name"])
		h.field("", "Retained description", g["Description"])
		h.field("", "Member count", g["member_count"])
		h.line("Open group: %s", h.command("group", str(g["ID"])))
	}
	h.section("Inventory scope (retained counts and denominator)")
	h.fields(obj(data["scope"]))
}
func (h *humanWriter) group(data object) {
	h.section("Group")
	h.field("", "ID", data["ID"])
	h.field("", "Name", data["Name"])
	h.field("", "Retained description", data["Description"])
	h.section("Members (selected page)")
	rows := array(data["members"])
	if len(rows) == 0 {
		h.line("(no members on this page)")
	}
	for _, v := range rows {
		m := obj(v)
		h.line("\n- Anchor: %s", h.plain(m["Anchor"]))
		h.field("  ", "File", m["File"])
		h.field("  ", "Evidence", m["Evidence"])
		h.field("  ", "Symbol identity", m["symbol_identity"])
		h.field("  ", "Identity state", m["symbol_identity_state"])
		h.field("  ", "Lexical label", m["lexical_label"])
		h.line("  Symbol: %s", h.command("symbol", str(m["Anchor"])))
		h.line("  Source: %s", h.command("source", str(m["Anchor"])))
	}
	h.field("", "Rationale and alternatives", data["rationale_view"])
}
func (h *humanWriter) symbol(data object) {
	h.section("Symbol")
	h.field("", "Anchor", data["Anchor"])
	h.field("", "File", data["File"])
	h.field("", "Evidence", data["Evidence"])
	h.section("Retained judgment")
	j := obj(data["Judgment"])
	for _, k := range []string{"Role", "Behavior", "Boundary", "ConsumerStatus", "Limitations"} {
		if v, ok := j[k]; ok {
			h.field("", k, v)
		}
	}
	if len(j) == 0 {
		h.line("(not supplied)")
	}
	h.section("Lexical observation (separate from body availability)")
	h.fields(obj(data["Observation"]))
	h.identity(obj(data["identity"]))
	h.line("%s", str(data["evidence_interpretation"]))
	h.line("Source: %s", h.command("source", str(data["Anchor"])))
}
func (h *humanWriter) source(data object) {
	h.section("Retained source body")
	h.field("", "Anchor", data["Anchor"])
	h.field("", "File", data["File"])
	h.field("", "Availability", data["availability"])
	if data["availability"] == "embedded" {
		h.line("--- BEGIN RETAINED BODY ---")
		body := str(data["body"])
		h.WriteString(body)
		if !strings.HasSuffix(body, "\n") {
			h.WriteByte('\n')
		}
		h.line("--- END RETAINED BODY ---")
		if body == "" {
			h.line("Embedded body page is empty (not missing).")
		}
		h.field("", "Complete embedded body in this response", data["complete"])
		h.line("%s", str(data["range_note"]))
	} else {
		if state, ok := data["body_state"]; ok {
			h.field("", "Body state", state)
		}
		h.line("No source text is returned; no URI or external backing object was opened.")
	}
	h.field("", "Evidence", data["Evidence"])
	h.identity(obj(data["identity"]))
	h.line("%s", str(data["evidence_interpretation"]))
}
func (h *humanWriter) identity(id object) {
	h.section("Source identity (retained, not authenticated)")
	h.fields(pick(id, "state", "reason", "Version", "body_state"))
	root := obj(id["Root"])
	if v, ok := root["NodeID"]; ok {
		h.field("", "Root NodeID", v)
	}
	if v, ok := root["SymbolIdentity"]; ok {
		h.field("", "Root SymbolIdentity", v)
	}
	if v, ok := root["Disposition"]; ok {
		h.field("", "Root disposition", v)
	}
	if unit, ok := id["RootUnit"]; ok {
		h.section("Retained RootUnit identity and provider/source coordinates")
		h.fields(obj(unit))
	}
	if q, ok := id["qualifications"]; ok {
		h.section("Source qualifications")
		h.fields(obj(q))
	}
	if refs, ok := id["references"]; ok {
		h.section("Supporting references (byte SIZE, not content)")
		m := obj(refs)
		if len(m) == 0 {
			h.line("(none supplied)")
		}
		for _, k := range keys(m) {
			ref := obj(m[k])
			if n, ok := ref["size_bytes"]; ok {
				h.line("%s: reference; %s bytes; not fetched", k, h.plain(n))
			} else {
				h.line("%s: reference; state %s; not fetched", k, h.plain(ref["state"]))
			}
			for _, field := range []string{"ID", "content"} {
				if v, ok := ref[field]; ok {
					h.field("  ", field, v)
				}
			}
		}
	}
}
func (h *humanWriter) rationale(data object) {
	h.section("Proposal and review rationale (retained text)")
	for _, p := range []struct{ key, label string }{{"ProposalReason", "Proposal reason"}, {"ReviewReason", "Review reason"}, {"ProposalRole", "Proposal role"}, {"ReviewRole", "Review role"}, {"FileSemantics", "File semantics"}, {"AffectedProposalGroups", "Affected proposal groups"}, {"AuditNote", "Audit note"}} {
		if v, ok := data[p.key]; ok {
			h.field("", p.label, v)
		}
	}
	h.section("Proposed alternatives (selected membership rows only)")
	rows := array(data["proposed_memberships"])
	if len(rows) == 0 {
		h.line("(none on this page)")
	}
	last := ""
	for _, v := range rows {
		r := obj(v)
		// Valid inventories emit contiguous rows per proposed group. Include every
		// descriptor field in the key: names, IDs or description variants never merge.
		key, e := json.Marshal(pick(r, "ID", "Name", "Description", "member_count"))
		if e != nil {
			h.err = e
			return
		}
		if string(key) != last {
			h.line("\nProposed group: %s", h.plain(r["ID"]))
			h.field("", "Name", r["Name"])
			h.field("", "Retained description", r["Description"])
			h.field("", "Total group members", r["member_count"])
			h.line("Selected membership anchors (page only):")
			last = string(key)
		}
		if a, ok := r["Anchor"]; ok {
			h.line("- Anchor: %s", h.plain(a))
		} else {
			h.line("(empty proposed group; no member anchor)")
		}
	}
}
func (h *humanWriter) scope(data object) {
	h.section("Scope records (retained uncertainty)")
	rows := array(data["records"])
	if len(rows) == 0 {
		h.line("(none on this page)")
	}
	for i, v := range rows {
		r := obj(v)
		h.line("\nRecord %d — %s", i+1, h.plain(r["kind"]))
		h.field("", "Retained", r["retained"])
	}
	h.section("Partition denominator")
	h.fields(obj(data["partition"]))
}

func displayEscape(r rune) bool {
	return (unicode.IsControl(r) && r != '\n' && r != '\t') || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029'
}
func unicodeEscape(r rune) string {
	if r <= 0xffff {
		return fmt.Sprintf(`\u%04x`, r)
	}
	return fmt.Sprintf(`\U%08x`, r)
}

// DisplaySafe applies the published-inventory terminal display policy to text.
// It preserves readable newlines/tabs and visibly escapes other control/format
// characters. The result is presentation-only, not a lossless machine encoding.
func DisplaySafe(s string) string { return displaySafe(s) }

func displaySafe(s string) string {
	var b strings.Builder
	for _, r := range s {
		if displayEscape(r) {
			b.WriteString(unicodeEscape(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Printable arguments use POSIX single quoting. Exceptional control/format
// characters use visible Bash/Zsh ANSI-C quoting, preserving exact argv without
// embedding executable terminal controls in the displayed command.
func shellWord(s string) string {
	special := false
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			special = true
			break
		}
	}
	if !special {
		return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
	}
	var b strings.Builder
	b.WriteString("$'")
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if displayEscape(r) {
				b.WriteString(unicodeEscape(r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('\'')
	return b.String()
}
