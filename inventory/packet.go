package inventory

import (
	json "encoding/json"
	dr "lsp-trace/internal/describerequest"
	reading "lsp-trace/internal/inventoryreading"
	reflect "reflect"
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
