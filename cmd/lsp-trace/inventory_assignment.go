package main

import (
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	inv "lsp-trace/inventory"
)

func inventoryArgument(s string) bool { return strings.TrimSpace(s) != "" && utf8.ValidString(s) }

// Native part counts use the platform int range; zero retains the default page.
func parseInventoryPartCount(value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0, inv.ErrInvalid
	}
	return n, nil
}

// Parsing is independent of admission and stdin. The caller supplies every task
// binding; this evidence adapter never acquires work or follows a continuation itself.
func parseInventoryAssignment(args []string) (inv.RunID, inv.Selection, error) {
	invalid := func() (inv.RunID, inv.Selection, error) { return "", inv.Selection{}, inv.ErrInvalid }
	if len(args) < 7 || args[0] != "assignment" {
		return invalid()
	}
	for _, s := range args[1:7] {
		if !inventoryArgument(s) {
			return invalid()
		}
	}
	rev, err := strconv.ParseUint(args[4], 10, 64)
	if err != nil || rev == 0 || (args[6] != "describe" && args[6] != "review") {
		return invalid()
	}
	q := inv.PacketRequest{Task: inv.Task{ID: inv.TaskID(args[3]), Revision: inv.Revision(rev), Evidence: inv.EvidenceRef(args[5]), Kind: args[6]}, Page: inv.PageRequest{}}
	seen := map[string]bool{}
	for rest := args[7:]; len(rest) > 0; {
		flag := rest[0]
		if len(rest) < 2 || !inventoryArgument(rest[1]) {
			return invalid()
		}
		switch flag {
		case "--size", "--after":
			if seen[flag] {
				return invalid()
			}
			seen[flag] = true
			if flag == "--size" {
				n, e := parseInventoryPartCount(rest[1])
				if e != nil {
					return invalid()
				}
				q.Page.Size = n
			} else {
				q.Page.After = rest[1]
			}
		case "--member":
			q.Members = append(q.Members, rest[1])
		case "--section":
			if len(rest) < 3 || !inventoryArgument(rest[2]) {
				return invalid()
			}
			q.Sections = append(q.Sections, inv.PacketSelection{Section: rest[1], MemberID: rest[2]})
			rest = rest[3:]
			continue
		default:
			return invalid()
		}
		rest = rest[2:]
	}
	return inv.RunID(args[2]), inv.Selection{Packet: &q}, nil
}

type inventoryResponse struct {
	run                          inv.RunID
	task                         inv.TaskID
	revision                     inv.Revision
	actor, mode, candidate, file string
	assignment                   string
}

func parseInventoryResponse(args []string) (inventoryResponse, error) {
	var r inventoryResponse
	if len(args) < 10 || args[0] != "respond" || args[len(args)-2] != "--assignment" || !inventoryArgument(args[len(args)-1]) {
		return r, inv.ErrInvalid
	}
	assignment := args[len(args)-1]
	args = args[:len(args)-2]
	for _, s := range args[1:] {
		if !inventoryArgument(s) {
			return r, inv.ErrInvalid
		}
	}
	rev, err := strconv.ParseUint(args[4], 10, 64)
	if err != nil || rev == 0 {
		return r, inv.ErrInvalid
	}
	r = inventoryResponse{run: inv.RunID(args[2]), task: inv.TaskID(args[3]), revision: inv.Revision(rev), actor: args[5], mode: args[6], assignment: assignment}
	switch r.mode {
	case "describe":
		if len(args) != 8 {
			return r, inv.ErrInvalid
		}
		r.file = args[7]
	case "approve", "revise":
		if len(args) != 9 {
			return r, inv.ErrInvalid
		}
		r.candidate, r.file = args[7], args[8]
	default:
		return r, inv.ErrInvalid
	}
	return r, nil
}

func (r inventoryResponse) answer(in io.Reader) (inv.Answer, error) {
	// Actor is a host argument, never part of worker-authored content. This boundary
	// is the same as submit; different actor strings cannot establish independence.
	a := inv.Answer{Actor: r.actor, Assignment: r.assignment}
	var raw []byte
	var err error
	if r.file == "-" {
		raw, err = io.ReadAll(in)
	} else {
		raw, err = os.ReadFile(r.file)
	}
	if err != nil {
		return a, err
	}
	if r.mode == "describe" {
		a.Description = raw
	} else {
		a.Review = &inv.Decision{Candidate: r.candidate, Approve: r.mode == "approve", Reason: string(raw)}
	}
	return a, nil
}

// Presentation only: no Owner, decoding protocol, source resolution, or paging
// loop. All selected bytes are shown, without a second transport chunking layer.
func renderInventoryAssignment(out io.Writer, selection inv.Selection, v inv.View) error {
	if selection.Packet == nil || v.Packet == nil || v.Page == nil {
		return inv.ErrInvalid
	}
	p := inventoryBrowsePrinter{out: out}
	packet, page := v.Packet, v.Page
	p.printf("Inventory assignment — one native page; display-escaped presentation, not lossless transport.\n")
	p.text("Run", string(v.Run))
	p.text("Status", v.Status)
	p.task("Task", &packet.Task)
	p.text("Evidence", string(packet.Evidence))
	p.text("RequestID", packet.RequestID)
	p.text("InputSHA256", packet.InputSHA256)
	p.text("Format", packet.Version)
	p.text("Presentation", packet.Presentation)
	for _, root := range packet.Roots {
		p.text("Root", root)
	}
	p.printf("Members: %d (original order; structural context, not accepted features)\n", len(packet.Members))
	if len(packet.Parts) == 0 {
		for _, m := range packet.Members {
			p.text("Member", m)
		}
	} else {
		p.printf("Full ordered membership: Packet.Members in the JSON view; request manifest explicitly for metadata. Membership is not body delivery. Root context above remains explicit.\n")
	}
	if c := packet.Candidate; c != nil {
		p.printf("Candidate: ID=%s Revision=%d Author=%s Bytes=%d SHA256=%s\n", inventoryBrowseQuote(c.ID), c.Revision, inventoryBrowseQuote(c.Author), c.Bytes, inventoryBrowseQuote(c.SHA256))
	}
	p.printf("Coverage:\n%s\nDelivery:\n%s\n", inventoryBrowseBody(packet.Coverage), inventoryBrowseBody(packet.Delivery))
	if selection.Packet.Members != nil || selection.Packet.Sections != nil {
		p.printf("Explicit evidence only: default two native parts; no implicit instructions, candidate or metadata. For orientation use the same Task with omitted/null selectors and an empty cursor, then follow its own Page.Next.\n")
	} else {
		p.printf("Orientation: the default reaches the first small member body; full metadata remains on this orientation continuation.\n")
	}
	p.printf("Limits: --size counts native parts, not output bytes. Selective reading is permitted; follow claim-critical continuations and disclose unread scope.\n")
	p.printf("Text headers are presentation aids. Full raw span metadata: Packet.Parts[].Records in inventory read DIRECTORY with the Selection JSON below. Inspect dictionary/schema/occurrence context when relying on metadata; select metadata explicitly when absent here.\n")
	p.printf("If a one-part display exceeds the tool window, save the complete output to a file before display, then read consecutive bounded byte ranges through EOF (including long lines); do not truncate or treat a prefix as complete evidence. Keep the JSON view for exact bytes and spans.\n")
	p.printf("Host handoff: report NEEDS_EVIDENCE with exact missing locators, or BLOCKED with the blocker, to the parent without respond. Neither is a persisted Answer or an approval/revision.\n")
	p.printf("Response: the trusted host supplies ACTOR from actual execution identity and the persisted assignment ID (--assignment ID); a distinct reviewer execution is required, not merely a different string. describe takes exact semantic JSON bytes; approve/revise takes exact plain reason bytes.\n")
	// Locator metadata is not evidence delivery. In particular, author correction
	// feedback remains an explicit Selection.Rejection read, never reviewer input.
	locator := func(name string, s any) {
		b, err := json.Marshal(s)
		if err != nil {
			if p.err == nil {
				p.err = err
			}
			return
		}
		p.printf("%s: %s\n", name, inventoryBrowseBody(string(b)))
	}
	locator("Selection", selection)
	locator("AdditionalReading", packet.AdditionalReading)
	if packet.SourceReading != nil {
		locator("SourceReading", packet.SourceReading)
	}
	if packet.RejectionReading != nil {
		locator("RejectionReading", packet.RejectionReading)
	}
	p.text("Page.Revision", page.Revision)
	p.printf("TotalParts: %d\nPartsFetched: %d\n", page.Total, len(packet.Parts))
	p.text("Page.Next", page.Next)
	if page.Next != "" {
		p.printf("Continuation: repeat the exact assignment and member/section selections with --after %s (argument value, not shell syntax). No later page was fetched.\n", inventoryBrowseQuote(page.Next))
	}
	for i, part := range packet.Parts {
		p.printf("Part %d: Section=%s Member=%s Path=%s Status=%s Offset=%d Total=%d Bytes=%d SHA256=%s\n", i+1, inventoryBrowseQuote(part.Section), inventoryBrowseQuote(part.MemberID), inventoryBrowseQuote(part.ContentPath), inventoryBrowseQuote(part.Status), part.Offset, part.Total, len(part.Content), inventoryBrowseQuote(part.SHA256))
		if len(part.Records) > 0 {
			p.printf("Records: %d intersecting; only boundary continuations labeled below (schema columns in complete section; -1 means non-row). Full spans in Packet.Parts[].Records.\n", len(part.Records))
		}
		for _, record := range part.Records {
			before, after := record.Start < part.Offset, record.End > part.Offset+len(part.Content)
			if before || after {
				p.printf("Record: Path=%s Schema=%d Bytes=[%d,%d) ContinuesBefore=%t ContinuesAfter=%t\n", inventoryBrowseQuote(record.Path), record.Schema, record.Start, record.End, before, after)
			}
		}
		p.printf("--- BEGIN part %d (display-escaped; LF/TAB preserved) ---\n%s\n--- END part %d (separator newline is not content) ---\n", i+1, inventoryBrowseBody(string(part.Content)), i+1)
	}
	return p.err
}
