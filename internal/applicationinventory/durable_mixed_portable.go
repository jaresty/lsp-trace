//go:build darwin || linux

package applicationinventory

import (
	"encoding/json"
	"lsp-trace/internal/scopejob"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Bounded private explanation. V3 permits attributed caller quotes and narrow
// source excerpts. Never include full transcripts, prompts, configs,
// environment, provider returns, host identifiers or local absolute locations.
// Caller prose remains private caller evidence, not independently verified truth.
type portableExplanation struct {
	ProposalRole, ReviewRole, FileSemantics string `json:",omitempty"`
	Items                                   map[string]portableItem
	ProposedGroups                          []portableGroup
	ProposalReason, ReviewReason            string
	AffectedProposalGroups                  []string
	AuditNote                               string
}
type portableGroup struct {
	ID, Name, Description string
	Members               []string
}
type portableItem struct {
	File        string
	Judgment    portableJudgment
	Observation portableObservation
}
type portableJudgment struct {
	Role, Behavior, Boundary, ConsumerStatus string
	Limitations                              []string
}
type portablePoint struct{ Line, Character int }
type portableObservation struct {
	Language, Status, Excerpt                string `json:",omitempty"`
	Start, End, SelectionStart, SelectionEnd portablePoint
	PositionEncoding, Basis                  string
	Identifier, SoleCallSpelling             string `json:",omitempty"`
}

// Report the exact spelling only for a complete simple declaration. Neither
// this lexical observation nor its absence asserts a resolved runtime edge.
var soleCall = regexp.MustCompile(`^\s*(?:func|function)\s+([A-Za-z_][A-Za-z_0-9]{0,127})\s*\(\s*\)\s*\{\s*([A-Za-z_][A-Za-z_0-9]{0,127})\s*\(\s*\)\s*;?\s*\}\s*$`)
var pathText = regexp.MustCompile(`(^|[^[:alnum:]_.-])(/|[A-Za-z]:[\\/])`)

func portableText(s string) bool {
	return len(s) <= 4096 && !pathText.MatchString(s) && !strings.ContainsAny(s, "\\") && !strings.Contains(strings.ToLower(s), "file:") && strings.IndexFunc(s, unicode.IsControl) < 0
}

// portableNarrativeText preserves ordinary prose whitespace without relaxing
// identifier/path restrictions or admitting terminal and other control codes.
func portableNarrativeText(s string) bool {
	return len(s) <= 4096 && !pathText.MatchString(s) && !strings.ContainsAny(s, "\\") && !strings.Contains(strings.ToLower(s), "file:") && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}) < 0
}

func makePortableItem(workspace string, input, receipt []byte) (portableItem, error) {
	return projectPortableItem(workspace, input, receipt, nil)
}
func projectPortableItem(workspace string, input, receipt []byte, policy *scopejob.SelectionPolicy) (portableItem, error) {
	var out portableItem
	var in struct {
		Unit struct {
			URI, Workspace, Body, PositionEncoding string
			DisplayRange, SelectionRange           struct{ Start, End portablePoint }
		}
	}
	var j struct {
		Judgment struct {
			Role        string                  `json:"target_role"`
			Behavior    struct{ Value string }  `json:"provided_behavior"`
			Boundary    string                  `json:"boundary_contribution"`
			Consumer    struct{ Status string } `json:"consumer_need"`
			Limitations []string
		}
	}
	if json.Unmarshal(input, &in) != nil || json.Unmarshal(receipt, &j) != nil || !filepath.IsAbs(workspace) || in.Unit.Workspace != workspace {
		return out, ErrDurableInventory
	}
	u, e := url.Parse(in.Unit.URI)
	if e != nil || u.Scheme != "file" || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || !filepath.IsAbs(u.Path) || filepath.Clean(u.Path) != u.Path {
		return out, ErrDurableInventory
	}
	file, e := filepath.Rel(workspace, u.Path)
	if e != nil || !filepath.IsLocal(file) || file == "." || (policy == nil && !portableText(file)) || strings.Contains(file, `\`) || strings.IndexFunc(file, unicode.IsControl) >= 0 {
		return out, ErrDurableInventory
	}
	out.File = filepath.ToSlash(file)
	v := j.Judgment
	out.Judgment = portableJudgment{v.Role, v.Behavior.Value, v.Boundary, v.Consumer.Status, v.Limitations}
	if len(v.Limitations) > 8 || v.Consumer.Status != "UNRESOLVED" || v.Role == "" || v.Behavior.Value == "" || v.Boundary == "" {
		return out, ErrDurableInventory
	}
	for _, s := range append([]string{v.Role, v.Behavior.Value, v.Boundary}, v.Limitations...) {
		if policy == nil && !portableNarrativeText(s) || len(s) > 4096 {
			return out, ErrDurableInventory
		}
	}
	out.Observation.Start = in.Unit.DisplayRange.Start
	out.Observation.End = in.Unit.DisplayRange.End
	out.Observation.SelectionStart, out.Observation.SelectionEnd = in.Unit.SelectionRange.Start, in.Unit.SelectionRange.End
	switch in.Unit.PositionEncoding {
	case "utf-8", "utf-16", "utf-32":
		out.Observation.PositionEncoding = in.Unit.PositionEncoding
	default:
		return out, ErrDurableInventory
	}
	out.Observation.Basis = "Provider-reported document symbol; zero-based display and selection ranges. No source excerpt retained; behavior is the caller's interpretation, not a verified call edge."
	if policy != nil {
		lang, e := policy.Resolve(file)
		if e != nil {
			return out, e
		}
		attributeForm(&out.Observation, lang, in.Unit.Body)
		return out, nil
	}
	if match := soleCall.FindStringSubmatch(in.Unit.Body); match != nil {
		out.Observation.Identifier = match[1]
		out.Observation.SoleCallSpelling = match[2]
		out.Observation.Basis = "Provider-reported document symbol; zero-based ranges. In the captured declaration the sole statement spells this zero-argument call. No runtime target or consumer is established."
	}
	return out, nil
}
func (inv *LocalInventory) finishExplanation(raw []byte, review mixedProposal, members map[string]localMember) error {
	var original mixedProposal
	if strictInventory(raw, &original) != nil || original.RunID != review.RunID || original.Items != review.Items || original.Judgments != review.Judgments {
		return ErrDurableInventory
	}
	x := inv.Explanation
	x.ProposalReason = original.Decision.Reason
	x.ReviewReason = review.Decision.Reason
	x.AffectedProposalGroups = review.Decision.Affected
	x.ProposedGroups = []portableGroup{}
	admit := portableText
	if inv.Schema == "lsp-trace.ordinary-local-inventory.v3" {
		x.ProposalRole = original.Decision.Actor
		x.ReviewRole = review.Decision.Actor
		admit = func(s string) bool { return len(s) <= 4096 }
	}
	if !admit(x.ProposalReason) || !admit(x.ReviewReason) {
		return ErrDurableInventory
	}
	for _, g := range inv.Groups {
		if !admit(g.ID) || !admit(g.Name) || !admit(g.Description) {
			return ErrDurableInventory
		}
	}
	for _, g := range original.Decision.Groups {
		if !admit(g.ID) || !admit(g.Label) || !admit(g.Reason) {
			return ErrDurableInventory
		}
		pg := portableGroup{ID: g.ID, Name: g.Label, Description: g.Reason}
		for _, id := range g.Members {
			m, ok := members[id]
			if !ok {
				return ErrDurableInventory
			}
			pg.Members = append(pg.Members, m.Anchor)
		}
		x.ProposedGroups = append(x.ProposedGroups, pg)
	}
	return nil
}
