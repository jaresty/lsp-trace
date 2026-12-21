//go:build darwin || linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	reading "lsp-trace/internal/inventoryreading"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/inventoryview"
	"lsp-trace/internal/publication"
)

// This is a presentation adapter over RecordPacket/RecordRead, not a source
// resolver. The source/display-range and relationship projections were retained
// at preparation. No current files, provider, or historical replay are consulted.
const censusRecordViewBytes = 32768

const censusViewCoverage = "root selects original Evidence.Trace.RootUnit.Body (text escapes controls; json is lossless); manifest displays all Evidence.Trace fields except RootUnit.Body (read via root). member displays shared-context.Members[exact NodeID].Unit.Body; member-info displays that complete member except Unit.Body. members is an index of NodeID/Status/DocumentSymbolExecution/URI/SymbolID, not full member evidence. relations selects original shared-context.Relations rows touching the exact member; for the selected root it also includes its retained execution rows, including unbound/outside dispositions. all-relations, facets and partition expose complete original sections. No missing edges or source are inferred. Empty selection is not evidence of absence. Omitted raw scaffolding: Evidence.Unit repeats root source with manifest-derived ID; Evidence.Request.Envelope.Prompt is represented losslessly by Assignment.RetainedInstructions plus the manifest/root sections; its other transport fields remain raw; Evidence.Host, Interpreter, Schema, RunID, LeadID and Limits remain in the internal native RecordPacket. Native validation checks these joins; it does not make omitted fields worker-read. Native RecordPacket is internal; CLI record-packet requires the private reading request/destination. Diagnostic record_read remains available. Read Assignment including original RetainedInstructions and all root and manifest pages; V4 additionally requires every claim-critical context member/info/relation/facet, with actual coverage and unread limitations; V3 still requires the complete shared context via record_read. Integrity is not reading/comprehension."

type censusRecordViewPage struct {
	Version                                      string
	Binding                                      ai.RecordBinding
	TaskID                                       string
	Index, Original                              publication.StoredObject
	Section, MemberID, MemberStatus, ContentPath string
	ContentSHA256                                string
	Offset, Next, Total                          int // UTF-8 byte offsets in this displayed section, not raw context offsets.
	MaxResponseBytes                             int
	BackingReadCalls, BackingDecodedBytes        int
	Accounting                                   string
	Coverage                                     string
	Assignment                                   censusRecordAssignment
	NextOperation                                []string `json:",omitempty"`
	Content                                      string
}

type censusRecordViewDocument struct {
	Page    censusRecordViewPage
	Content string
	Format  string
}

// Validate selection before any backing access; kept pure for refusal guards.
func censusRecordViewSelection(section, member string) error {
	if reading.RetainedSelection(section, member) != nil {
		return ai.ErrDurableInventory
	}
	return nil
}

func censusRecordView(ctx context.Context, store ai.DurableStore, task string, binding ai.RecordBinding, section, member, format string) (censusRecordViewDocument, error) {
	return censusRecordViewProfile(ctx, store, task, binding, section, member, format, false)
}

func censusRecordViewProfile(ctx context.Context, store ai.DurableStore, task string, binding ai.RecordBinding, section, member, format string, consumer bool) (censusRecordViewDocument, error) {
	return censusReadViewProfile(ctx, store, store.Directory, task, binding, section, member, format, consumer)
}

// Injectable only for offline verification; production always supplies DurableStore.
type censusViewReader interface {
	Work(context.Context, string) (ai.WorkManifest, error)
	Task(context.Context, string, string) (ai.DurableTask, error)
	RecordPacket(context.Context, ai.RecordBinding) (ai.RecordEvidencePacket, error)
	RecordRead(context.Context, string, ai.RecordBinding, string, int, int) (ai.RecordReferencePage, error)
}

func censusReadViewProfile(ctx context.Context, store censusViewReader, directory, task string, binding ai.RecordBinding, section, member, format string, consumer bool) (censusRecordViewDocument, error) {
	bad := func(err error) (censusRecordViewDocument, error) { return censusRecordViewDocument{}, err }
	if ctx == nil {
		return bad(ai.ErrDurableInventory)
	}
	if err := ctx.Err(); err != nil {
		return bad(err)
	}
	if format != "text" && format != "json" {
		return bad(ai.ErrDurableInventory)
	}
	selection := censusRecordViewSelection
	if consumer {
		selection = censusConsumerSelection
	}
	if err := selection(section, member); err != nil {
		return bad(err)
	}
	work, err := store.Work(ctx, binding.RunID)
	if err != nil {
		return bad(err)
	}
	if work.Task.TaskID != task || binding.Index < 0 || binding.Index >= len(work.Records) || work.Records[binding.Index].Binding != binding {
		return bad(ai.ErrDurableInventory)
	}
	if consumer && (work.Task.RunID != binding.RunID || work.Task.Phase != "Published" || work.Task.Status != "PUBLISHED") {
		return bad(ai.ErrDurableInventory)
	}
	packet, err := store.RecordPacket(ctx, binding)
	if err != nil {
		return bad(err)
	}
	if consumer && (packet.Binding != binding || !censusConsumerEvidence(packet.Evidence)) {
		return bad(ai.ErrDurableInventory)
	}
	m, err := sc.ParseRetainedWorkspaceReferenceEvidence(packet.Evidence, binding.RunID, binding.LeadID)
	if err != nil {
		return bad(err)
	}
	var assignmentValue censusRecordAssignment
	if !consumer {
		assignment, e := censusAssignRecord(work.Task, work.Records[binding.Index], packet)
		if e != nil {
			return bad(e)
		}
		assignmentValue = assignment.Assignment
	}
	// Deliberately use the existing accounted native reader for every chunk.
	// This bridge reads the full backing on each invocation. Counts below are
	// decoded backing bytes/calls, NOT physical I/O, CPU, or total metadata work.
	raw, calls, err := censusReadingBacking(ctx, store, task, binding, m)
	if err != nil {
		return bad(err)
	}
	shared, err := censusViewShared(raw, m)
	if err != nil {
		return bad(err)
	}
	var content, path, status, id string
	coverage := censusViewCoverage
	if consumer {
		coverage = censusConsumerInstructions
		content, path, status, id, err = censusConsumerContent(m, shared, binding, task, directory, section, member, format)
	} else if section == "dependencies" {
		coverage += " " + censusDependenciesCoverage
		content, path, status, id, err = censusViewDependencies(m, shared, binding, task, directory, format)
	} else {
		content, path, status, id, err = censusViewContent(m, shared, section, member)
	}
	if err != nil {
		return bad(err)
	}
	current, err := store.Task(ctx, binding.RunID, task)
	if err != nil {
		return bad(err)
	}
	if current.Status != work.Task.Status || current.Phase != work.Task.Phase || consumer && (current.RunID != binding.RunID || current.TaskID != task) {
		return bad(ai.ErrDurableInventory)
	}
	if err := ctx.Err(); err != nil {
		return bad(err)
	}
	return censusRecordViewDocument{Page: censusRecordViewPage{
		Version: "lsp-trace.census-record-view.v1", Binding: binding, TaskID: task,
		Index: m.SharedIndex, Original: m.SharedContext,
		Section: section, MemberID: id, MemberStatus: status, ContentPath: path,
		ContentSHA256: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content))), Total: len(content), MaxResponseBytes: censusRecordViewBytes,
		BackingReadCalls: calls, BackingDecodedBytes: len(raw),
		Accounting: "SPENDING_READ: each backing chunk uses RecordRead metadata and page reservations; failed/repeated reads may spend. Full backing is read internally each invocation. Counts exclude metadata reads and are not physical I/O measurements. No deadline renewal or comprehension claim.",
		Coverage:   coverage, Assignment: assignmentValue,
	}, Content: content, Format: format}, nil
}

func censusViewShared(raw []byte, m sc.RetainedWorkspaceRootManifestV3) (sc.RetainedWorkspaceSharedContextV3, error) {
	s, err := reading.VerifyShared(raw, m)
	if err != nil {
		return s, ai.ErrDurableInventory
	}
	return s, nil
}
func censusViewWithoutBody(value any, unitKey string) (string, error) {
	return reading.WithoutBody(value, unitKey)
}
func censusViewJSON(value any) (string, error) { return reading.JSON(value) }
func censusViewContent(m sc.RetainedWorkspaceRootManifestV3, s sc.RetainedWorkspaceSharedContextV3, section, member string) (string, string, string, string, error) {
	content, path, status, id, err := reading.RetainedContent(m, s, section, member)
	if err == reading.ErrInvalid {
		err = ai.ErrDurableInventory
	}
	return content, path, status, id, err
}

// Bound the final encoding, including assignment, pinned argv, continuation,
// escaped JSON strings, all metadata and final LF. Offsets are UTF-8 boundaries.
func censusBoundRecordView(d censusRecordViewDocument, offset int, store string) ([]byte, error) {
	if offset < 0 || offset > len(d.Content) || !utf8.ValidString(d.Content) || offset < len(d.Content) && !utf8.RuneStart(d.Content[offset]) {
		return nil, ai.ErrDurableInventory
	}
	p := d.Page
	p.Offset, p.Total = offset, len(d.Content)
	p.Assignment.Operations = make(map[string][]string, len(d.Page.Assignment.Operations))
	for key, argv := range d.Page.Assignment.Operations {
		p.Assignment.Operations[key] = append(append([]string(nil), argv...), "--store", store)
	}
	// Only offsets returned by the view should be used. An arbitrary valid offset
	// is still an explicitly partial view, never proof of prior-page reading.
	encode := func(end int) ([]byte, error) {
		p.Content, p.Next = d.Content[offset:end], end
		p.NextOperation = nil
		if end < len(d.Content) {
			member := p.MemberID
			switch p.Section {
			case "root", "manifest", "members", "facets", "partition", "all-relations", "dependencies":
				member = "-"
			}
			p.NextOperation = []string{"lsp-trace", "census", "durable", "record-view", p.Binding.RunID, p.TaskID, p.Section, member, strconv.Itoa(end), d.Format, "--store", store}
		}
		return censusEncodeRecordView(p, d.Format)
	}
	// Like inventoryview's published-source fitter, never render a body
	// candidate larger than the final response cap. Whole fitting source takes
	// priority because it needs no continuation metadata.
	maxEnd := offset + min(len(d.Content)-offset, censusRecordViewBytes)
	if maxEnd == len(d.Content) {
		raw, err := encode(maxEnd)
		if err != nil {
			return nil, err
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
		raw, err := encode(ends[mid])
		if err != nil {
			return nil, err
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

func censusEncodeRecordView(p censusRecordViewPage, format string) ([]byte, error) {
	if format == "json" {
		raw, err := json.MarshalIndent(p, "", "  ")
		return append(raw, '\n'), err
	}
	if format != "text" {
		return nil, ai.ErrDurableInventory
	}
	content := p.Content
	p.Content = "" // text header is display-only; json is the machine contract.
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	raw = append(raw, []byte("\n--- Content (display-escaped; newline/tab preserved; offsets/digest refer to original UTF-8, not displayed escapes) ---\n")...)
	raw = append(raw, []byte(content)...)
	// Escape the complete human response, including metadata, before the fitter
	// measures its final bytes. JSON above remains lossless original source.
	return []byte(inventoryview.DisplaySafe(string(append(raw, '\n')))), nil
}
