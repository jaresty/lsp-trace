package inventory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	dr "lsp-trace/internal/describerequest"
	reading "lsp-trace/internal/inventoryreading"
	rc "lsp-trace/internal/retainedcontext"
)

// RetainedInput is supplied by acquisition, not resolved from storage names or
// source URIs. These exact original bytes are saved in the run snapshot. Manifest
// must equal Evidence.Trace; shared bytes and the ordered index must match it.
// Verification establishes correspondence, not custody or semantic acceptance.
type RetainedInput struct{ Manifest, SharedContext, SharedIndex []byte }

func retainedInput(e Evidence) (m rc.RetainedWorkspaceRootManifestV3, s rc.RetainedWorkspaceSharedContextV3, instructions string, err error) {
	fail := func(cause error) (rc.RetainedWorkspaceRootManifestV3, rc.RetainedWorkspaceSharedContextV3, string, error) {
		return m, s, "", fmt.Errorf("%w: retained input: %v", ErrInvalid, cause)
	}
	format := dr.FormatRetainedWorkspaceReferenceRequest
	switch e.Request.Lineage.AlternativeID {
	case "RETAINED_WORKSPACE_REFERENCE_V3":
		instructions = dr.VariantEPromptPrefix + dr.RetainedReferenceInstructions
	case dr.RetainedDescribeContractV4:
		instructions = dr.VariantEPromptPrefix + dr.RetainedReferenceInstructionsV4
		if e.Request.Envelope.DeadlineMS == 0 {
			instructions = dr.VariantEPromptPrefix + dr.RetainedReferenceInstructionsUntimed
		}
		format = dr.FormatRetainedWorkspaceReferenceRequestV4
	default:
		return m, s, "", ErrUnsupported
	}
	in := e.Retained
	if in == nil || !bytes.Equal(in.Manifest, e.Trace) || json.Unmarshal(in.Manifest, &m) != nil {
		return fail(ErrInvalid)
	}
	if m.Version != rc.RetainedWorkspaceManifestVersionV3 || m.SourceVersion != rc.RetainedWorkspaceStageVersionV3 {
		return m, s, "", ErrUnsupported
	}
	m, err = rc.ValidateRetainedWorkspaceManifestV3(in.Manifest, e.Unit, m.RunID, m.LeadID)
	if err != nil {
		return fail(err)
	}
	original, err := format(e.Unit, in.Manifest, e.Request.Envelope.DeadlineMS, 1<<20)
	if e.Request.Lineage.AlternativeID == dr.RetainedDescribeContractV4 && e.Request.Envelope.DeadlineMS == 0 {
		original, err = dr.FormatRetainedWorkspaceReferenceRequestV4Unbounded(e.Unit, in.Manifest)
	}
	if err != nil || !reflect.DeepEqual(original, e.Request) {
		return fail(ErrInvalid)
	}
	index, err := rc.ValidateRetainedWorkspaceIndexV3(in.SharedIndex, m)
	if err != nil {
		return fail(err)
	}
	s, err = reading.VerifyShared(in.SharedContext, m)
	if err != nil {
		return fail(err)
	}
	// The index's ordered chunk identities bind the actual supplied context, not
	// merely its length. No chunk files or legacy ownership checks are required.
	at := 0
	for _, chunk := range index.Chunks {
		if chunk.Bytes > len(in.SharedContext)-at || digest(in.SharedContext[at:at+chunk.Bytes]) != "sha256:"+chunk.ID {
			return fail(ErrInvalid)
		}
		at += chunk.Bytes
	}
	if at != len(in.SharedContext) {
		return fail(ErrInvalid)
	}
	return m, s, instructions, nil
}

const retainedCoverage = "Only delivered parts have been shown; unselected members and undelivered parts remain unread. Read complete root and manifest plus every claim-critical selected body and member-info; request additional sections when needed. Integrity is not reading or comprehension. Source is ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Native members are retained context, not feature identity or additional assignments. Status is the original retained status: a zero-length body does not imply unavailable source. Original request transport and bound raw inputs remain explicitly available through AdditionalReading."

func retainedSections(e Evidence, q PacketRequest) (string, []string, []reading.Section, string, error) {
	m, s, instructions, err := retainedInput(e)
	if err != nil {
		return "", nil, nil, "", err
	}
	ids := make([]string, 0, len(s.Members))
	for _, member := range s.Members {
		ids = append(ids, member.NodeID)
	}
	selected := q.Members
	if selected == nil {
		selected = []string{}
	}
	sections, err := reading.Assemble(selected, q.Sections, func(sel reading.Selection) (reading.Section, error) {
		var content, path, status, id string
		var err error
		switch sel.Section {
		case "shared-context", "shared-index":
			if sel.MemberID != "-" {
				return reading.Section{}, ErrInvalid
			}
			raw := e.Retained.SharedContext
			if sel.Section == "shared-index" {
				raw = e.Retained.SharedIndex
			}
			return reading.Section{Section: sel.Section, MemberID: m.Root.NodeID, ContentPath: "Retained." + sel.Section, Status: "COMPLETE", Content: raw}, nil
		case "dependencies":
			if sel.MemberID != "-" {
				return reading.Section{}, ErrInvalid
			}
			content, path, status, id, err = reading.RetainedDependencies(m, s, "Target.Operations values are [Section, MemberID] for PacketRequest.Sections on this exact Task. Read both member and member-info; no source or semantic completeness is inferred.", func(id string) map[string][]string {
				return map[string][]string{"record_member": {"member", id}, "record_member_info": {"member-info", id}}
			})
			path = strings.Replace(path, "read argv", "read selections", 1)
		default:
			if err = reading.RetainedSelection(sel.Section, sel.MemberID); err != nil {
				return reading.Section{}, err
			}
			content, path, status, id, err = reading.RetainedContent(m, s, sel.Section, sel.MemberID)
		}
		return reading.Section{Section: sel.Section, MemberID: id, ContentPath: path, Status: status, Content: []byte(content)}, err
	})
	if err != nil {
		return "", nil, nil, "", fmt.Errorf("%w: retained selection: %v", ErrInvalid, err)
	}
	return m.Root.NodeID, ids, sections, instructions, nil
}
