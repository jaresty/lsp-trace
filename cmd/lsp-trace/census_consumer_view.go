//go:build darwin || linux

package main

import (
	"encoding/json"
	"strconv"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	census "lsp-trace/internal/censusacquisition"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

// The ID-bound consumer-view route remains a separate legacy workflow; the
// published-file inventory attachment bridge has been removed.
const censusConsumerInstructions = "Read context, root and dependencies; follow every native NextOperation until Next=Total. Read target member bodies AND member-info critical to each claim, using exact NodeID, never names. Disclose unread helpers and all unshown evidence; selected dependencies are not all dependencies. Send Binding itself on stdin and close stdin; execute argv as arguments, not shell interpolation. Raw legacy inspection remains separately governed by its old instructions and is not a prerequisite for narrow consumer interpretation. No full-manifest human-reading obligation is imposed by this consumer contract. Native reads spend accounting, including failed and repeated reads; they do not renew a semantic lease. Authority=0; Accepted=false; Completeness=UNKNOWN; Absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED. Feature identity and consumer purpose remain unresolved. No runtime, authenticity, completeness or acceptance upgrade. No answer or submission is authorized. Task observation is not a reservation; stop on a changed task."

func censusConsumerArgv(binding ai.RecordBinding, task, section, member, offset, format, store string) []string {
	return []string{"lsp-trace", "census", "durable", "consumer-view", binding.RunID, task, section, member, offset, format, "--store", store}
}

func censusConsumerEvidence(raw []byte) bool {
	var h struct{ Schema string }
	return json.Unmarshal(raw, &h) == nil && h.Schema == sc.RetainedWorkspaceEvidenceVersionV4
}
func censusConsumerSelection(section, member string) error {
	switch section {
	case "context", "root", "dependencies":
		if member == "-" {
			return nil
		}
	case "member", "member-info":
		if member != "" && member != "-" {
			return nil
		}
	}
	return ai.ErrDurableInventory
}

type censusConsumerDependencyRow struct {
	Relation               census.MixedGroupingDisposition
	Target                 censusDependencyTarget
	Facets                 []census.MixedFacet
	MissingFacetExecutions []string
}

func censusConsumerContent(m sc.RetainedWorkspaceRootManifestV3, s sc.RetainedWorkspaceSharedContextV3, binding ai.RecordBinding, task, store, section, member, format string) (content, path, status, id string, err error) {
	if section == "context" {
		manifest, e := censusViewWithoutBody(m, "RootUnit")
		if e != nil {
			err = e
			return
		}
		root, _, st, node, e := censusViewContent(m, s, "member-info", m.Root.NodeID)
		if e != nil {
			err = e
			return
		}
		value := struct {
			Manifest, RootMember json.RawMessage
			Omissions            string
		}{json.RawMessage(manifest), json.RawMessage(root), "RootUnit.Body and RootMember.Unit.Body are omitted, not empty: read root. Other members, partition, relations and facets are not read by this context view; dependencies selects only directed root CALLS with associated facets. Read claim-critical target member and member-info and disclose unread helpers. All manifest fields including root projection execution IDs and occurrences are retained. Actual Evidence.Schema is retained-workspace-describe.v4 by admission, not inferred from manifest Version. Request, Host, Interpreter, Limits and duplicate Unit transport fields (including its manifest-derived ID) remain raw legacy inspection only. Shared-context Version and the global Members/Relations/Facets/Partition collections are not fully displayed by this context projection; manifest/shared identity joins are validated internally. Native validation is not human reading. Feature identity and consumer purpose remain unresolved."}
		content, err = censusViewJSON(value)
		return content, "Evidence.Trace without RootUnit.Body; complete root member without Unit.Body", st, node, err
	}
	if section != "dependencies" {
		return censusViewContent(m, s, section, member)
	}
	base, p, st, node, e := censusViewDependencies(m, s, binding, task, store, format)
	if e != nil {
		err = e
		return
	}
	var original censusDependenciesContent
	if e = json.Unmarshal([]byte(base), &original); e != nil {
		err = e
		return
	}
	result := struct {
		RootNodeID, Coverage, Instructions string
		FacetsNull                         bool
		FacetsCount                        int
		Relations                          []censusConsumerDependencyRow
	}{RootNodeID: node, Coverage: censusDependenciesCoverage, Instructions: censusConsumerInstructions, FacetsNull: s.Facets == nil, FacetsCount: len(s.Facets)}
	if original.Relations != nil {
		result.Relations = make([]censusConsumerDependencyRow, 0, len(original.Relations))
	}
	for _, r := range original.Relations {
		if r.Target.Operations != nil {
			operations := map[string][]string{}
			for name, argv := range r.Target.Operations {
				copyArgv := append([]string(nil), argv...)
				copyArgv[3] = "consumer-view"
				operations["consumer_"+name] = copyArgv
			}
			r.Target.Operations = operations
		}
		row := censusConsumerDependencyRow{Relation: r.Relation, Target: r.Target, MissingFacetExecutions: []string{}}
		if s.Facets != nil {
			row.Facets = []census.MixedFacet{}
		}
		executions := append([]string{r.Relation.Key.ExecutionID}, r.Relation.BindingExecutions...)
		wanted := map[string]bool{}
		for _, execution := range executions {
			if execution != "" {
				wanted[execution] = true
			}
		}
		found := map[string]bool{}
		for _, facet := range s.Facets {
			if wanted[facet.ExecutionID] {
				row.Facets = append(row.Facets, facet)
				found[facet.ExecutionID] = true
			}
		}
		seen := map[string]bool{}
		for _, execution := range executions {
			if execution != "" && !found[execution] && !seen[execution] {
				row.MissingFacetExecutions = append(row.MissingFacetExecutions, execution)
				seen[execution] = true
			}
		}
		result.Relations = append(result.Relations, row)
	}
	content, err = censusViewJSON(result)
	return content, p, st, node, err
}

// Separate wire type: no Assignment, authoring schema or verdict is serialized.
type censusConsumerPage struct {
	Version                                                     string
	Binding                                                     ai.RecordBinding
	TaskID                                                      string
	Index, Original                                             publication.StoredObject
	Section, MemberID, MemberStatus, ContentPath, ContentSHA256 string
	Store, Format                                               string
	Offset, Next, Total, MaxResponseBytes                       int
	BackingReadCalls, BackingDecodedBytes                       int
	Accounting, Coverage                                        string
	Authority                                                   int
	Accepted                                                    bool
	Completeness, Absence, SourceCeiling, Feature, Consumer     string
	NextOperation                                               []string `json:",omitempty"`
	Content                                                     string
}

func censusBoundConsumerView(d censusRecordViewDocument, offset int, store string) ([]byte, error) {
	if d.Format != "text" && d.Format != "json" || offset < 0 || offset > len(d.Content) || !utf8.ValidString(d.Content) || offset < len(d.Content) && !utf8.RuneStart(d.Content[offset]) {
		return nil, ai.ErrDurableInventory
	}
	v := d.Page
	p := censusConsumerPage{Version: "lsp-trace.census-consumer-view.v1", Binding: v.Binding, TaskID: v.TaskID, Index: v.Index, Original: v.Original, Section: v.Section, MemberID: v.MemberID, MemberStatus: v.MemberStatus, ContentPath: v.ContentPath, ContentSHA256: v.ContentSHA256, Store: store, Format: d.Format, Offset: offset, Total: len(d.Content), MaxResponseBytes: censusRecordViewBytes, BackingReadCalls: v.BackingReadCalls, BackingDecodedBytes: v.BackingDecodedBytes, Accounting: v.Accounting, Coverage: v.Coverage, Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Feature: "UNRESOLVED", Consumer: "UNRESOLVED"}
	encode := func(end int) ([]byte, error) {
		p.Content = d.Content[offset:end]
		p.Next = end
		p.NextOperation = nil
		if end < len(d.Content) {
			member := p.MemberID
			if p.Section == "context" || p.Section == "root" || p.Section == "dependencies" {
				member = "-"
			}
			p.NextOperation = censusConsumerArgv(p.Binding, p.TaskID, p.Section, member, strconv.Itoa(end), d.Format, store)
		}
		if d.Format == "json" {
			raw, e := json.MarshalIndent(p, "", "  ")
			return append(raw, '\n'), e
		}
		content := p.Content
		p.Content = ""
		raw, e := json.MarshalIndent(p, "", "  ")
		if e != nil {
			return nil, e
		}
		return []byte(censusDisplaySafe(string(raw) + "\n--- Content (display-escaped; offsets/digest refer to original UTF-8) ---\n" + content + "\n")), nil
	}
	maxEnd := offset + min(len(d.Content)-offset, censusRecordViewBytes)
	if maxEnd == len(d.Content) {
		raw, e := encode(maxEnd)
		if e != nil {
			return nil, e
		}
		if len(raw) <= censusRecordViewBytes {
			return raw, nil
		}
	}
	ends := []int{offset}
	for pos := offset; pos < maxEnd; {
		_, n := utf8.DecodeRuneInString(d.Content[pos:])
		if pos+n > maxEnd {
			break
		}
		pos += n
		ends = append(ends, pos)
	}
	lo, hi := 0, len(ends)-1
	var best []byte
	for lo <= hi {
		mid := (lo + hi) / 2
		raw, e := encode(ends[mid])
		if e != nil {
			return nil, e
		}
		if len(raw) <= censusRecordViewBytes {
			best = raw
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	if hi <= 0 || best == nil {
		return nil, ai.ErrDurableInventory
	}
	return best, nil
}
