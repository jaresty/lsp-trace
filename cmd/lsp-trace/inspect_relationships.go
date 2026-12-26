package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"lsp-trace/internal/graph"
	inv "lsp-trace/inventory"
)

const inspectRelationshipsUsage = `Offline questions (no provider is started):
  lsp-trace inspect INVENTORY callers|callees NAME [--file PATH] [--at LINE:COLUMN]
    [--size N] [--graph-after TOKEN] [--observations-after TOKEN] [--json] [--details] [--raw]
NAME is exact and case-sensitive. --file is an exact retained URI or workspace-relative path.
--at requires --file; coordinates are one-based in the retained position encoding.
Default size 20 per section; size 0 means one, not a quota. Copy the Next command to continue both sections.
--details includes retained dependency/relationship identities; --raw includes original provider entry JSON.
--json returns question summary and complete underlying views for this page, without metadata truncation.
Retained evidence is not current-checkout or deletion proof. Saved-native inspect INPUT remains unchanged.`

const questionWarning = "Retained capture only; current checkout correspondence not checked. Absence of a retained edge is not absence of a call or deletion proof."

type relationshipQuestion struct {
	Directory, Verb, Name, File, At string
	Size                            int
	GraphAfter, ObservationsAfter   string
	JSON, Details, Raw              bool
	Position                        *graph.Position
}

type relationshipAnswer struct {
	Question     string
	Warning      string
	Outcome      string
	Discovery    inv.View
	Graph        *inv.View `json:",omitempty"`
	Observations *inv.View `json:",omitempty"`
	Next         string    `json:",omitempty"`
}

// Parse the closed grammar before configuration, directory admission or state access.
func parseRelationshipQuestion(args []string) (relationshipQuestion, error) {
	q := relationshipQuestion{Size: 20}
	if len(args) < 3 || args[0] == "" || (args[1] != "callers" && args[1] != "callees") || args[2] == "" || strings.HasPrefix(args[2], "--") {
		return q, fmt.Errorf("expected INVENTORY callers|callees NAME; see inspect --help")
	}
	q.Directory, q.Verb, q.Name = args[0], args[1], args[2]
	seen := map[string]bool{}
	for i := 3; i < len(args); i++ {
		flag := args[i]
		if seen[flag] {
			return q, fmt.Errorf("duplicate flag %s", flag)
		}
		seen[flag] = true
		switch flag {
		case "--json":
			q.JSON = true
		case "--details":
			q.Details = true
		case "--raw":
			q.Raw = true
		case "--file", "--at", "--size", "--graph-after", "--observations-after":
			if i+1 == len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "--") {
				return q, fmt.Errorf("%s requires a value", flag)
			}
			i++
			value := args[i]
			switch flag {
			case "--file":
				q.File = value
			case "--at":
				q.At = value
			case "--size":
				n, err := strconv.Atoi(value)
				if err != nil || n < 0 {
					return q, fmt.Errorf("--size requires a nonnegative integer")
				}
				q.Size = n
			case "--graph-after":
				q.GraphAfter = value
			case "--observations-after":
				q.ObservationsAfter = value
			}
		default:
			return q, fmt.Errorf("unknown argument %q", flag)
		}
	}
	if q.At != "" {
		parts := strings.Split(q.At, ":")
		if q.File == "" || len(parts) != 2 {
			return q, fmt.Errorf("--at requires --file and positive LINE:COLUMN")
		}
		line, e1 := strconv.ParseUint(parts[0], 10, 32)
		col, e2 := strconv.ParseUint(parts[1], 10, 32)
		if e1 != nil || e2 != nil || line < 1 || col < 1 {
			return q, fmt.Errorf("--at requires positive LINE:COLUMN")
		}
		q.Position = &graph.Position{Line: uint32(line - 1), Character: uint32(col - 1)}
	}
	return q, nil
}

func runInspectRelationshipQuestion(args []string, out, stderr io.Writer) int {
	if len(args) == 3 && (args[2] == "--help" || args[2] == "-h") {
		fmt.Fprintln(out, inspectRelationshipsUsage)
		return 0
	}
	q, err := parseRelationshipQuestion(args)
	if err != nil {
		fmt.Fprintln(stderr, "inspect:", err)
		return 1
	}
	ctx, cancel := signalContext()
	defer cancel()
	return runInventoryWithQuestion(ctx, []string{"read", q.Directory}, nil, out, stderr, &q)
}

type relationshipQuestionReader interface {
	ReadContext(context.Context, inv.RunID, inv.Selection) (inv.View, error)
}

func answerRelationshipQuestion(ctx context.Context, o relationshipQuestionReader, run inv.RunID, q relationshipQuestion, out io.Writer) error {
	d, err := o.ReadContext(ctx, run, inv.Selection{Discovery: &inv.DiscoveryRequest{Name: q.Name, File: q.File, Position: q.Position, Page: inv.PageRequest{Size: q.Size}}})
	if err != nil {
		return err
	}
	a := relationshipAnswer{Question: q.Verb + " " + q.Name, Warning: questionWarning, Discovery: d}
	if d.Discovery == nil {
		return fmt.Errorf("relationship discovery unavailable")
	}
	switch {
	case d.Discovery.Availability != "AVAILABLE":
		a.Outcome = "UNAVAILABLE: " + d.Discovery.Reason
	case d.Discovery.Matches == 0:
		a.Outcome = "Not found in retained capture; this is not evidence of dead code."
	case d.Discovery.Ambiguous:
		a.Outcome = "Ambiguous retained name; refine with --file and, if needed, --at LINE:COLUMN."
	default:
		a.Outcome = "Selected one retained symbol."
	}
	if d.Discovery.Matches != 1 || d.Discovery.Availability != "AVAILABLE" {
		// Ambiguity is never silently resolved, nor are candidates hidden behind an
		// internal-ID selection step. Enumerate every candidate for useful refinement.
		for d.Page != nil && d.Page.Next != "" {
			next, e := o.ReadContext(ctx, run, inv.Selection{Discovery: &inv.DiscoveryRequest{Name: q.Name, File: q.File, Position: q.Position, Page: inv.PageRequest{Size: q.Size, After: d.Page.Next}}})
			if e != nil {
				return e
			}
			a.Discovery.Discovery.Candidates = append(a.Discovery.Discovery.Candidates, next.Discovery.Candidates...)
			d = next
		}
		a.Discovery.Page = d.Page
		if err := writeRelationshipAnswer(out, q, a); err != nil {
			return err
		}
		return fmt.Errorf("%s", a.Outcome)
	}
	direction := "incoming"
	if q.Verb == "callees" {
		direction = "outgoing"
	}
	node := d.Discovery.Candidates[0].NodeID
	read := func(kind, after string) (inv.View, error) {
		return o.ReadContext(ctx, run, inv.Selection{Relations: &inv.RelationsRequest{NodeIDs: []string{node}, Direction: direction, Kind: kind, Page: inv.PageRequest{Size: q.Size, After: after}}})
	}
	g, err := read("graph", q.GraphAfter)
	if err != nil {
		return err
	}
	p, err := read("observations", q.ObservationsAfter)
	if err != nil {
		return err
	}
	a.Graph, a.Observations = &g, &p
	if g.Page.Next != "" || p.Page.Next != "" {
		next := q
		next.GraphAfter = relationshipContinuation(g.Page)
		next.ObservationsAfter = relationshipContinuation(p.Page)
		a.Next = relationshipQuestionCommand(next)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return writeRelationshipAnswer(out, q, a)
}

// Existing reader cursors admit the exact end offset. Keeping that bound cursor
// (rather than a magic "done" sentinel) revalidates state and selection even when
// only the other section has another page.
func relationshipContinuation(p *inv.PageInfo) string {
	if p.Next != "" {
		return p.Next
	}
	return "relationships/" + p.Revision + "/" + strconv.Itoa(p.Total)
}

func shellQuestionArg(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func relationshipQuestionCommand(q relationshipQuestion) string {
	args := []string{"lsp-trace", "inspect", q.Directory, q.Verb, q.Name}
	if q.File != "" {
		args = append(args, "--file", q.File)
	}
	if q.At != "" {
		args = append(args, "--at", q.At)
	}
	args = append(args, "--size", strconv.Itoa(q.Size), "--graph-after", q.GraphAfter, "--observations-after", q.ObservationsAfter)
	if q.JSON {
		args = append(args, "--json")
	}
	if q.Details {
		args = append(args, "--details")
	}
	if q.Raw {
		args = append(args, "--raw")
	}
	for i := range args {
		args[i] = shellQuestionArg(args[i])
	}
	return strings.Join(args, " ")
}
func relationshipLocation(uri string, r graph.Range) string {
	if u, e := url.Parse(uri); e == nil && u.Scheme == "file" && u.Host == "" {
		uri = u.Path
	}
	return fmt.Sprintf("%s:%d:%d", relationshipDisplay(uri), uint64(r.Start.Line)+1, uint64(r.Start.Character)+1)
}
func relationshipDisplay(s string) string {
	if strings.ContainsAny(s, "\"\\\n\r\t") || strings.IndexFunc(s, func(r rune) bool { return r < 32 || r == 127 || r >= 0x200b && r <= 0x206f }) >= 0 {
		return inventoryBrowseQuote(s)
	}
	return s
}
func relationshipLabel(s inv.RelationshipSymbol) string {
	return relationshipDisplay(s.Name) + " (" + relationshipLocation(s.URI, s.SelectionRange) + ")"
}
func writeRelationshipAnswer(out io.Writer, q relationshipQuestion, a relationshipAnswer) error {
	if q.JSON {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		return e.Encode(a)
	}
	var b bytes.Buffer
	title := "Callers"
	if q.Verb == "callees" {
		title = "Callees"
	}
	fmt.Fprintf(&b, "%s of %s\n", title, relationshipDisplay(q.Name))
	fmt.Fprintln(&b, a.Outcome)
	for _, s := range a.Discovery.Discovery.Candidates {
		fmt.Fprintf(&b, "  %s; source binding: %s\n", relationshipLabel(s), s.SourceBinding)
	}
	fmt.Fprintf(&b, "Recorded context: run %s; status %s; roots %s; positions %s (displayed one-based)\n", a.Discovery.Run, a.Discovery.Status, inventoryBrowseQuote(strings.Join(a.Discovery.Scope.Roots, ", ")), a.Discovery.Discovery.PositionEncoding)
	fmt.Fprintln(&b, a.Warning)
	if a.Graph != nil {
		for _, s := range a.Graph.Relations.Summary.Directions {
			fmt.Fprintf(&b, "Direction %s: %s; retained relations=%d, operation uses=%d, local uses=%d, executions=%d; nonempty=%d successful-empty=%d unavailable=%d partial=%d unknown=%d\n", s.Direction, s.State, s.RetainedRelations, s.OperationUses, s.LocalUses, s.UniqueExecutions, s.ObservedNonemptyUses, s.SuccessfulEmptyUses, s.UnavailableUses, s.PartialUses, s.UnknownUses)
			if s.OperationUses == 0 {
				fmt.Fprintln(&b, "No recorded provider query in this direction; zero rows are not successful-empty.")
			}
		}
		for i, v := range []*inv.View{a.Graph, a.Observations} {
			label := "Retained graph relations"
			if i == 1 {
				label = "Provider-reported observations (graph/source binding UNKNOWN; may overlap graph relations)"
			}
			fmt.Fprintf(&b, "\n%s: %d shown / %d retained matching rows; %s\n", label, len(v.Relations.Rows), v.Page.Total, v.Relations.Availability)
			if v.Relations.Reason != "" {
				fmt.Fprintln(&b, inventoryBrowseQuote(v.Relations.Reason))
			}
			for j, row := range v.Relations.Rows {
				if r := row.Graph; r != nil {
					fmt.Fprintf(&b, "  %d. %s -> %s; sites:", j+1, relationshipLabel(r.Caller), relationshipLabel(r.Callee))
					for _, site := range r.CallSites {
						fmt.Fprintf(&b, " %s", relationshipLocation(r.SiteURI, site))
					}
					if len(r.CallSites) == 0 {
						fmt.Fprint(&b, " none retained")
					}
					fmt.Fprintln(&b)
					if q.Details {
						fmt.Fprintf(&b, "     relation=%s occurrence=%d\n", r.RelationID, r.OccurrenceOrdinal)
					}
				}
				if r := row.Observation; r != nil {
					caller, callee := r.Query, r.Endpoint
					if r.Direction == "incoming" {
						caller, callee = r.Endpoint, r.Query
					}
					fmt.Fprintf(&b, "  %d. %s -> %s; sites:", j+1, relationshipLabel(caller), relationshipLabel(callee))
					for _, site := range r.Sites {
						fmt.Fprintf(&b, " %s", relationshipLocation(site.URI, site.Range))
					}
					if len(r.Sites) == 0 {
						fmt.Fprint(&b, " none reported")
					}
					fmt.Fprintln(&b)
					if q.Details {
						fmt.Fprintf(&b, "     execution=%s entry=%d consumers=%d\n", r.ExecutionID, r.EntryOrdinal, len(r.Consumers))
					}
					if q.Raw {
						fmt.Fprintf(&b, "     raw: %s\n", r.RawEntry)
					}
				}
			}
		}
	}
	if q.Details {
		// Detail is lossless identity/provenance, while raw entry payloads remain a
		// separate opt-in. JSON always carries both without this presentation filter.
		fmt.Fprintln(&b, "\nDetails (retained identities and dependencies):")
		detail := a
		if a.Observations != nil {
			v := *a.Observations
			r := *v.Relations
			r.Rows = append([]inv.RelationshipRow(nil), r.Rows...)
			for i := range r.Rows {
				if r.Rows[i].Observation != nil {
					obs := *r.Rows[i].Observation
					if !q.Raw {
						obs.RawEntry = nil
					}
					r.Rows[i].Observation = &obs
				}
			}
			v.Relations = &r
			detail.Observations = &v
		}
		enc := json.NewEncoder(&b)
		enc.SetIndent("", "  ")
		if err := enc.Encode(detail); err != nil {
			return err
		}
	}
	if a.Next != "" {
		fmt.Fprintf(&b, "\nNext (both sections):\n%s\n", a.Next)
	}
	_, err := out.Write(b.Bytes())
	return err
}
