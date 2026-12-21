package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	inv "lsp-trace/inventory"
)

// parseInventoryBrowse performs argument validation without opening the snapshot
// or reading stdin. Each successful parse creates exactly one explicit selector.
func parseInventoryBrowse(args []string) (inv.RunID, inv.Selection, error) {
	invalid := func() (inv.RunID, inv.Selection, error) { return "", inv.Selection{}, inv.ErrInvalid }
	valid := func(s string) bool { return strings.TrimSpace(s) != "" && utf8.ValidString(s) }
	if len(args) < 3 || args[0] != "browse" || !valid(args[1]) || !valid(args[2]) {
		return invalid()
	}
	run := inv.RunID(args[2])
	rest := args[3:]
	if len(rest) > 0 && rest[0] == "show" {
		if len(rest) != 4 || !valid(rest[1]) || !valid(rest[2]) {
			return invalid()
		}
		n, err := strconv.ParseUint(rest[3], 10, 64)
		if err != nil || n == 0 {
			return invalid()
		}
		return run, inv.Selection{Reviewed: &inv.ReviewedRequest{Evidence: inv.EvidenceRef(rest[1]), Candidate: rest[2], Revision: inv.Revision(n)}}, nil
	}
	if len(rest) > 0 && rest[0] == "list" {
		rest = rest[1:]
	}
	page := inv.PageRequest{Size: 20}
	seen := map[string]bool{}
	for len(rest) > 0 {
		flag := rest[0]
		if len(rest) < 2 || seen[flag] {
			return invalid()
		}
		seen[flag] = true
		switch flag {
		case "--size":
			n, err := strconv.Atoi(rest[1])
			if err != nil || n < 0 {
				return invalid()
			}
			page.Size = n
		case "--after":
			if !valid(rest[1]) {
				return invalid()
			}
			page.After = rest[1]
		default:
			return invalid()
		}
		rest = rest[2:]
	}
	return run, inv.Selection{GroupIndex: &page}, nil
}

// Metadata is single-line, quoted presentation, never executable shell syntax.
// QuoteToASCII also escapes format characters and Unicode line separators.
func inventoryBrowseQuote(s string) string { return strconv.QuoteToASCII(s) }

// Escape literal backslashes first so a literal "\\u001b" is distinguishable
// from an escaped ESC. LF and TAB, including leading/trailing whitespace, remain.
func inventoryBrowseBody(s string) string {
	return censusDisplaySafe(strings.ReplaceAll(s, `\`, `\\`))
}

type inventoryBrowsePrinter struct {
	out io.Writer
	err error
}

func (p *inventoryBrowsePrinter) printf(format string, args ...any) {
	if p.err == nil {
		_, p.err = fmt.Fprintf(p.out, format, args...)
	}
}
func (p *inventoryBrowsePrinter) text(name, value string) {
	p.printf("%s: %s\n", name, inventoryBrowseQuote(value))
}
func (p *inventoryBrowsePrinter) task(name string, t *inv.Task) {
	if t == nil {
		p.printf("%s: null\n", name)
		return
	}
	p.printf("%s: ID=%s Kind=%s Revision=%d Evidence=%s\n", name, inventoryBrowseQuote(string(t.ID)), inventoryBrowseQuote(t.Kind), t.Revision, inventoryBrowseQuote(string(t.Evidence)))
}

// renderInventoryBrowse is presentation of one already-selected Read result. It
// has no Owner, snapshot access, source resolver or continuation capability.
func renderInventoryBrowse(out io.Writer, snapshot string, selection inv.Selection, v inv.View) error {
	p := inventoryBrowsePrinter{out: out}
	p.printf("Inventory browse — presentation, not exact transport; inventory read remains lossless JSON.\n")
	p.text("Run", string(v.Run))
	p.text("Status", v.Status)
	p.text("Failure", v.Failure)
	if selection.GroupIndex != nil {
		g, page := v.GroupIndex, v.Page
		if g == nil || page == nil {
			return inv.ErrInvalid
		}
		if g.LastApprovedGrouping == nil {
			p.printf("LastApprovedGrouping: null\n")
		} else {
			p.printf("LastApprovedGrouping: Candidate=%s Revision=%d\n", inventoryBrowseQuote(g.LastApprovedGrouping.Candidate), g.LastApprovedGrouping.Revision)
		}
		p.printf("Stale: %t\nPending: %t\n", g.Stale, g.Pending)
		p.text("Qualification", g.Qualification)
		p.text("Delivery", g.Delivery)
		p.text("Page.Revision", page.Revision)
		p.printf("Total: %d\nRowsFetched: %d\n", page.Total, len(g.Rows))
		p.text("Page.Next", page.Next)
		for _, row := range g.Rows {
			p.printf("Row: Kind=%s GroupID=%s", inventoryBrowseQuote(row.Kind), inventoryBrowseQuote(row.GroupID))
			if row.Kind == "group" {
				p.printf(" Label=%s", inventoryBrowseQuote(row.Label))
			}
			if row.Reviewed != nil {
				q := row.Reviewed
				p.printf(" Evidence=%s Candidate=%s AuthoredRevision=%d", inventoryBrowseQuote(string(q.Evidence)), inventoryBrowseQuote(q.Candidate), q.Revision)
			}
			p.printf("\n")
			if row.Reviewed != nil {
				q := row.Reviewed
				p.printf("  Show argument values (not a shell command): SNAPSHOT=%s RUN=%s action=\"show\" EVIDENCE=%s CANDIDATE=%s REV=%d\n", inventoryBrowseQuote(snapshot), inventoryBrowseQuote(string(v.Run)), inventoryBrowseQuote(string(q.Evidence)), inventoryBrowseQuote(q.Candidate), q.Revision)
			}
		}
		if page.Next != "" {
			p.printf("Next-list argument values (not a shell command): SNAPSHOT=%s RUN=%s action=\"list\" --size=%d --after=%s\n", inventoryBrowseQuote(snapshot), inventoryBrowseQuote(string(v.Run)), selection.GroupIndex.Size, inventoryBrowseQuote(page.Next))
		}
	} else if selection.Reviewed != nil {
		r := v.Reviewed
		if r == nil {
			return inv.ErrInvalid
		}
		p.text("Evidence", string(r.Evidence))
		p.text("Candidate", r.Candidate)
		p.printf("AuthoredRevision: %d\n", r.Revision)
		p.task("Task", &r.Task)
		p.printf("Pending: %t\n", r.Pending)
		p.task("Next", v.Next)
		p.text("Disposition", r.Disposition)
		p.text("Qualification", r.Qualification)
		p.text("Delivery", r.Delivery)
		p.printf("Reminder: last-approved description, not current group membership; discovery and show are not an atomic snapshot.\n")
		s := r.Source
		p.text("Source.Version", s.Version)
		p.text("Source.ID", s.ID)
		p.text("Source.InputID", s.InputID)
		p.text("Source.URI", s.URI)
		p.text("Source.SourceDigest", s.SourceDigest)
		p.text("Source.Revision", s.Revision)
		p.text("Source.Privacy", s.Privacy)
		p.text("Source.Workspace", s.Workspace)
		p.text("Source.SessionID", s.SessionID)
		p.text("Source.DocumentVersion", s.DocumentVersion)
		p.text("Source.PositionEncoding", s.PositionEncoding)
		p.text("Source.SymbolID", s.SymbolID)
		p.printf("Source.Generation: %d\n", s.Generation)
		p.printf("Source.RangeConvention: retained Line/Character coordinates, unchanged; no editor-line conversion applied.\n")
		p.printf("Source.DisplayRange: %+v\nSource.SelectionRange: %+v\n", s.DisplayRange, s.SelectionRange)
		p.text("Source.ClaimCeiling", s.ClaimCeiling)
		p.printf("OriginalDescription.Bytes: %d\n", r.Bytes)
		p.text("OriginalDescription.SHA256", r.SHA256)
		p.printf("--- BEGIN original description (display-escaped; LF/TAB preserved) ---\n")
		p.printf("%s", inventoryBrowseBody(string(r.Description)))
		p.printf("\n--- END original description (separator newline is not original content) ---\n")
	} else {
		return inv.ErrInvalid
	}
	return p.err
}
