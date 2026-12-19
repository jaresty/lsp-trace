// Package inventoryview reads standalone inventory bytes, never stores or source URIs.
package inventoryview

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const MaxInput = 64 << 20
const MaxOutput = 48 << 10
const MaxValues = 1_000_000
const schema = "lsp-trace.ordinary-discovery-inventory.v1"
const manifestVersion = "lsp-trace.retained-workspace-root-manifest.v3"
const ceiling = "Retained caller claims only: provisional, unauthenticated; no semantic acceptance, runtime-call inference, source authenticity, completeness or absence is established by this reader."
const lexical = "Observation.Basis describes lexical attribution, not blanket evidence availability. An UNKNOWN lexical observation can coexist with an embedded retained body. References below are byte sizes, not content; no backing objects or source URIs are opened."

// Usage intentionally places flags after the view and its exact selector.
const Usage = "census inventory FILE overview|rationale|scope [--offset N --limit N] [--json] [--snapshot SHA256]; census inventory FILE group GROUP_ID|symbol ANCHOR|source ANCHOR [--json] [--snapshot SHA256] [--offset N --limit N (group/source only)]; optional explicit attachment: census durable inventory-context FILE ANCHOR --store STORE --snapshot HASH"

type object = map[string]any

func obj(v any) object { m, _ := v.(map[string]any); return m }
func str(v any) string { s, _ := v.(string); return s }
func pick(m object, keys ...string) object {
	o := object{}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			o[k] = v
		}
	}
	return o
}
func array(v any) []any { a, _ := v.([]any); return a }

// parseValue rejects duplicate keys at every depth, including ignored provenance.
func parseValue(d *json.Decoder, depth int, remaining *int) (any, error) {
	*remaining = *remaining - 1
	if *remaining < 0 {
		return nil, fmt.Errorf("JSON exceeds %d-value parsing limit", MaxValues)
	}
	if depth > 128 {
		return nil, errors.New("JSON nesting exceeds 128")
	}
	t, e := d.Token()
	if e != nil {
		return nil, e
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return t, nil
	}
	switch delim {
	case '{':
		m := object{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return nil, e
			}
			s, ok := k.(string)
			if !ok {
				return nil, errors.New("invalid object key")
			}
			if _, ok = m[s]; ok {
				return nil, fmt.Errorf("duplicate JSON key %q", s)
			}
			v, e := parseValue(d, depth+1, remaining)
			if e != nil {
				return nil, e
			}
			m[s] = v
		}
		t, e = d.Token()
		if e != nil || t != json.Delim('}') {
			return nil, errors.New("unterminated object")
		}
		return m, nil
	case '[':
		a := []any{}
		for d.More() {
			v, e := parseValue(d, depth+1, remaining)
			if e != nil {
				return nil, e
			}
			a = append(a, v)
		}
		t, e = d.Token()
		if e != nil || t != json.Delim(']') {
			return nil, errors.New("unterminated array")
		}
		return a, nil
	}
	return nil, errors.New("unexpected JSON delimiter")
}

// encoding/json replaces unpaired UTF-16 escapes with U+FFFD. Refuse them
// rather than silently changing a retained identity or source body.
func checkUnicodeEscapes(b []byte) error {
	inString := false
	for i := 0; i < len(b); i++ {
		if b[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || b[i] != '\\' {
			continue
		}
		if i+1 >= len(b) {
			return errors.New("incomplete JSON escape")
		}
		if b[i+1] != 'u' {
			i++
			continue
		}
		if i+6 > len(b) {
			return errors.New("incomplete Unicode escape")
		}
		u, e := strconv.ParseUint(string(b[i+2:i+6]), 16, 16)
		if e != nil {
			return errors.New("invalid Unicode escape")
		}
		if u >= 0xDC00 && u <= 0xDFFF {
			return errors.New("unpaired Unicode surrogate")
		}
		if u >= 0xD800 && u <= 0xDBFF {
			if i+12 > len(b) || b[i+6] != '\\' || b[i+7] != 'u' {
				return errors.New("unpaired Unicode surrogate")
			}
			v, e := strconv.ParseUint(string(b[i+8:i+12]), 16, 16)
			if e != nil || v < 0xDC00 || v > 0xDFFF {
				return errors.New("unpaired Unicode surrogate")
			}
			i += 11
		} else {
			i += 5
		}
	}
	return nil
}

func read(path string) (object, string, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, "", e
	}
	defer f.Close()
	s, e := f.Stat()
	if e != nil {
		return nil, "", e
	}
	if !s.Mode().IsRegular() {
		return nil, "", errors.New("inventory must be a regular local file")
	}
	if s.Size() > MaxInput {
		return nil, "", fmt.Errorf("inventory exceeds %d-byte input limit", MaxInput)
	}
	b, e := io.ReadAll(io.LimitReader(f, MaxInput+1))
	if e != nil {
		return nil, "", e
	}
	if len(b) > MaxInput {
		return nil, "", fmt.Errorf("inventory exceeds %d-byte input limit", MaxInput)
	}
	if !utf8.Valid(b) {
		return nil, "", errors.New("inventory is not UTF-8")
	}
	if e := checkUnicodeEscapes(b); e != nil {
		return nil, "", e
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	remaining := MaxValues
	v, e := parseValue(d, 0, &remaining)
	if e != nil {
		return nil, "", e
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, "", errors.New("trailing JSON content")
	}
	m := obj(v)
	if m == nil || str(m["Schema"]) != schema {
		return nil, "", errors.New("unsupported inventory schema (expected " + schema + ")")
	}
	h := sha256.Sum256(b)
	return m, hex.EncodeToString(h[:]), nil
}

type inventory struct {
	raw, explanation, items, evidence, traces object
	groups                                    []any
	members                                   map[string]object
}

func validate(m object) (inventory, error) {
	in := inventory{raw: m, explanation: obj(m["Explanation"]), evidence: obj(m["EvidenceIDs"]), traces: obj(m["MixedTraces"]), members: map[string]object{}}
	in.items = obj(in.explanation["Items"])
	for _, entry := range []struct {
		m   object
		key string
	}{{m, "UntouchedGaps"}, {m, "Dispositions"}, {in.explanation, "ProposedGroups"}, {obj(m["PartitionAccounting"]), "Ranges"}} {
		if v := entry.m[entry.key]; v != nil {
			if _, ok := v.([]any); !ok {
				return in, fmt.Errorf("%s must be an array or null", entry.key)
			}
		}
	}
	for _, key := range []string{"MixedTraces", "PartitionAccounting"} {
		if v := m[key]; v != nil && obj(v) == nil {
			return in, fmt.Errorf("%s must be an object or null", key)
		}
	}
	proposedIDs := map[string]bool{}
	for _, v := range array(in.explanation["ProposedGroups"]) {
		g := obj(v)
		id := str(g["ID"])
		if id == "" || proposedIDs[id] {
			return in, errors.New("missing or duplicate proposed group ID")
		}
		proposedIDs[id] = true
		members, ok := g["Members"].([]any)
		if !ok {
			return in, errors.New("proposed Members must be an array")
		}
		for _, a := range members {
			if _, ok := a.(string); !ok {
				return in, errors.New("proposed anchor must be a string")
			}
		}
	}
	var ok bool
	in.groups, ok = m["Groups"].([]any)
	if !ok || in.items == nil || in.evidence == nil {
		return in, errors.New("Groups, Explanation.Items and EvidenceIDs are required")
	}
	ids := map[string]bool{}
	for _, v := range in.groups {
		g := obj(v)
		id := str(g["ID"])
		if id == "" || ids[id] {
			return in, errors.New("missing or duplicate group ID")
		}
		ids[id] = true
		members, ok := g["Members"].([]any)
		if !ok {
			return in, errors.New("group Members must be an array")
		}
		for _, v := range members {
			member := obj(v)
			a := str(member["Anchor"])
			ev, eok := member["Evidence"].(string)
			eid, idok := in.evidence[a].(string)
			item := obj(in.items[a])
			if a == "" || in.members[a] != nil {
				return in, errors.New("missing or duplicate member anchor")
			}
			if !eok || !idok || ev != eid || item == nil {
				return in, fmt.Errorf("evidence/explanation join conflict for %q", a)
			}
			f, fok := member["File"].(string)
			if !fok || item["File"] != f {
				return in, fmt.Errorf("file join conflict for %q", a)
			}
			in.members[a] = member
		}
	}
	return in, nil
}
func page(a []any, offset, limit int) ([]any, int, error) {
	if offset > len(a) {
		return nil, 0, errors.New("offset exceeds selection total")
	}
	end := offset + limit
	if end > len(a) {
		end = len(a)
	}
	next := -1
	if end < len(a) {
		next = end
	}
	return a[offset:end], next, nil
}
func paging(total, offset, returned, next int, unit string) object {
	var n any
	if next >= 0 {
		n = next
	}
	return object{"total": total, "offset": offset, "returned": returned, "next_offset": n, "unit": unit}
}
func (in inventory) identity(a string) (object, string, error) {
	v, exists := in.traces[a]
	if !exists {
		return object{"state": "unavailable", "reason": "manifest missing"}, "", nil
	}
	if v == nil {
		return object{"state": "unavailable", "reason": "manifest null"}, "", nil
	}
	m := obj(v)
	if m == nil {
		return nil, "", errors.New("manifest must be an object or null")
	}
	if str(m["Version"]) != manifestVersion {
		return object{"state": "unavailable", "reason": "unsupported manifest version", "Version": m["Version"]}, "", nil
	}
	root := obj(m["Root"])
	unit := obj(m["RootUnit"])
	for _, field := range []struct {
		m   object
		key string
	}{{root, "NodeID"}, {unit, "InputID"}} {
		if v, ok := field.m[field.key]; ok {
			if _, ok := v.(string); !ok {
				return nil, "", fmt.Errorf("%s must be a string", field.key)
			}
		}
	}
	node := str(root["NodeID"])
	input := str(unit["InputID"])
	if node != input {
		return nil, "", errors.New("Root.NodeID / RootUnit.InputID conflict")
	}
	if node == "" {
		return object{"state": "unavailable", "reason": "root identity not supplied"}, "", nil
	}
	id := object{"state": "retained", "Root": pick(root, "NodeID", "Disposition"), "RootUnit": pick(unit, "Version", "ID", "InputID", "URI", "SymbolID", "SourceDigest", "Revision", "DocumentVersion", "PositionEncoding", "DisplayRange", "SelectionRange", "Privacy", "ClaimCeiling"), "qualifications": pick(m, "Version", "SourceVersion", "PolicyStatus", "SourceCeiling", "Completeness", "Absence", "Authority", "Accepted")}
	// The projection's symbol label is retained identity, not its potentially
	// enormous occurrence/execution lists.
	obj(id["Root"])["SymbolIdentity"] = obj(root["Projection"])["SymbolIdentity"]
	refs := object{}
	for _, k := range []string{"SharedContext", "SharedIndex", "Seal", "GlobalPartition"} {
		if v, ok := m[k]; ok {
			if v == nil {
				refs[k] = object{"type": "reference", "state": "null"}
				continue
			}
			ref := obj(v)
			if ref == nil {
				return nil, "", fmt.Errorf("%s reference must be an object", k)
			}
			n, ok := ref["Bytes"].(json.Number)
			if !ok {
				return nil, "", fmt.Errorf("%s.Bytes must be a byte SIZE", k)
			}
			size, e := n.Int64()
			if e != nil || size < 0 {
				return nil, "", fmt.Errorf("%s.Bytes invalid byte SIZE", k)
			}
			refs[k] = object{"type": "reference", "ID": ref["ID"], "size_bytes": size, "content": "not embedded by this reference"}
		}
	}
	id["references"] = refs
	body, exists := unit["Body"]
	state := "missing"
	s := ""
	if exists {
		if body == nil {
			state = "null"
		} else {
			var ok bool
			s, ok = body.(string)
			if !ok {
				return nil, "", errors.New("RootUnit.Body must be string or null")
			}
			state = "embedded"
		}
	}
	id["body_state"] = state
	return id, s, nil
}

// Run validates and buffers the entire selected result before the first output write.
// It has no access to owner, acquisition, current-source or publication APIs.
func Run(args []string, out io.Writer) error {
	if len(args) < 2 {
		return errors.New(Usage)
	}
	path, view := args[0], args[1]
	rest := args[2:]
	selector := ""
	switch view {
	case "group", "symbol", "source":
		if len(rest) == 0 || strings.HasPrefix(rest[0], "--") {
			return errors.New(Usage)
		}
		selector = rest[0]
		rest = rest[1:]
	case "overview", "rationale", "scope":
	default:
		return errors.New(Usage)
	}
	fs := flag.NewFlagSet("inventory", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	machine := fs.Bool("json", false, "structured output")
	expected := fs.String("snapshot", "", "expected whole-file SHA256")
	offset := fs.Int("offset", 0, "zero-based retained-order offset")
	limit := fs.Int("limit", 20, "maximum entries or explicit source Unicode code points")
	if e := fs.Parse(rest); e != nil {
		return fmt.Errorf("%w; %s", e, Usage)
	}
	if fs.NArg() != 0 {
		return errors.New(Usage)
	}
	limitExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "limit" {
			limitExplicit = true
		}
	})
	autoSource := view == "source" && !limitExplicit
	if *offset < 0 || *limit < 1 || *limit > 4096 {
		return errors.New("offset must be >=0 and limit must be 1..4096")
	}
	if view == "symbol" {
		bad := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "offset" || f.Name == "limit" {
				bad = true
			}
		})
		if bad {
			return errors.New("symbol does not accept paging flags")
		}
	}
	if *offset > 0 && *expected == "" {
		return errors.New("continuation requires --snapshot from the first page")
	}
	if *expected != "" {
		b, e := hex.DecodeString(*expected)
		if e != nil || len(b) != 32 || strings.ToLower(*expected) != *expected {
			return errors.New("snapshot must be 64 lowercase SHA256 hex characters")
		}
	}
	raw, hash, e := read(path)
	if e != nil {
		return e
	}
	if *expected != "" && *expected != hash {
		return errors.New("snapshot mismatch: inventory bytes changed; restart from overview")
	}
	in, e := validate(raw)
	if e != nil {
		return e
	}
	result := object{"schema": "lsp-trace.inventory-view.v1", "snapshot": hash, "view": view, "selector": selector, "selection_scope": "exact retained inventory; pages use retained order", "ceiling": ceiling, "global": pick(raw, "Schema", "RunID", "Status", "Authority", "Accepted", "Completeness", "Feature", "Consumer", "Absence", "ReviewMode", "ReviewIdentity", "ProposalRevision", "ReviewedRevision"), "navigation": object{"overview": "overview", "rationale": "rationale", "scope": "scope (retained gaps, dispositions and partition ranges)", "group": "group GROUP_ID", "symbol": "symbol ANCHOR", "source": "source ANCHOR", "followup": "reuse --snapshot with this result's snapshot"}}
	var sourceRemaining string
	var sourceTotal int
	switch view {
	case "overview":
		rows := []any{}
		for _, v := range in.groups {
			g := obj(v)
			r := pick(g, "ID", "Name", "Description")
			r["member_count"] = len(array(g["Members"]))
			rows = append(rows, r)
		}
		p, n, e := page(rows, *offset, *limit)
		if e != nil {
			return e
		}
		result["data"] = object{"groups": p, "group_count": len(rows), "member_count": len(in.members), "scope": object{"partition": pick(obj(raw["PartitionAccounting"]), "Run", "Plan", "Denominator", "PlanMembers", "EligibleSources"), "range_count": len(array(obj(raw["PartitionAccounting"])["Ranges"])), "disposition_count": len(array(raw["Dispositions"])), "untouched_gap_count": len(array(raw["UntouchedGaps"])), "details_view": "scope"}}
		result["page"] = paging(len(rows), *offset, len(p), n, "groups")
	case "scope":
		rows := []any{}
		for _, key := range []string{"UntouchedGaps", "Dispositions"} {
			for _, v := range array(raw[key]) {
				rows = append(rows, object{"kind": key, "retained": v})
			}
		}
		for _, v := range array(obj(raw["PartitionAccounting"])["Ranges"]) {
			rows = append(rows, object{"kind": "PartitionAccounting.Range", "retained": v})
		}
		p, n, e := page(rows, *offset, *limit)
		if e != nil {
			return e
		}
		result["data"] = object{"partition": pick(obj(raw["PartitionAccounting"]), "Run", "Plan", "Denominator", "PlanMembers", "EligibleSources"), "records": p}
		result["page"] = paging(len(rows), *offset, len(p), n, "scope records: gaps, dispositions, then partition ranges")
	case "rationale":
		// Page proposed memberships as rows so one large proposed group cannot
		// force an unbounded member-list dump. Empty groups retain one row.
		rows := []any{}
		for _, v := range array(in.explanation["ProposedGroups"]) {
			g := obj(v)
			members := array(g["Members"])
			if len(members) == 0 {
				r := pick(g, "ID", "Name", "Description")
				r["member_count"] = 0
				rows = append(rows, r)
			}
			for _, a := range members {
				r := pick(g, "ID", "Name", "Description")
				r["member_count"] = len(members)
				r["Anchor"] = a
				rows = append(rows, r)
			}
		}
		p, n, e := page(rows, *offset, *limit)
		if e != nil {
			return e
		}
		data := pick(in.explanation, "ProposalRole", "ReviewRole", "FileSemantics", "ProposalReason", "ReviewReason", "AffectedProposalGroups", "AuditNote")
		data["proposed_memberships"] = p
		result["data"] = data
		result["page"] = paging(len(rows), *offset, len(p), n, "proposed memberships (one row for an empty group)")
	case "group":
		var g object
		for _, v := range in.groups {
			if obj(v)["ID"] == selector {
				g = obj(v)
				break
			}
		}
		if g == nil {
			return errors.New("unknown group ID")
		}
		members := array(g["Members"])
		p, n, e := page(members, *offset, *limit)
		if e != nil {
			return e
		}
		rows := []any{}
		for _, v := range p {
			m := obj(v)
			r := pick(m, "Anchor", "File", "Evidence")
			a := str(m["Anchor"])
			r["lexical_label"] = pick(obj(obj(in.items[a])["Observation"]), "Status", "Identifier")
			identity, _, err := in.identity(a)
			if err != nil {
				return err
			}
			r["symbol_identity_state"] = identity["state"]
			r["symbol_identity"] = obj(identity["Root"])["SymbolIdentity"]
			rows = append(rows, r)
		}
		data := pick(g, "ID", "Name", "Description")
		data["members"] = rows
		data["rationale_view"] = "rationale (proposal/review reasons and proposed alternatives)"
		result["data"] = data
		result["page"] = paging(len(members), *offset, len(p), n, "members")
	case "symbol", "source":
		obj(result["navigation"])["inventory_context"] = object{"argv": attachmentArgv(path, selector, hash), "qualification": attachmentHint}
		obj(result["navigation"])["inventory_consumer"] = object{"argv": consumerAttachmentArgv(path, selector, hash), "qualification": consumerAttachmentHint}
		if in.members[selector] == nil {
			return errors.New("unknown symbol anchor")
		}
		id, body, e := in.identity(selector)
		if e != nil {
			return e
		}
		data := object{"Anchor": selector, "File": in.members[selector]["File"], "Evidence": in.evidence[selector], "identity": id, "evidence_interpretation": lexical}
		result["data"] = data
		if view == "symbol" {
			item := obj(in.items[selector])
			data["Judgment"] = pick(obj(item["Judgment"]), "Role", "Behavior", "Boundary", "ConsumerStatus", "Limitations")
			data["Observation"] = pick(obj(item["Observation"]), "Language", "Status", "Excerpt", "Start", "End", "SelectionStart", "SelectionEnd", "PositionEncoding", "Basis", "Identifier", "SoleCallSpelling")
		} else {
			state := str(id["body_state"])
			if state != "embedded" {
				if *offset != 0 {
					return errors.New("cannot continue unavailable source")
				}
				data["availability"] = "unavailable"
				if state != "" {
					data["body_state"] = state
				}
			} else {
				sourceRemaining, sourceTotal, e = sourceRemainder(body, *offset)
				if e != nil {
					return e
				}
				data["availability"] = "embedded"
				data["range_note"] = "page offsets count Unicode code points in embedded Body; retained provider ranges and PositionEncoding are separate, unchanged coordinates"
				if !autoSource {
					setSourcePage(result, runePrefix(sourceRemaining, *limit), sourceTotal, *offset)
				}
			}
		}
	}
	var b []byte
	if autoSource && obj(result["data"])["availability"] == "embedded" {
		b, e = fitSourceResponse(result, path, *machine, sourceRemaining, sourceTotal, *offset)
	} else {
		b, e = encodeView(result, path, *limit, *machine)
	}
	if e != nil {
		return e
	}
	if len(b) > MaxOutput {
		return fmt.Errorf("view exceeds %d-byte output bound; reduce --limit; if an indivisible retained field is too large, this view is unavailable (nothing was clipped)", MaxOutput)
	}
	n, e := out.Write(b)
	if e == nil && n != len(b) {
		e = io.ErrShortWrite
	}
	return e
}
