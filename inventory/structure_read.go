package inventory

import (
	"encoding/json"
	"lsp-trace/census"
	"lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/structure"
)

// StructureRequest reads real partition rows, not inferred features. Community
// optionally restricts roots/members to one exact community. Detail/evidence
// selects exact readable JSON parts; all parts and shared occurrences must be read.
type StructureRequest struct {
	Kind      string // communities (default), roots, members, detail, evidence
	Community string
	Page      PageRequest
}

func (r *referenceReader) structurePage(q StructureRequest) (*StructuralEvidence, *PageInfo, error) {
	if q.Kind == "" {
		q.Kind = "communities"
	}
	switch q.Kind {
	case "communities", "roots", "members", "detail", "evidence":
	default:
		return nil, nil, ErrInvalid
	}
	if q.Page.Size < 0 {
		return nil, nil, ErrInvalid
	}
	p := r.partition
	if p == nil && q.Kind != "evidence" {
		return nil, nil, ErrInvalid
	}
	acquisition := ""
	if q.Kind == "evidence" {
		if r.ref == nil || r.capture == nil || !r.ref.Acquisition.Valid() {
			return nil, nil, ErrInvalid
		}
		acquisition = "sha256:" + r.ref.Acquisition.ID
	}
	if q.Community != "" && q.Kind != "roots" && q.Kind != "members" {
		return nil, nil, ErrInvalid
	}
	selected := map[string]bool{}
	if q.Community != "" {
		found := false
		for _, c := range p.Communities {
			if c.ID == q.Community {
				found = true
				for _, id := range c.Members {
					selected[id] = true
				}
			}
		}
		if !found {
			return nil, nil, ErrInvalid
		}
	}
	out := &StructuralEvidence{Kind: q.Kind, Qualification: referenceQualification, Capture: &r.capture.Capture}
	if p != nil {
		out.Detail = p.Detail
		if p.Mode == "communities" {
			out.Partition = p.StructureSHA256
		}
	}
	var raw []byte
	var err error
	switch q.Kind {
	case "communities":
		all, e := r.structure(nil)
		if e != nil {
			return nil, nil, e
		}
		out.Communities = all.Communities
	case "roots":
		for _, root := range p.CaptureRoots {
			if q.Community == "" || selected[root.Subject] {
				out.CaptureRoots = append(out.CaptureRoots, root)
			}
		}
	case "members":
		for _, member := range p.Members {
			if q.Community == "" || selected[member.ID] {
				out.Members = append(out.Members, member)
			}
		}
	case "detail":
		if p.Detail == nil {
			return nil, nil, ErrInvalid
		}
		raw, err = publication.ReadObjectExactContext(r.ctx, r.deps.Artifacts, partitionDetailPrefix, *p.Detail)
	case "evidence":
		// Explicit only. Never implicitly hydrate the acquisition in Structure.
		native, e := census.InspectCaptureReference(r.ctx, r.capture.Capture, census.Dependencies{Artifacts: r.deps.Artifacts, Objects: r.deps.Objects})
		if e != nil {
			return nil, nil, e
		}
		raw, err = json.Marshal(native)
		if err == nil {
			raw, err = readablejson.Build(r.ctx, raw)
		}
	default:
		return nil, nil, ErrInvalid
	}
	if err != nil {
		return nil, nil, err
	}
	// Numerical partition identity is intentionally absent for subjects. Every
	// cursor must nevertheless bind the exact capture, retained detail and request.
	// Page size is navigation and does not participate in this identity.
	selector, _ := json.Marshal(struct {
		Partition, Acquisition, Kind, Community string
		Capture                                 census.Reference
		Detail                                  *publication.StoredObject
		Request                                 structure.CaptureRequest
		Result                                  sourceobject.Identity
	}{out.Partition, acquisition, q.Kind, q.Community, r.capture.Capture, out.Detail, r.capture.Request, r.capture.Revision})
	revision := digest(selector)
	total := len(out.Communities) + len(out.CaptureRoots) + len(out.Members)
	var chunks [][]byte
	if raw != nil {
		chunks, err = inventoryreading.Split(raw, 16384, 1000)
		if err != nil {
			return nil, nil, err
		}
		total = len(chunks)
		revision = digest(append(selector, []byte(digest(raw))...))
	}
	start, end, page, err := pageWindow(q.Page, "structure", revision, total)
	if err != nil {
		return nil, nil, err
	}
	switch q.Kind {
	case "communities":
		out.Communities = out.Communities[start:end]
	case "roots":
		out.CaptureRoots = out.CaptureRoots[start:end]
	case "members":
		out.Members = out.Members[start:end]
	default:
		offset := 0
		sum := digest(raw)
		for i, chunk := range chunks {
			if i >= start && i < end {
				out.Parts = append(out.Parts, PacketPart{Section: q.Kind, ContentPath: "explicit retained " + q.Kind, Status: "COMPLETE", SHA256: sum, Offset: offset, Total: len(raw), Content: chunk})
			}
			offset += len(chunk)
		}
	}
	return out, page, nil
}
