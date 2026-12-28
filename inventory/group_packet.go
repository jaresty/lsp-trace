package inventory

import (
	"encoding/json"
	"fmt"
	dr "lsp-trace/internal/describerequest"
	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/readablejson"
	sg "lsp-trace/internal/structuralgrouping"
	"strings"
)

const groupSharedReadingScope = "SharedReading selects only the first actual-community metadata page; follow Page.Next. It is not full shared acquisition or partition evidence. Use StructureRead Kind detail or evidence and read all of their parts explicitly; Packet.SourceReading selects acquisition evidence."

func groupFormatID() string {
	return digest([]byte(groupReferenceVersion + "\x00" + readablejson.Format + "\x00" + readablejson.ReadingFormat + "\x00" + readablejson.Grammar + "\x00" + dr.VariantEPromptPrefix + dr.GroupFolderInstructions + referenceQualification + groupSharedReadingScope))
}

func (r *referenceReader) groupSelector(ref EvidenceRef) (ReferenceTask, error) {
	for _, t := range r.ref.Tasks {
		if t.Ref == ref && t.Community != "" {
			return t, nil
		}
	}
	return ReferenceTask{}, ErrInvalid
}

// Every available community member is a mandatory evidence dependency, including
// non-root contributors. Explicit additional context is rechecked too. Missing
// bindings remain visible dispositions, never invented bodies or absent relations.
func (r *referenceReader) validateGroupSources(ref EvidenceRef, extra []string) error {
	t, err := r.groupSelector(ref)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, id := range extra {
		if seen[id] {
			return ErrInvalid
		}
		seen[id] = true
		if _, err = r.member(id); err != nil {
			return err
		}
	}
	for _, id := range t.Members {
		seen[id] = true
	}
	required := map[string]bool{}
	for _, id := range t.Roots {
		required[id] = true
	}
	for id := range seen {
		m, err := r.member(id)
		if err != nil {
			return err
		}
		if m.Source == nil {
			if required[id] {
				return ErrInvalid
			}
			continue
		}
		if _, err = r.body(m); err != nil {
			return err
		}
	}
	return nil
}

// Scoped context retains cross-community links and unavailable facets. Shared
// run accounting and the complete raw acquisition remain separate selections.
type groupPacketContext struct {
	Qualification    string
	Dispositions     []sg.MixedGroupingDisposition
	Occurrences      []sg.MixedOccurrence
	Facets           []sg.MixedFacet
	SourceExclusions []sg.SourceExclusion
	Executions       []sg.ExecutionWitness
	Endpoints        []sg.MixedGroupingNode
}

func (r *referenceReader) groupContext(t ReferenceTask) (*groupPacketContext, error) {
	d := r.document
	if d == nil {
		// Fresh controlled preparation/offline byte qualification has no admitted
		// reader. Normal Read/Submit receives the same-operation immutable document.
		d = &sg.Document{}
		if err := json.Unmarshal(r.partition.Structure, d); err != nil {
			return nil, err
		}
	}
	nodes := map[string]bool{}
	executions := map[string]bool{}
	for _, id := range t.Members {
		nodes[id] = true
	}
	for _, n := range d.Input.Nodes {
		if nodes[n.ID] {
			for _, w := range n.Witnesses {
				executions[w.ExecutionID] = true
			}
		}
	}
	for _, root := range d.Input.Occurrences.Roots {
		for _, target := range t.Targets {
			if root.Root.TargetID == target {
				for _, id := range root.ExecutionIDs {
					executions[id] = true
				}
			}
		}
	}
	out := &groupPacketContext{Qualification: referenceQualification}
	contextNodes := map[string]bool{}
	for id := range nodes {
		contextNodes[id] = true
	}
	for _, v := range d.Input.Dispositions {
		if nodes[v.From] || nodes[v.To] || executions[v.Key.ExecutionID] {
			out.Dispositions = append(out.Dispositions, v)
			executions[v.Key.ExecutionID] = true
			contextNodes[v.From] = true
			contextNodes[v.To] = true
		}
	}
	for _, v := range d.Input.Occurrences.Occurrences {
		if executions[v.Key.ExecutionID] {
			out.Occurrences = append(out.Occurrences, v)
		}
	}
	for _, v := range d.Input.Occurrences.Facets {
		if executions[v.ExecutionID] {
			out.Facets = append(out.Facets, v)
		}
	}
	for _, v := range d.Input.SourceExclusions {
		if executions[v.ExecutionID] {
			out.SourceExclusions = append(out.SourceExclusions, v)
		}
	}
	for _, v := range d.Input.Executions {
		if executions[v.ID] {
			out.Executions = append(out.Executions, v)
		}
	}
	for _, v := range d.Input.Nodes {
		if contextNodes[v.ID] {
			out.Endpoints = append(out.Endpoints, v)
		}
	}
	return out, nil
}

func (r *referenceReader) sections(e Evidence, q PacketRequest) (Evidence, string, []string, []reading.Section, error) {
	// Original Evidence/internal callers retain their archival additive behavior.
	// Only packetView interprets public explicit Packet selectors.
	return r.sectionsForDelivery(e, q, false)
}

// assembleSelectedSections plans the stable union before resolving any body.
// Delivery deduplication never canonicalizes the caller's cursor-bound arrays.
func assembleSelectedSections(members []string, extra []reading.Selection, resolve reading.Resolve) ([]reading.Section, error) {
	var plan []reading.Selection
	seen := map[reading.Selection]bool{}
	add := func(s reading.Selection) {
		if !seen[s] {
			seen[s] = true
			plan = append(plan, s)
		}
	}
	for _, id := range members {
		add(reading.Selection{Section: "member", MemberID: id})
	}
	for _, s := range extra {
		add(s)
	}
	var out []reading.Section
	for _, s := range plan {
		v, err := resolve(s)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Explicitness is captured before orientation expands candidate context.
func (r *referenceReader) sectionsForDelivery(e Evidence, q PacketRequest, explicit bool) (Evidence, string, []string, []reading.Section, error) {
	t, err := r.groupSelector(e.Ref)
	if err != nil {
		return e, "", nil, nil, err
	}
	ids := append([]string(nil), t.Members...)
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	for _, id := range q.Members {
		if _, err = r.member(id); err != nil {
			return e, "", nil, nil, err
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	for _, sel := range q.Sections {
		switch sel.Section {
		case "member", "member-info":
			if _, err = r.member(sel.MemberID); err != nil {
				return e, "", nil, nil, err
			}
		case "root", "manifest", "dependencies":
			if sel.MemberID != "-" {
				return e, "", nil, nil, ErrInvalid
			}
		default:
			return e, "", nil, nil, ErrInvalid
		}
	}
	members := []ReferenceMember{}
	roots := []ReferenceMember{}
	for _, id := range ids {
		m, _ := r.member(id)
		members = append(members, m)
	}
	for _, id := range t.Roots {
		m, err := r.member(id)
		if err != nil {
			return e, "", nil, nil, err
		}
		roots = append(roots, m)
	}
	manifest := struct {
		Version, Format, Qualification, Partition string
		Selector                                  ReferenceTask
		Roots, Members                            []ReferenceMember
		SharedReading                             Selection
		SharedReadingScope                        string
	}{groupReferenceVersion, r.ref.Format, referenceQualification, digest(r.partition.Structure), t, roots, members, Selection{Structure: true}, groupSharedReadingScope}
	var context *groupPacketContext
	needContext := !explicit
	for _, sel := range q.Sections {
		needContext = needContext || sel.Section == "dependencies"
	}
	if needContext {
		context, err = r.groupContext(t)
		if err != nil {
			return e, "", nil, nil, err
		}
	}
	assemble := reading.Assemble
	if explicit {
		// Plan before any body resolution; preserve native membership separately.
		// Metadata is explicit too; no automatic unrelated sections.
		// Repeated Members remain invalid at public validation, as in default mode.
		assemble = func(_ []string, extra []reading.Selection, resolve reading.Resolve) ([]reading.Section, error) {
			return assembleSelectedSections(q.Members, extra, resolve)
		}
	}
	sections, err := assemble(ids, q.Sections, func(sel reading.Selection) (reading.Section, error) {
		section := reading.Section{Section: sel.Section, MemberID: sel.MemberID, Status: "COMPLETE", ContentPath: "retained community/" + sel.Section}
		switch sel.Section {
		case "root":
			section.Content, _ = json.Marshal(roots) // plural root bindings; bodies follow as member sections
		case "manifest":
			section.Content, _ = json.Marshal(manifest)
		case "dependencies":
			section.Content, _ = json.Marshal(context)
		case "member-info":
			m, _ := r.member(sel.MemberID)
			section.Content, _ = json.Marshal(m)
		case "member":
			m, _ := r.member(sel.MemberID)
			section.ContentPath = memberSourceLocator(m)
			body, err := r.body(m)
			if err != nil {
				return section, err
			}
			section.Content = []byte(body)
			if m.Source == nil {
				section.Status = "UNAVAILABLE"
			} else if body == "" {
				section.Status = "EMPTY"
			}
		default:
			return section, ErrInvalid
		}
		if sel.Section != "member" {
			compact, err := readablejson.Build(r.ctx, section.Content)
			if err != nil {
				return section, err
			}
			section.Content, section.Records, err = readablejson.Reading(r.ctx, compact)
			if err != nil {
				return section, err
			}
			section.ContentPath += " (" + readablejson.Format + "; " + readablejson.ReadingFormat + "; exact reconstruction)"
		}
		return section, nil
	})
	if err != nil {
		return e, "", nil, nil, err
	}
	if !explicit {
		// Presentation only: retain every assembled section verbatim, but put exact
		// bodies before the detailed reversible metadata. No new source queries.
		var overview strings.Builder
		fmt.Fprintf(&overview, "Community %s: %d roots, %d community members, %d delivered members. Names and membership are provider-reported structural context, not feature identity.\n", t.Community, len(t.Roots), len(t.Members), len(members))
		fmt.Fprintln(&overview, "Reading guide: root-first member bodies below (root membership does not establish project ownership); selectively inspect claim-critical context. Follow Page.Next with the same task/member/section selections to reach remaining bodies, relationships, then full root, manifest, dependencies and member-info sections. AdditionalReading selects original evidence; SourceReading selects paginated acquisition evidence. Metadata is not required reading unless a claim depends on it.")
		names := map[string]string{}
		for _, n := range context.Endpoints {
			names[n.ID] = n.Node.Name
		}
		for _, m := range members {
			fmt.Fprintf(&overview, "%s name=%q %s status=%s rangeSource=%q gap=%q\n", m.ID, names[m.ID], memberSourceLocator(m), m.Status, m.RangeSource, m.Gap)
		}
		ordered := []reading.Section{{Section: "overview", Status: "COMPLETE", ContentPath: "community reading guide", Content: []byte(overview.String())}}
		rootIDs := map[string]bool{}
		for _, id := range t.Roots {
			rootIDs[id] = true
		}
		// Stable partition: duplicates and explicit selection order within each
		// class remain intact; membership and every selected byte are unchanged.
		for _, root := range []bool{true, false} {
			for _, section := range sections {
				if section.Section == "member" && rootIDs[section.MemberID] == root {
					ordered = append(ordered, section)
				}
			}
		}
		var relations strings.Builder
		fmt.Fprintf(&relations, "Provider-reported scoped relationships: %d dispositions, %d facets. Observations are not runtime use, semantic identity or proof of absence. Full observations, occurrence multiplicity, facets and exclusions remain in dependencies below.\n", len(context.Dispositions), len(context.Facets))
		for i, d := range context.Dispositions {
			if i == 12 {
				fmt.Fprintln(&relations, "Preview ends after 12 dispositions; follow Page.Next to full dependencies.")
				break
			}
			fmt.Fprintf(&relations, "%s %s -> %s disposition=%s method=%s\n", d.Kind, d.From, d.To, d.Disposition, d.Key.Method)
		}
		ordered = append(ordered, reading.Section{Section: "relationships", Status: "COMPLETE", ContentPath: "qualified relationship preview; full dependencies follow", Content: []byte(relations.String())})
		for _, section := range sections {
			if section.Section != "member" {
				ordered = append(ordered, section)
			}
		}
		sections = ordered
	}
	// Bind every selected byte without embedding a second base64 copy of delivery.
	// These descriptors are not reading; selected delivery is not comprehension.
	type sectionIdentity struct {
		Section, MemberID, Status, SHA256 string
		Bytes                             int
	}
	delivery := make([]sectionIdentity, 0, len(sections))
	for _, section := range sections {
		delivery = append(delivery, sectionIdentity{section.Section, section.MemberID, section.Status, digest(section.Content), len(section.Content)})
	}
	raw, _ := json.Marshal(struct {
		Task     Task
		Members  []string
		Sections []PacketSelection
		Delivery []sectionIdentity
		Reading  string
	}{q.Task, q.Members, q.Sections, delivery, "Read every selected packet section; these identities are not evidence delivery. " + readablejson.Grammar})
	request, err := dr.FormatGroupFolderRequestUnbounded(string(e.Ref), digest(r.partition.Structure), raw)
	if err != nil {
		return e, "", nil, nil, err
	}
	e.Request = request
	e.Trace, _ = json.Marshal(manifest)
	e.Sources = members
	return e, "", ids, sections, nil
}

func memberSourceLocator(m ReferenceMember) string {
	return fmt.Sprintf("%s [%d:%d-%d:%d; zero-based %s]", m.URI, m.Range.Start.Line, m.Range.Start.Character, m.Range.End.Line, m.Range.End.Character, m.PositionEncoding)
}
