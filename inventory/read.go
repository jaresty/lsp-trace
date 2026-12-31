package inventory

import (
	context "context"
	json "encoding/json"
	errors "errors"
	"lsp-trace/census"
	provider "lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	pa "lsp-trace/internal/partitionaccounting"
	sourceobject "lsp-trace/internal/sourceobject"
	sort "sort"
	strconv "strconv"
	strings "strings"
)

// Selection has mutually exclusive modes. Zero value discovers one metadata entry;
// it never returns item bodies. Evidence explicitly selects original records.
// Index pages record/task metadata; Coverage pages original run-level ranges.
// There is no inferred relationship between a record and an accounting range.
type Selection struct {
	Discovery     *DiscoveryRequest       `json:",omitempty"` // Exact retained identity discovery, no source bodies.
	Relations     *RelationsRequest       `json:",omitempty"` // Self-contained graph or provider-observation rows.
	Export        *ReferenceExportRequest `json:",omitempty"` // Global semantic validation; source content remains deferred.
	Structure     bool                    // First page of actual communities; no implicit hydrated evidence.
	StructureRead *StructureRequest       `json:",omitempty"` // Paged communities/roots/members/detail/evidence.
	Grouping      bool                    // Explicit readable semantic grouping, current task and revision history.
	Evidence      []EvidenceRef
	// Rejection explicitly reads the latest rejected candidate and exact feedback
	// for one evidence record, without source, approved results or older history.
	// A known record with no rejection returns nil. Valid after cancellation.
	Rejection  *EvidenceRef
	Index      *PageRequest
	Coverage   *PageRequest
	Packet     *PacketRequest
	Reviewed   *ReviewedRequest // Exact last-approved description; no source bodies or history.
	GroupIndex *PageRequest     // Flat current group/member/unassigned discovery; no description bodies.
}

// Size is a navigation page size, not a quota. Zero means one entry/range/row,
// except Packet: its source-first default is three author or four review parts.
// After is the previous Page.Next, and is bound to unchanged state and mode.
type PageRequest struct {
	Size  int
	After string
}

type PageInfo struct {
	Revision string
	Total    int
	Next     string
}

// IndexEntry identifies an existing evidence record and its current protocol
// task, not a feature, grouping, or assembled semantic assignment packet.
type IndexEntry struct {
	Evidence         EvidenceRef
	Task             Task
	CandidateID      string
	ReviewedRevision Revision
	Pending          bool
}

func indexEntry(it Item) IndexEntry {
	entry := IndexEntry{Evidence: it.Evidence.Ref, Task: it.Task, Pending: pending(it)}
	if it.Candidate != nil {
		entry.CandidateID = it.Candidate.ID
	}
	if it.Reviewed != nil {
		entry.ReviewedRevision = it.Reviewed.Revision
	}
	return entry
}

type CoverageRange = pa.Range

// SourceSummary contains only run-wide accounting identities and observation
// counts. Counts of partial/unknown ranges preserve qualifications; none of
// these counts asserts complete source or semantic coverage. Full unchanged
// range detail remains available through the separate Coverage selection.
type SourceSummary struct {
	Run, Plan, Denominator                                                                string
	PlanMembers, EligibleSources                                                          int
	Ranges, Members, Selections, Calls, ObservedQueries, Unavailable                      int
	CandidateRows, UnknownCandidateRanges, PartialCandidateRanges, PartialSelectionRanges int
}

type Coverage struct {
	Source                             SourceSummary
	EvidenceRecords, Reviewed, Pending int // Run-wide, not the selected page.
}

type View struct {
	Discovery                   *DiscoveryView            `json:",omitempty"`
	Relations                   *RelationsView            `json:",omitempty"`
	ReferenceValidation         string                    `json:",omitempty"`
	ReferenceGlobalDependencies []sourceobject.Identity   `json:",omitempty"`
	ReferenceContentVerified    []string                  `json:",omitempty"`
	CaptureEvidence             *census.CaptureInspection `json:",omitempty"`
	ReferenceEvidence           *provider.ReferenceView   `json:",omitempty"`
	References                  *ReferenceExport          `json:",omitempty"`
	Source                      *provider.Record          `json:",omitempty"` // Explicit Structure selection only; exact source payload evidence.
	Grouping                    *GroupingView             `json:",omitempty"`
	GroupIndex                  *GroupIndexView           `json:",omitempty"`
	Structure                   *StructuralEvidence       `json:",omitempty"`
	Run                         RunID
	Scope                       Scope
	Status                      string // acquiring, ready, reviewed, failed, interrupted, canceled
	Failure                     string
	Items                       []Item          `json:",omitempty"`
	Index                       []IndexEntry    `json:",omitempty"`
	CoverageDetails             []CoverageRange `json:",omitempty"` // Explicit run-range pages only.
	Packet                      *Packet         `json:",omitempty"`
	Rejection                   *Rejection      `json:",omitempty"`
	Reviewed                    *ReviewedView   `json:",omitempty"`
	Page                        *PageInfo       `json:",omitempty"`
	Next                        *Task           // Pending task within this selected content or index page only.
	Coverage                    Coverage
}

func sourceSummary(c SourceCoverage) SourceSummary {
	s := SourceSummary{Run: c.Run, Plan: c.Plan, Denominator: c.Denominator, PlanMembers: c.PlanMembers, EligibleSources: c.EligibleSources, Ranges: len(c.Ranges)}
	for _, r := range c.Ranges {
		s.Members += len(r.Members)
		s.Selections += len(r.Selections)
		s.Calls += len(r.Calls)
		s.ObservedQueries += len(r.ObservedQueries)
		s.Unavailable += len(r.Unavailable)
		if r.SelectionPartial {
			s.PartialSelectionRanges++
		}
		if r.Candidates == nil {
			s.UnknownCandidateRanges++
		} else {
			s.CandidateRows += len(r.Candidates.Rows)
			if r.Candidates.Partial {
				s.PartialCandidateRanges++
			}
		}
	}
	return s
}

func pending(it Item) bool {
	return it.Candidate != nil || it.Reviewed == nil || it.Feedback != nil && !it.Feedback.Approve
}

// pageWindow rejects changed snapshots instead of silently skipping or repeating
// entries. Tokens are navigation positions, not signed execution capabilities.
// Changing page size is allowed: the next offset still starts after the last row.
func pageWindow(p PageRequest, kind, revision string, total int) (int, int, *PageInfo, error) {
	if p.Size < 0 {
		return 0, 0, nil, ErrInvalid
	}
	if p.Size == 0 {
		p.Size = 1
	}
	start := 0
	if p.After != "" {
		parts := strings.Split(p.After, "/")
		if len(parts) != 3 || parts[0] != kind || !validDigest(parts[1]) {
			return 0, 0, nil, ErrInvalid
		}
		if parts[1] != revision {
			return 0, 0, nil, ErrStale
		}
		n, err := strconv.Atoi(parts[2])
		if err != nil || n < 0 || n > total || strconv.Itoa(n) != parts[2] {
			return 0, 0, nil, ErrInvalid
		}
		start = n
	}
	count := min(p.Size, total-start)
	end := start + count
	page := &PageInfo{Revision: revision, Total: total}
	if end < total {
		page.Next = kind + "/" + revision + "/" + strconv.Itoa(end)
	}
	return start, end, page, nil
}

func (o *Owner) ReadContext(ctx context.Context, run RunID, selection Selection) (View, error) {
	if ctx == nil {
		return View{}, ErrInvalid
	}
	ctx = withoutInventoryReadScope(ctx)
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	return o.readContext(inventoryReadContext{Context: ctx, scope: scope}, run, selection, nil)
}

func (o *Owner) readContext(ctx context.Context, run RunID, selection Selection, operation *ReadOperation) (out View, err error) {
	if ctx == nil {
		return View{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return View{}, err
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			out = View{}
			err = errors.Join(err, e)
		}
	}()
	o.mu.Lock()
	defer o.mu.Unlock()
	if run == "" || run != o.state.Run {
		return View{}, ErrInvalid
	}
	modes := 0
	if selection.Discovery != nil {
		modes++
		if err := validateDiscovery(*selection.Discovery); err != nil {
			return View{}, err
		}
	}
	if selection.Relations != nil {
		modes++
		if _, err := normalizeRelations(*selection.Relations); err != nil {
			return View{}, err
		}
	}
	if selection.Export != nil {
		modes++
	}
	if selection.Structure {
		modes++
	}
	if selection.StructureRead != nil {
		modes++
	}
	if selection.Grouping {
		modes++
	}
	if selection.Rejection != nil {
		modes++
	}
	if len(selection.Evidence) > 0 {
		modes++
	}
	if selection.Index != nil {
		modes++
	}
	if selection.Coverage != nil {
		modes++
	}
	if selection.Packet != nil {
		modes++
	}
	if selection.Reviewed != nil {
		modes++
	}
	if selection.GroupIndex != nil {
		modes++
	}
	if modes > 1 {
		return View{}, ErrInvalid
	}
	var reference *referenceReader
	items, groups, err := replayWithGroups(o.state)
	if err != nil {
		return View{}, err
	}
	v := View{Run: run, Scope: o.state.Scope, Status: o.state.Status, Failure: o.state.Failure, Coverage: Coverage{Source: sourceSummary(o.state.Batch.Coverage), EvidenceRecords: len(items)}}
	if o.state.Partition != nil {
		v.Coverage.Source.EligibleSources = len(o.state.Partition.Tasks)
	}
	if o.state.Batch.Reference != nil {
		v.ReferenceValidation = metadataValidation
		if selection.Discovery != nil || selection.Relations != nil || selection.Export != nil || selection.Structure || selection.StructureRead != nil || selection.Packet != nil || len(selection.Evidence) != 0 {
			if err := validateReferenceSelection(o.state, items, selection); err != nil {
				return View{}, err
			}
			if operation == nil {
				reference, err = o.referenceReaderForRead(ctx, o.state)
			} else {
				reference, err = operation.referenceReader(ctx, o.state)
			}
			if err != nil {
				return View{}, err
			}
			v.ReferenceValidation = reference.validation()
			if selection.Export != nil {
				v.ReferenceGlobalDependencies = reference.global
			}
		}
	}
	for _, it := range items {
		if it.Reviewed != nil {
			v.Coverage.Reviewed++
		}
		if pending(it) {
			v.Coverage.Pending++
		}
	}
	if v.Status == "ready" && len(items) > 0 && v.Coverage.Pending == 0 && !groupPending(groups) {
		v.Status = "reviewed"
	}
	next := func(it Item) {
		if v.Status == "ready" && pending(it) && v.Next == nil {
			t := it.Task
			v.Next = &t
		}
	}
	if selection.Discovery != nil || selection.Relations != nil {
		if reference == nil {
			err = unavailableRelationships(o.state, selection, &v)
		} else {
			err = reference.readRelationships(o.state, selection, &v)
		}
		if err != nil {
			return View{}, err
		}
	} else if selection.Export != nil {
		if reference == nil {
			return View{}, ErrUnsupported
		}
		v.References, err = reference.export(*selection.Export)
		if err != nil {
			return View{}, err
		}
	} else if selection.Structure || selection.StructureRead != nil {
		if reference == nil {
			return View{}, ErrUnsupported
		}
		q := StructureRequest{}
		if selection.StructureRead != nil {
			q = *selection.StructureRead
		}
		v.Structure, v.Page, err = reference.structurePage(q)
		if err != nil {
			return View{}, err
		}
	} else if selection.Grouping {
		v.Grouping = &groups
		if o.state.Status == "ready" && groupPending(groups) {
			t := groups.Task
			v.Next = &t
		}
	} else if selection.GroupIndex != nil {
		index, page, err := groupIndexView(o.state, groups, *selection.GroupIndex)
		if err != nil {
			return View{}, err
		}
		v.GroupIndex, v.Page = index, page
	} else if selection.Rejection != nil {
		found := false
		for _, it := range items {
			if it.Evidence.Ref == *selection.Rejection {
				found = true
				v.Rejection = it.lastRejection
				break
			}
		}
		if !found {
			return View{}, ErrInvalid
		}
	} else if selection.Reviewed != nil {
		r, it, err := reviewedView(items, *selection.Reviewed)
		if err != nil {
			return View{}, err
		}
		if o.state.Partition != nil {
			r.Version = groupReferenceVersion
			ref := effectiveReference(o.state)
			for _, task := range ref.Tasks {
				if task.Ref == r.Evidence {
					for _, id := range task.Members {
						for _, m := range ref.Members {
							if m.ID == id {
								r.Sources = append(r.Sources, m)
							}
						}
					}
				}
			}
			if len(r.Sources) == 0 {
				return View{}, ErrInvalid
			}
		} else {
			return View{}, ErrInvalid
		}
		v.Reviewed = r
		next(it)
	} else if selection.Packet != nil {
		p, page, err := packetView(o.state, items, *selection.Packet, reference)
		if err != nil {
			return View{}, err
		}
		v.Packet, v.Page = p, page
		if v.Status == "ready" {
			t := p.Task
			v.Next = &t
		}
	} else if len(selection.Evidence) > 0 {
		wanted := map[EvidenceRef]bool{}
		for _, ref := range selection.Evidence {
			wanted[ref] = true
		}
		for _, it := range items {
			if wanted[it.Evidence.Ref] {
				delete(wanted, it.Evidence.Ref)
				if reference != nil {
					members := make([]string, 0, len(reference.ref.Members))

					it.Evidence, _, _, _, err = reference.sections(it.Evidence, PacketRequest{Task: it.Task, Members: members})
					if err != nil {
						return View{}, err
					}
				}
				v.Items = append(v.Items, it)
				next(it)
			}
		}
		if len(wanted) > 0 {
			return View{}, ErrInvalid
		}
	} else {
		// The revision includes acquisition, accepted submissions, and terminal state.
		// Reopen of unchanged ready state and duplicate acknowledgements preserve it.
		raw, err := json.Marshal(persistedSnapshot(o.state))
		if err != nil {
			return View{}, err
		}
		revision := digest(raw)
		p := PageRequest{}
		kind := "index"
		total := len(items)
		if selection.Coverage != nil {
			p = *selection.Coverage
			kind = "coverage"
			total = len(o.state.Batch.Coverage.Ranges)
		} else if selection.Index != nil {
			p = *selection.Index
		}
		start, end, page, err := pageWindow(p, kind, revision, total)
		if err != nil {
			return View{}, err
		}
		v.Page = page
		if kind == "coverage" {
			v.CoverageDetails = o.state.Batch.Coverage.Ranges[start:end]
		} else {
			for _, it := range items[start:end] {
				entry := indexEntry(it)
				v.Index = append(v.Index, entry)
				next(it)
			}
		}
	}
	if reference != nil {
		for uri := range reference.verified {
			v.ReferenceContentVerified = append(v.ReferenceContentVerified, uri)
		}
		sort.Strings(v.ReferenceContentVerified)
	}
	return clone(v), nil
}
