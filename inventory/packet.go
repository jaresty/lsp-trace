package inventory

import (
	json "encoding/json"
	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
	reflect "reflect"
	"strings"
)

// PacketRequest selects a current task, never an inferred feature or file group.
// The native request supplies the root and complete ordered context membership.
// Page sizes navigate parts; selective reading must disclose unread scope. Additional original
// evidence is always reachable through Selection.Evidence and Selection.Coverage.
type PacketRequest struct {
	Task Task
	Page PageRequest
	// Nil selectors retain native orientation. Explicit Members/Sections select
	// only their stable union of evidence sections; empty arrays add no sections.
	// Members selects bodies. Request member-info explicitly for range provenance.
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
	SHA256                                 string                // digest of the complete section, not this part
	Offset, Total                          int                   // UTF-8 bytes in that section
	Content                                []byte                // exact bytes; concatenate with no separators
	Records                                []readablejson.Record `json:",omitempty"` // exact structural spans in formatted metadata
}

type Packet struct {
	Version                string   `json:",omitempty"`
	Presentation           string   `json:",omitempty"` // view/cursor revision, never persisted acquisition identity
	Roots                  []string `json:",omitempty"`
	Task                   Task
	Evidence               EvidenceRef
	RequestID, InputSHA256 string
	Members                []string         // original native selected member order; not accepted features
	Candidate              *PacketCandidate `json:",omitempty"`
	Coverage               string
	Instructions           string // Empty for explicit evidence. Fresh nil-selector Packet for the same Task supplies active role/schema; follow its own cursor.
	Delivery               string // common API transport; original native instructions remain separate
	AdditionalReading      Selection
	SourceReading          *Selection `json:",omitempty"` // Exact result-payload/source record for source-acquired runs.
	// Author-only explicit link to the latest rejected attempt and its feedback.
	// Never populated for reviewer packets; no rejection bytes are auto-delivered.
	RejectionReading *Selection `json:",omitempty"`
	Parts            []PacketPart
}

// Presentation is deliberately independent of groupFormatID and persisted state.
// Bump this revision when packet order, active instructions or paging changes.
const packetPresentationRevision = "root-first-packet-only-v4"

// Active presentation schema is independent of archival formatter/hash inputs.
const packetSemanticInstructions = `Exact JSON schema (invariants and questions are optional; all original required fields remain required): {"verdict":"COMPLETE|ABSTAINED","target_role":"string","consumer_need":{"status":"RESOLVED|UNRESOLVED","value":"string; empty exactly when UNRESOLVED"},"provided_behavior":{"value":"string","consumer_relative":true|false},"boundary_contribution":"string","limitations":["strings"],"invariants":[{"statement":"nonempty string","kind":"observed|intended","evidence":["nonempty source/test/document locator"]}],"questions":["nonempty string"]}. Each invariant requires nonempty evidence. No count cap applies to invariants or questions. Use only selected evidence; never invent consumer identity, ownership, product purpose, runtime use, canonical feature identity, value or completeness. citation_suggestions remains optional and non-authoritative. Output JSON only; no markdown or explanation.
`

const packetCoverage = "Selective provisional authoring and spot review are permitted. Support central claims with inspected source and necessary context; disclose unread scope and missing evidence. Delivered is not read; COMPLETE does not mean all evidence was read or the inventory is complete. Native membership is structural context, not feature identity. Source is ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Empty content is not unavailable source or evidence of absence."

// This is an agent evidence-use contract, not a change to native storage access.
const packetEvidenceEnvironment = "Describe/review packets and native selections are the sole code-evidence environment; exported parts are permitted reading views. URIs and source paths are locators, not permission to read the filesystem. Do not use a checkout, direct source-file access, a raw artifact store or prior semantic conclusions as fallback evidence. Navigate claim-critical context through native selections and Page.Next; no repository-access prerequisite or exhaustive record reading is required. If evidence is insufficient, report precise missing context or narrow the claim; never invent a full body from an identifier-only capture. The exact candidate and author-only correction feedback are objects to assess, not independent code evidence. This restriction governs agent access; ordinary native CLI readers may internally read retained source objects. It is not a security sandbox. Bundle export does not establish evidence sufficiency.\n"

const packetAuthorInstructions = packetEvidenceEnvironment + "Describe the provisional community, not just its first root or an accepted atomic feature. Start with the source bodies. Record all useful, distinct, evidence-backed invariants from already inspected code, tests or documentation within this packet/native-selection environment; no count cap, mandatory extra exploration, tautology padding or exhaustive-proof requirement. Use optional invariants entries with statement, kind (observed or intended), and evidence locators. Observed means bounded to the analyzed version and inspected evidence, not universal proof; intended requires a cited documented contract, not inferred intent. Keep speculative or unverified questions separate in optional questions, never as invariants. Selective reading is permitted: inspect evidence needed for central claims and report specific unread scope or missing critical evidence in limitations. Do not substitute generic limitation paragraphs for supported target_role, provided_behavior and boundary_contribution. Resolve consumer_need only from evidence; otherwise use UNRESOLVED with an empty value. COMPLETE is a response verdict, not exhaustive reading or semantic acceptance; ABSTAINED remains available when central claims cannot be supported. Original request prompts reachable through AdditionalReading are archival metadata, not an instruction to read every value.\n"

const packetReviewInstructions = packetEvidenceEnvironment + "Independently assess only the exact current candidate against the corresponding original selected evidence. Use a separate execution from the author; do not inherit the author's report, private reasoning or prior review conclusions. Read the complete candidate, including invariants and questions, and selectively inspect claim-critical evidence. Check each invariant's support, observed/intended classification and scope; intended entries require a cited documented contract, observations are version-bounded rather than universal proof, and unverified questions must remain separate. Do not demand exhaustive extra exploration or a fixed invariant count. For claims and invariants alike, disclose actual coverage and unread limits, and reject or stop on unsupported claims or missing critical evidence. Do not repair the candidate or force approval. Return a Decision bound to the exact Candidate.ID with Approve and a nonempty source-qualified Reason; the trusted host supplies Actor and submits using this exact Task and Revision. A controlled protocol check is not semantic acceptance."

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
	explicit := q.Members != nil || q.Sections != nil
	requested := q // Bind the caller's selectors before adding candidate context.
	instructions := packetAuthorInstructions + packetSemanticInstructions
	var ids []string
	var sections []reading.Section
	var err error
	if reference != nil {
		if it.Candidate != nil && !explicit {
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
		it.Evidence, _, ids, sections, err = reference.sectionsForDelivery(it.Evidence, q, explicit)
	} else {
		return nil, nil, ErrUnsupported
	}
	if err != nil {
		return nil, nil, err
	}
	p := &Packet{Presentation: packetPresentationRevision, Task: it.Task, Evidence: it.Evidence.Ref, RequestID: it.Evidence.Request.RecordID, InputSHA256: it.Evidence.Request.Envelope.InputSHA256, Members: ids, Coverage: packetCoverage, AdditionalReading: Selection{Evidence: []EvidenceRef{it.Evidence.Ref}}}
	if reference != nil {
		p.SourceReading = &Selection{StructureRead: &StructureRequest{Kind: "evidence"}}
		p.Coverage = "Source-acquired provider-reported symbol assignment; membership is structural context, never feature identity. Read all selected parts and claim-critical member bodies; SourceReading retrieves acquisition evidence, result tokens, method outcomes, logical scope, and structural proposal; reference-backed source bodies require selected content reading. Result tokens are not native wire frames. Unread evidence remains unread; analyzed version is unverified; completeness=UNKNOWN; absence=PROHIBITED; authority=0; accepted=false."
		p.Coverage += " Reference-backed selected delivery: unselected member bodies are NOT_DELIVERED, not empty or unavailable. Global discovery/scheduler correspondence uses the explicitly listed native metadata and protocol-token dependencies; unrelated source objects are not fetched. Selected source identity and ranges are verified on resolution. Structural export leaves source content deferred. ReferenceMembers on an answer declares claim-critical context for fresh submission/review validation. AdditionalReading explicitly selects all task members."
	}
	if s.Partition != nil {
		selector, err := reference.groupSelector(it.Evidence.Ref)
		if err != nil {
			return nil, nil, err
		}
		p.Version = groupReferenceVersion
		p.Roots = clone(selector.Roots)
		if selector.SelectorKind == "subject" {
			instructions = strings.Replace(instructions, "Describe the provisional community, not just its first root or an accepted atomic feature.", "Describe only the explicitly selected source-qualified subject and chosen occurrence extent; no numerical community or accepted feature is implied.", 1)
		}
		p.Coverage = packetCoverage + " All selected member bodies and missing-source metadata remain accessible. Follow Page.Next with unchanged selections for remaining bodies and full metadata. Metadata uses reversible readable JSON; when a claim depends on it, inspect the relevant values with their dictionary/schema/occurrence context. AdditionalReading retrieves original request metadata; SourceReading retrieves paginated acquisition evidence. Shared run coverage and excluded/no-target communities use StructureRead/Coverage. ReferenceMembers declares extra claim-critical context for fresh submission/review validation."
	}
	if explicit {
		p.Presentation = "precise-selection-v1"
		p.Coverage = packetCoverage + " Explicit evidence: unselected bodies are NOT_DELIVERED, not EMPTY or UNAVAILABLE. Native membership remains in Members/Roots; no exhaustive coverage is claimed. Members selects bodies; Sections explicitly selects root, manifest, dependencies, member or member-info. Request member-info for range provenance and availability details. Candidate ReferenceMembers remain explicit context selectors, not implicit body delivery. Follow Page.Next with unchanged selectors for complete selected sections. Admission and submission dependencies are unchanged."
	}
	p.Instructions = instructions
	var first []reading.Section
	if it.Task.Kind == "review" {
		p.Instructions = packetReviewInstructions + ` Output JSON only: {"Candidate":"exact Candidate.ID","Approve":true,"Reason":"nonempty source-qualified reason including actual coverage and unread limits"}. Approve may be false.`
		p.Delivery = "Read the exact candidate completely, then independently spot-review its central claims against source and necessary context. Return inventory.Decision: exact Candidate.ID, Approve, and nonempty source-qualified Reason including actual coverage and unread limits. The host supplies a distinct execution-derived Actor and submits this Task.ID/Revision. Actor strings alone do not prove independence."
		c := it.Candidate
		if c == nil {
			return nil, nil, ErrInvalid
		}
		p.Candidate = &PacketCandidate{ID: c.ID, Revision: c.Revision, Author: c.Author, SHA256: digest(c.Description), Bytes: len(c.Description), ReferenceMembers: clone(c.ReferenceMembers)}
		first = []reading.Section{{Section: "review-instructions", Status: "COMPLETE", Content: []byte(packetReviewInstructions)}, {Section: "candidate", ContentPath: "Candidate.Description (exact submitted bytes)", Status: "COMPLETE", Content: c.Description}}
	} else {
		if it.lastRejection != nil {
			ref := it.Evidence.Ref
			p.RejectionReading = &Selection{Rejection: &ref}
		}
		p.Delivery = "Use the active presentation instructions and additive semantic JSON schema below. Return exact bytes as Answer.Description without an adapter envelope. The host supplies Actor and the persisted Assignment fence, and submits this Task.ID/Revision. Archived formatter prompts are evidence, not current exhaustive-reading requirements or an execution grant."
		first = []reading.Section{{Section: "instructions", ContentPath: "active packet presentation " + packetPresentationRevision, Status: "COMPLETE", Content: []byte(instructions)}}
	}
	if explicit {
		first = nil
		p.Instructions = ""
		p.Delivery = "Explicit evidence only. Use a fresh Packet with this same Task, nil Members/Sections and an empty cursor for native orientation, active instructions and complete candidate; follow that orientation's own Page.Next. Evidence pages do not establish candidate reading or exhaustive coverage."
	}
	sections = append(first, sections...)
	// Index chunk slices without constructing every public part or rehashing the
	// complete section once per chunk. Only the requested page becomes delivery.
	type sectionChunks struct {
		section reading.Section
		chunks  [][]byte
		sum     string
	}
	indexed := make([]sectionChunks, 0, len(sections))
	identities := make([]PacketPart, 0, len(sections))
	total := 0
	for _, section := range sections {
		chunks, err := reading.SplitRecords(section.Content, section.Records, 16384, 1000)
		if err != nil {
			return nil, nil, ErrInvalid
		}
		sum := digest(section.Content)
		indexed = append(indexed, sectionChunks{section, chunks, sum})
		identities = append(identities, PacketPart{Section: section.Section, MemberID: section.MemberID, ContentPath: section.ContentPath, Status: section.Status, SHA256: sum, Total: len(section.Content), Records: section.Records})
		total += len(chunks)
	}
	// Fingerprint the stable packet and selected dependencies, not run-wide
	// submissions, assignments, coverage or grouping. Admission remains unchanged.
	var rejection *Rejection
	if p.RejectionReading != nil {
		rejection = it.lastRejection
	}
	revision, err := packetRevision(s, requested, p, it.Evidence, rejection, identities)
	if err != nil {
		return nil, nil, err
	}
	pageRequest := q.Page
	if pageRequest.Size == 0 {
		// Default author/review page reaches a small singleton body, not its
		// detailed metadata. Explicit part counts retain their existing meaning.
		pageRequest.Size = len(first) + 2
	}
	start, end, page, err := pageWindow(pageRequest, "packet", revision, total)
	if err != nil {
		return nil, nil, err
	}
	ordinal := 0
	for _, entry := range indexed {
		section := entry.section
		offset := 0
		sum := entry.sum
		for _, chunk := range entry.chunks {
			if ordinal >= start && ordinal < end {
				p.Parts = append(p.Parts, PacketPart{Section: section.Section, MemberID: section.MemberID, ContentPath: section.ContentPath, Status: section.Status, SHA256: sum, Offset: offset, Total: len(section.Content), Content: chunk, Records: readablejson.RecordsForPart(section.Records, offset, len(chunk))})
			}
			offset += len(chunk)
			ordinal++
		}
	}
	return p, page, nil
}

// The header has no paged Parts yet. Section identities bind all assembled bytes,
// order, locators and record spans without serializing another copy of the bodies.
// The acquisition/partition and selected manifest bindings remain present even
// when a caller selects only a body section. Page size/offset are navigation only.
func packetRevision(s snapshot, q PacketRequest, header *Packet, evidence Evidence, rejection *Rejection, sections []PacketPart) (string, error) {
	var acquisition publication.StoredObject
	var partition string
	if s.Batch.Reference != nil {
		acquisition = s.Batch.Reference.Acquisition
	}
	if s.Partition != nil {
		partition = s.Partition.StructureSHA256
	}
	raw, err := json.Marshal(struct {
		Run              RunID
		Task             Task
		Members          []string
		Selectors        []PacketSelection
		Acquisition      publication.StoredObject
		Partition        string
		EvidenceBindings string
		Header           *Packet
		Rejection        *Rejection
		Sections         []PacketPart
	}{s.Run, q.Task, q.Members, q.Sections, acquisition, partition, digest(evidence.Trace), header, rejection, sections})
	if err != nil {
		return "", err
	}
	return digest(raw), nil
}
