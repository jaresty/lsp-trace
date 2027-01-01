package inventory

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"

	"lsp-trace/census"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/structure"
)

// capturePreparation binds semantic selectors to the capture owner's result.
// It does not reconstruct acquisition, infer root eligibility, or compute math.
func capturePreparation(result structure.CaptureResult) (Batch, preparationDocument, error) {
	if result.Version != structure.CaptureVersion || (result.Request.Mode != structure.CaptureSubjects && result.Request.Mode != structure.CaptureCommunities) {
		return Batch{}, preparationDocument{}, ErrInvalid
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return Batch{}, preparationDocument{}, err
	}
	ref := &SourceReference{Version: ReferenceVersion, Format: referenceFormatID(), Workspace: result.Scope.Workspace, Context: result.Scope.Context, RevisionKind: "CONTENT_SHA256", DocumentVersion: "NOT_REPORTED", Acquisition: result.Capture}
	p := preparationDocument{Version: partitionVersion, Acquisition: "sha256:" + result.Capture.ID, Structure: raw, StructureSHA256: digest(raw), CaptureRoots: clone(result.Roots), Mode: result.Request.Mode}
	chosen := map[string]string{}
	for _, subject := range result.Subjects {
		chosen[subject.ID] = subject.DefaultOccurrence
	}
	for _, selection := range result.Selections {
		chosen[selection.Subject] = selection.Occurrence
	}
	occurrences := map[string]structure.CaptureOccurrence{}
	for _, o := range result.Occurrences {
		occurrences[o.Symbol.Occurrence] = o
	}
	for _, subject := range result.Subjects {
		m := ReferenceMember{ID: subject.ID, NodeID: subject.ID, Status: "UNAVAILABLE", Gap: subject.ExtentDisposition, RangeSource: "CAPTURE_EXACT_OCCURRENCE"}
		if token := chosen[subject.ID]; token != "" {
			o, ok := occurrences[token]
			if !ok || o.Symbol.Subject != subject.ID || o.Symbol.Range == nil || !o.Symbol.Readable {
				return Batch{}, p, ErrInvalid
			}
			s := o.Symbol
			m.Occurrence, m.Support, m.Provenance = token, !o.SelectedFile && o.SupportSource, &s
			m.URI, m.PositionEncoding = s.URI, s.Encoding
			m.Range = graph.Range{Start: graph.Position(s.Range.Start), End: graph.Position(s.Range.End)}
			if s.SelectionRange != nil {
				m.SelectionRange = graph.Range{Start: graph.Position(s.SelectionRange.Start), End: graph.Position(s.SelectionRange.End)}
			}
			if s.Source != nil {
				m.Source = &sourceobject.Identity{Digest: s.Source.Digest, ByteLength: s.Source.ByteLength}
				m.Status = "CONTENT_DEFERRED"
				m.Gap = ""
			}
		}
		p.Members = append(p.Members, m)
	}
	for _, src := range result.SelectedSources {
		if src.Git != nil {
			ref.Sources = append(ref.Sources, ReferenceSource{URI: src.File.URI, Object: sourceobject.Identity{Digest: src.Git.Digest, ByteLength: src.Git.ByteLength}})
		}
	}
	for _, root := range result.Roots {
		p.Roots = append(p.Roots, preparedRoot{Target: fmt.Sprintf("seed:%d", root.Seed), Root: root.Subject, Endpoint: root.Subject, Disposition: root.Disposition})
	}
	add := func(task ReferenceTask) {
		raw, _ := json.Marshal(struct {
			Version, Format, Detail string
			Selector                ReferenceTask
		}{ReferenceVersion, referenceFormatID(), p.StructureSHA256, task})
		task.Ref = EvidenceRef(digest(raw))
		p.Tasks = append(p.Tasks, task)
	}
	if result.Request.Mode == structure.CaptureSubjects {
		if result.Numerical != nil || len(result.Communities) != 0 {
			return Batch{}, p, ErrInvalid
		}
		for _, selection := range result.Selections {
			add(ReferenceTask{SelectorKind: "subject", Occurrence: selection.Occurrence, Roots: []string{selection.Subject}, Members: []string{selection.Subject}})
		}
	} else {
		for _, c := range result.Communities {
			community := preparedCommunity{ID: c.ID, Members: clone(c.Members)}
			task := ReferenceTask{SelectorKind: "community", Community: c.ID, Members: clone(c.Members)}
			seen := map[string]bool{}
			for _, seed := range c.Seeds {
				if seed < 0 || seed >= len(result.Roots) {
					return Batch{}, p, ErrInvalid
				}
				root := result.Roots[seed]
				if root.Seed != seed || root.Disposition != "ELIGIBLE" || chosen[root.Subject] != root.ExtentOccurrence {
					return Batch{}, p, ErrInvalid
				}
				task.Targets = append(task.Targets, fmt.Sprintf("seed:%d", seed))
				if !seen[root.Subject] {
					task.Roots = append(task.Roots, root.Subject)
					seen[root.Subject] = true
				}
			}
			community.Targets = clone(task.Targets)
			p.Communities = append(p.Communities, community)
			if c.DescriptionEligible {
				if len(task.Roots) == 0 {
					return Batch{}, p, ErrInvalid
				}
				sort.Strings(task.Roots)
				add(task)
			}
		}
	}
	// Base metadata is taskless; effectiveReference installs the independently
	// recomputed selector/member bindings. Every original seed remains in detail.
	b := Batch{Reference: ref, Structure: &StructuralEvidence{Qualification: referenceQualification, Gaps: []string{"Capture observations and numerical membership are provisional; unavailable is not empty or complete."}}, Coverage: SourceCoverage{Run: "sha256:" + result.Capture.ID, Plan: "sha256:" + result.Capture.ID, Denominator: "capture plan query seeds, including duplicates and unresolved seeds", PlanMembers: len(result.Roots)}}
	return b, p, nil
}

func (r *referenceReader) captureBody(m ReferenceMember) (string, error) {
	return r.captureBodyRequired(m, nil)
}

func (r *referenceReader) captureBodyRequired(m ReferenceMember, required []census.CaptureRequiredOccurrence) (string, error) {
	if m.Status == "UNAVAILABLE" {
		return "", nil
	}
	if m.Occurrence == "" || m.Provenance == nil || m.Source == nil {
		return "", ErrInvalid
	}
	deps := census.Dependencies{Artifacts: r.deps.Artifacts, Objects: r.deps.Objects}
	var symbol census.CaptureSymbol
	var source census.CaptureSourceRange
	var err error
	if len(required) > 0 {
		if r.bodyScope == nil {
			return "", ErrInvalid
		}
		symbol, source, err = census.ReadCaptureOccurrenceReferenceForInventoryRequiredSet(withoutInventoryReadScope(r.ctx), r.capture.Capture, deps, census.CaptureRequiredOccurrence{Occurrence: m.Occurrence, Support: m.Support}, required, r.bodyScope)
	} else if r.bodyScope != nil {
		symbol, source, err = census.ReadCaptureOccurrenceReferenceForInventoryRead(withoutInventoryReadScope(r.ctx), r.capture.Capture, deps, m.Occurrence, m.Support, r.bodyScope)
	} else if scope := inventoryReadScope(r.ctx); scope != nil {
		symbol, source, err = census.ReadCaptureOccurrenceReferenceForInventoryRead(withoutInventoryReadScope(r.ctx), r.capture.Capture, deps, m.Occurrence, m.Support, scope)
	} else {
		symbol, source, err = census.ReadCaptureOccurrenceReference(r.ctx, r.capture.Capture, deps, m.Occurrence, m.Support)
	}
	if err != nil {
		return "", err
	}
	if !reflect.DeepEqual(symbol, *m.Provenance) || symbol.Range == nil || m.URI != symbol.URI || m.PositionEncoding != symbol.Encoding || m.Range != (graph.Range{Start: graph.Position(symbol.Range.Start), End: graph.Position(symbol.Range.End)}) || source.Source.Digest != m.Source.Digest || source.Source.ByteLength != m.Source.ByteLength {
		return "", ErrInvalid
	}
	if err := r.ctx.Err(); err != nil {
		return "", err
	}
	r.verified[m.URI] = true
	return source.Text, nil
}
