package inventory

import (
	"encoding/json"
	"fmt"
	"reflect"

	dr "lsp-trace/internal/describerequest"
	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/strictjson"
)

// PacketRequest selects a current task, never an inferred feature or file group.
// The native request supplies the root and complete ordered context membership.
// Page sizes navigate parts, not permission to omit evidence. Additional original
// evidence is always reachable through Selection.Evidence and Selection.Coverage.
type PacketRequest struct {
	Task Task
	Page PageRequest
	// Claim-critical context selection. Provider-record/mixed-folder packets keep
	// complete delivery when both selectors are nil; an explicit selector limits
	// context delivery. Reference/retained adapters default to no context members.
	// Complete original membership stays in Packet.Members, not new tasks.
	Members  []string
	Sections []PacketSelection
}
type PacketSelection = reading.Selection

type PacketCandidate struct {
	ID               string
	Revision         Revision
	Author, SHA256   string
	Bytes            int
	ReferenceMembers []string `json:",omitempty"`
}
type PacketPart struct {
	Section, MemberID, ContentPath, Status string
	SHA256                                 string // digest of the complete section, not this part
	Offset, Total                          int    // UTF-8 bytes in that section
	Content                                []byte // exact bytes; concatenate with no separators
}
type Packet struct {
	Task                   Task
	Evidence               EvidenceRef
	RequestID, InputSHA256 string
	Root                   string
	Members                []string         // original native selected member order; not accepted features
	Candidate              *PacketCandidate `json:",omitempty"`
	Coverage               string
	Delivery               string // common API transport; original native instructions remain separate
	AdditionalReading      Selection
	SourceReading          *Selection `json:",omitempty"` // Exact result-payload/source record for source-acquired runs.
	// Author-only explicit link to the latest rejected attempt and its feedback.
	// Never populated for reviewer packets; no rejection bytes are auto-delivered.
	RejectionReading *Selection `json:",omitempty"`
	Parts            []PacketPart
}

const packetCoverage = "Only delivered parts have been shown; undelivered parts and unselected evidence remain unread. The original trace and request transport metadata are not automatically delivered; AdditionalReading retrieves those exact originals, including additional acquisition gaps. Read every selected root, context and claim-critical member body/metadata completely before judging; request additional original evidence through Read. Integrity is not reading, comprehension or semantic sufficiency. Native membership is structural context, not feature identity. Source is ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Empty content is not unavailable source or evidence of absence."
const packetReviewInstructions = "Independently assess only the exact current candidate against the corresponding original selected evidence. Use a separate execution from the author; do not inherit the author's report, private reasoning or prior review conclusions. Read the complete candidate and claim-critical evidence, disclose actual coverage and unread limits, and reject or stop on unsupported claims or missing critical evidence. Do not repair the candidate or force approval. Return a Decision bound to the exact Candidate.ID with Approve and a nonempty source-qualified Reason; the trusted host supplies Actor and submits using this exact Task and Revision. A controlled protocol check is not semantic acceptance."

// mixedSections adapts only the existing native MIXED_FOLDER logical assignment.
// It does not map files into tasks, select communities, resolve source URIs, or
// silently reinterpret V3/V4 retained-reference requests as mixed-folder input.
func mixedSections(e Evidence, q PacketRequest) (string, []string, []reading.Section, error) {
	raw, err := dr.MixedFolderPacket(e.Request)
	if err != nil {
		return "", nil, nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	var object map[string]json.RawMessage
	if strictjson.RejectDuplicates(raw) != nil || json.Unmarshal(raw, &object) != nil {
		return "", nil, nil, ErrInvalid
	}
	var root string
	var members []json.RawMessage
	if json.Unmarshal(object["Root"], &root) != nil || root == "" || json.Unmarshal(object["Members"], &members) != nil || members == nil {
		return "", nil, nil, ErrInvalid
	}
	var target string
	var trace struct{ Target, Node string }
	if json.Unmarshal(object["Target"], &target) != nil || target == "" || json.Unmarshal(e.Trace, &trace) != nil || trace.Target != target || trace.Node != root {
		return "", nil, nil, ErrInvalid
	}
	ids := make([]string, 0, len(members))
	byID := map[string]map[string]json.RawMessage{}
	for _, rawMember := range members {
		var m map[string]json.RawMessage
		var id string
		if json.Unmarshal(rawMember, &m) != nil || json.Unmarshal(m["ID"], &id) != nil || id == "" || id == "-" || byID[id] != nil {
			return "", nil, nil, ErrInvalid
		}
		byID[id] = m
		ids = append(ids, id)
	}
	var rootBody string
	if byID[root] == nil || json.Unmarshal(byID[root]["Body"], &rootBody) != nil || rootBody != e.Unit.Body {
		return "", nil, nil, ErrInvalid
	}
	// Preserve every other original packet field. Members remain fully reachable
	// as paired body/info sections, rather than silently replaced by empty bodies.
	delete(object, "Members")
	marshal := func(v any) ([]byte, error) { return json.MarshalIndent(v, "", "  ") }
	selected := ids
	if q.Members != nil || q.Sections != nil {
		selected = append([]string{}, q.Members...)
	}
	sections, err := reading.Assemble(selected, q.Sections, func(sel reading.Selection) (reading.Section, error) {
		if sel.Section != "member" && sel.Section != "member-info" && sel.MemberID != "-" {
			return reading.Section{}, ErrInvalid
		}
		s := reading.Section{Section: sel.Section, MemberID: sel.MemberID, Status: "COMPLETE"}
		if sel.MemberID == "-" {
			s.MemberID = root
		}
		switch sel.Section {
		case "root":
			s.Content = []byte(e.Unit.Body)
			s.ContentPath = "Evidence.Unit.Body"
		case "manifest":
			s.Content, err = marshal(object)
			s.ContentPath = "Request native packet (Members separately readable, in original order)"
		case "dependencies":
			// These are the original directional observations, not a new dependency
			// inference. Null, empty arrays, status and frontier fields are preserved.
			deps := map[string]json.RawMessage{}
			for _, key := range []string{"Outgoing", "Incoming", "OutgoingStatus", "IncomingStatus", "OutgoingFrontier", "IncomingFrontier", "Contributions", "Predecessors"} {
				if v, ok := object[key]; ok {
					deps[key] = v
				}
			}
			s.Content, err = marshal(deps)
			s.ContentPath = "Request native packet directional observations (no inferred edges or absence)"
		case "member", "member-info":
			m := byID[sel.MemberID]
			if m == nil {
				return s, ErrInvalid
			}
			var gap, body string
			if v, ok := m["Gap"]; ok && json.Unmarshal(v, &gap) != nil {
				return s, ErrInvalid
			}
			value, present := m["Body"]
			if present && string(value) != "null" {
				if json.Unmarshal(value, &body) != nil {
					return s, ErrInvalid
				}
			} else {
				s.Status = "UNAVAILABLE"
			}
			if gap != "" {
				s.Status = "UNAVAILABLE"
			} else if s.Status != "UNAVAILABLE" && body == "" {
				s.Status = "EMPTY"
			}
			s.ContentPath = "Request native packet.Members[ID=" + sel.MemberID + "]"
			if sel.Section == "member" {
				s.Content = []byte(body)
				s.ContentPath += ".Body"
			} else {
				info := make(map[string]json.RawMessage, len(m))
				for k, v := range m {
					if k != "Body" {
						info[k] = v
					}
				}
				s.Content, err = marshal(info)
				s.ContentPath += " (Body separately readable)"
			}
		default:
			return s, ErrInvalid
		}
		return s, err
	})
	return root, ids, sections, err
}

func packetView(s snapshot, items []Item, q PacketRequest, reference *referenceReader) (*Packet, *PageInfo, error) {
	if s.Status == "canceled" {
		return nil, nil, ErrCanceled
	}
	if q.Task.ID == "" || q.Task.Revision == 0 || q.Task.Evidence == "" {
		return nil, nil, ErrInvalid
	}
	if s.Status != "ready" {
		return nil, nil, ErrInvalid
	}
	var it *Item
	for i := range items {
		if items[i].Task.ID == q.Task.ID {
			it = &items[i]
			break
		}
	}
	if it == nil || !reflect.DeepEqual(it.Task, q.Task) {
		return nil, nil, ErrStale
	}
	instructions := dr.VariantEPromptPrefix + dr.MixedFolderInstructions
	var root string
	var ids []string
	var sections []reading.Section
	var err error
	retained := it.Evidence.Retained != nil
	if reference != nil {
		if it.Candidate != nil {
			members := append([]string(nil), q.Members...)
			seen := map[string]bool{}
			for _, id := range members {
				seen[id] = true
			}
			for _, id := range it.Candidate.ReferenceMembers {
				if !seen[id] {
					members = append(members, id)
					seen[id] = true
				}
			}
			q.Members = members
		}
		it.Evidence, root, ids, sections, err = reference.sections(it.Evidence, q)
	} else if retained {
		root, ids, sections, instructions, err = retainedSections(it.Evidence, q)
	} else if it.Evidence.Request.Lineage.AlternativeID == "MIXED_FOLDER" {
		root, ids, sections, err = mixedSections(it.Evidence, q)
	} else {
		return nil, nil, ErrUnsupported
	}
	if err != nil {
		return nil, nil, err
	}
	p := &Packet{Task: it.Task, Evidence: it.Evidence.Ref, RequestID: it.Evidence.Request.RecordID, InputSHA256: it.Evidence.Request.Envelope.InputSHA256, Root: root, Members: ids, Coverage: packetCoverage, AdditionalReading: Selection{Evidence: []EvidenceRef{it.Evidence.Ref}}}
	if s.Batch.Source != nil {
		p.SourceReading = &Selection{Structure: true}
		p.Coverage = "Source-acquired provider-reported symbol assignment; membership is structural context, never feature identity. Read all selected parts and claim-critical member bodies; SourceReading retrieves exact original source bytes, result tokens, method outcomes, logical scope, and structural proposal. Result tokens are not native wire frames. Unread evidence remains unread; analyzed version is unverified; completeness=UNKNOWN; absence=PROHIBITED; authority=0; accepted=false."
	}
	if reference != nil {
		p.SourceReading = &Selection{Structure: true}
		p.Coverage = "Source-acquired provider-reported symbol assignment; membership is structural context, never feature identity. Read all selected parts and claim-critical member bodies; SourceReading retrieves acquisition evidence, result tokens, method outcomes, logical scope, and structural proposal; reference-backed source bodies require selected content reading. Result tokens are not native wire frames. Unread evidence remains unread; analyzed version is unverified; completeness=UNKNOWN; absence=PROHIBITED; authority=0; accepted=false."
		p.Coverage += " Reference-backed selected delivery: unselected member bodies are NOT_DELIVERED, not empty or unavailable. Global discovery/scheduler correspondence uses the explicitly listed native metadata and protocol-token dependencies; unrelated source objects are not fetched. Selected source identity and ranges are verified on resolution. Structural export leaves source content deferred. ReferenceMembers on an answer declares claim-critical context for fresh submission/review validation. AdditionalReading explicitly selects all task members."
	}
	if retained {
		p.Coverage = retainedCoverage + " " + reading.DependenciesCoverage
		if it.Evidence.Request.Lineage.AlternativeID == "RETAINED_WORKSPACE_REFERENCE_V3" {
			p.Coverage += " Historical V3 requires the complete shared context before judgment; retrieve PacketRequest.Sections [{Section:shared-context, MemberID:-}] and follow every page. Selective delivery never waives that obligation."
		} else {
			p.Coverage += " V4 requires claim-critical context, not every unrelated shared member."
		}
	}
	var first []reading.Section
	if it.Task.Kind == "review" {
		p.Delivery = "The original reviewer instruction below is retained verbatim. Its native DescriptionReviewDecision transport is adapted here to inventory.Decision: exact Candidate.ID, Approve, and nonempty Reason. The host supplies a distinct execution-derived Actor and submits this Task.ID/Revision. No legacy CLI response or adapter envelope is required."
		c := it.Candidate
		if c == nil {
			return nil, nil, ErrInvalid
		}
		p.Candidate = &PacketCandidate{ID: c.ID, Revision: c.Revision, Author: c.Author, SHA256: digest(c.Description), Bytes: len(c.Description), ReferenceMembers: clone(c.ReferenceMembers)}
		first = []reading.Section{{Section: "review-instructions", Status: "COMPLETE", Content: []byte(reading.ExactCandidateReviewInstructions + "\n" + packetReviewInstructions)}, {Section: "candidate", ContentPath: "Candidate.Description (exact submitted bytes)", Status: "COMPLETE", Content: c.Description}}
	} else {
		if it.lastRejection != nil {
			ref := it.Evidence.Ref
			p.RejectionReading = &Selection{Rejection: &ref}
		}
		p.Delivery = "Prepare semantic JSON under the original instructions; return the complete exact bytes as Answer.Description, without a supplied-adapter envelope. The host supplies Actor and submits this Task.ID/Revision. Read further original evidence when needed; report inability rather than inventing a supported answer. Original formatter metadata is evidence, not an execution grant."
		first = []reading.Section{{Section: "instructions", ContentPath: "original Request.Envelope.Prompt prefix", Status: "COMPLETE", Content: []byte(instructions)}}
	}
	sections = append(first, sections...)
	var parts []PacketPart
	for _, section := range sections {
		chunks, err := reading.Split(section.Content, 16384, 1000)
		if err != nil {
			return nil, nil, ErrInvalid
		}
		offset := 0
		for _, chunk := range chunks {
			parts = append(parts, PacketPart{Section: section.Section, MemberID: section.MemberID, ContentPath: section.ContentPath, Status: section.Status, SHA256: digest(section.Content), Offset: offset, Total: len(section.Content), Content: chunk})
			offset += len(chunk)
		}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, nil, err
	}
	// Include task identity in the revision without putting it in the mode: a
	// previous task's cursor is stale, not a malformed cross-mode cursor.
	selection, _ := json.Marshal(struct {
		Task     Task
		Members  []string
		Sections []PacketSelection
	}{q.Task, q.Members, q.Sections})
	revision := digest(append(raw, selection...))
	start, end, page, err := pageWindow(q.Page, "packet", revision, len(parts))
	if err != nil {
		return nil, nil, err
	}
	p.Parts = parts[start:end]
	return p, page, nil
}
