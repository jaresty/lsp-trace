//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

const RecordsVersionV1 = "lsp-trace.census-records.v1"

// RecordBinding is stable across other records' commits. It is identity, not
// transition authority: SubmitRecord additionally requires the current TaskID.
type RecordBinding struct {
	Version string
	RunID   string
	Index   int
	LeadID  string
	SHA256  string
	Bytes   int
}

func (b RecordBinding) valid() bool {
	return b.Version == RecordsVersionV1 && validDurableID(b.RunID) && b.Index >= 0 && b.LeadID != "" && strings.HasPrefix(b.SHA256, "sha256:") && (publication.StoredObject{ID: strings.TrimPrefix(b.SHA256, "sha256:"), Bytes: b.Bytes}).Valid()
}
func recordBinding(v durableInventoryState, index int) RecordBinding {
	ref := v.Prepared[index]
	return RecordBinding{RecordsVersionV1, v.RunID, index, v.Report.Census[index].ID, "sha256:" + ref.ID, ref.Bytes}
}

type RecordWork struct {
	RevisionFeedback  *DescriptionReviewDecision `json:",omitempty"`
	RejectedCandidate *DescriptionCandidate      `json:",omitempty"`
	Index             int
	LeadID            string
	Status            string
	Binding           RecordBinding
	Description       *publication.StoredObject `json:",omitempty"`
	Operations        map[string][]string       `json:",omitempty"`
}
type WorkManifest struct {
	ClaimedRecord *RecordBinding `json:",omitempty"`
	Version       string
	Task          DurableTask
	Records       []RecordWork
}
type RecordEvidencePacket struct {
	Binding  RecordBinding
	Evidence json.RawMessage
}

// Private test-only boundary observations are keyed by the disposable root,
// rather than only by context, so a lost caller context remains observable.
// Production leaves this registry empty. A test may stop before the actual I/O.
var inventoryHeadReadObservers sync.Map // root path -> func(context.Context, int64) error

func observeInventoryHeadRead(ctx context.Context, root string, limit int64) error {
	if hook, ok := inventoryHeadReadObservers.Load(root); ok {
		return hook.(func(context.Context, int64) error)(ctx, limit)
	}
	return nil
}

// Every head passes decodeInventoryHead -> strictInventory -> DecodeNativeV3,
// whose raw JSON ceiling is 8 MiB. Enforce that pre-existing acceptance ceiling
// before reading; ordinary heads larger than the recovery limit remain supported.
const inventoryHeadJSONLimit int64 = 8 << 20

// Read the observed current head length through the official verified reader.
// A concurrent replacement may fail this read; callers never silently rebase.
func (s DurableStore) readInventoryHeadBytes(ctx context.Context, run string) ([]byte, error) {
	return s.readInventoryHeadBytesBounded(ctx, run, inventoryHeadJSONLimit)
}
func (s DurableStore) readInventoryHeadBytesBounded(ctx context.Context, run string, limit int64) ([]byte, error) {
	if !validDurableID(run) || limit <= 0 || limit > inventoryHeadJSONLimit {
		return nil, ErrDurableInventory
	}
	if ctx == nil || s.Root == nil {
		return nil, ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if e := s.Root.ValidatePrivate(); e != nil {
		return nil, e
	}
	name := inventoryHeadName(run)
	info, e := os.Lstat(filepath.Join(s.Root.Path(), name))
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if e := observeInventoryHeadRead(ctx, s.Root.Path(), info.Size()); e != nil {
		return nil, e
	}
	return publication.ReadVerifiedBoundFileCheckedContext(ctx, s.Root, name, info.Size())
}

// readRecordObject uses the official context-aware verified store reader and
// checks the content-addressed reference as ReadObject does. The trusted exact
// stored length bounds each read; there is no whole-census export ceiling.
func (s DurableStore) readRecordObject(ctx context.Context, prefix string, ref publication.StoredObject) ([]byte, error) {
	if ctx == nil || !ref.Valid() {
		return nil, ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, s.Root, prefix+ref.ID+".json", int64(ref.Bytes))
	if e != nil {
		return nil, e
	}
	if len(raw) != ref.Bytes || cat.NativeDigestV3(raw) != "sha256:"+ref.ID {
		return nil, ErrDurableInventory
	}
	return raw, ctx.Err()
}
func contextDeadline(ctx context.Context) time.Time { end, _ := ctx.Deadline(); return end }

func (s DurableStore) recordSnapshot(ctx context.Context, h durableInventoryHead) (durableInventoryState, error) {
	var zero durableInventoryState
	if ctx == nil || h.RecordsVersion != RecordsVersionV1 {
		return zero, ErrDurableInventory
	}
	original := h
	// The selection is installed only by the authenticated claim CAS. It is not
	// part of the preceding READY acceptance. Uncertain claims remain read-only.
	if original.Status == "CLAIMED" {
		original.ClaimedRecord = nil
	}
	if e := s.accepted(original); e != nil {
		return zero, e
	}
	b, e := cat.NewObservationalCallerBudgetV3(contextDeadline(ctx), 0)
	if e != nil {
		return zero, e
	}
	v, e := s.state(ctx, h, b)
	if e != nil {
		return zero, e
	}
	return v, nil
}
func (s DurableStore) recordState(ctx context.Context, h durableInventoryHead, binding RecordBinding, pending bool) (durableInventoryState, error) {
	var zero durableInventoryState
	if !binding.valid() || binding.RunID != h.RunID || pending && (h.Status != "READY" || h.Phase != "Describe") {
		return zero, ErrDurableInventory
	}
	v, e := s.recordSnapshot(ctx, h)
	if e != nil {
		return zero, e
	}
	if binding.Index >= len(v.Prepared) || binding != recordBinding(v, binding.Index) || pending && v.Report.Dispositions[binding.Index].Status != "PREPARED" {
		return zero, ErrDurableInventory
	}
	return v, nil
}
func (s DurableStore) Work(ctx context.Context, run string) (WorkManifest, error) {
	var out WorkManifest
	h, _, e := s.headContext(ctx, run)
	if e != nil {
		return out, e
	}
	v, e := s.recordSnapshot(ctx, h)
	if e != nil {
		return out, e
	}
	task, e := s.taskFromHead(ctx, h, "")
	if e != nil {
		return out, e
	}
	out = WorkManifest{ClaimedRecord: h.ClaimedRecord, Version: RecordsVersionV1, Task: task, Records: make([]RecordWork, len(v.Prepared))}
	completed := 0
	for i, ref := range v.Prepared {
		if e = ctx.Err(); e != nil {
			return WorkManifest{}, e
		}
		r := RecordWork{Index: i, LeadID: v.Report.Census[i].ID, Status: v.Report.Dispositions[i].Status}
		if ref.Valid() {
			r.Binding = recordBinding(v, i)
			if r.Status == "PREPARED" {
				r.Status = "PENDING"
			} else {
				r.Status = "COMPLETED"
				d := v.Descriptions[completed]
				r.Description = &d
				completed++
			}
			if h.exactDescriptionReview() {
				if h.DescriptionCandidate != nil && h.DescriptionCandidate.Binding.Index == i {
					r.Status = "AWAITING_REVIEW"
				}
				for _, feedback := range v.DescriptionFeedback {
					if feedback.Binding.Index == i {
						copy := feedback
						r.RevisionFeedback = &copy
						break
					}
				}
			}
			r.Operations = map[string][]string{"record_packet": {"lsp-trace", "census", "durable", "record-packet", run, strconv.Itoa(i)}}
			if r.Status == "PENDING" && task.Status == "PENDING" && h.Phase == "Describe" {
				if r.RevisionFeedback != nil {
					candidate, _, err := s.checkedRejectedCandidate(ctx, h, v, r.Binding, nil)
					if err != nil {
						return WorkManifest{}, err
					}
					r.RejectedCandidate = &candidate
					r.Operations["read_rejected_candidate"] = []string{"lsp-trace", "census", "durable", "record-read", run, task.TaskID, "rejected-candidate", "OFFSET", "LIMIT"}
				}
				r.Operations["record_answer"] = []string{"lsp-trace", "census", "durable", "record-answer", run, task.TaskID}
			}
			if (task.Status == "PENDING" || task.Status == "PUBLISHED") && referenceReadPhase(h.Phase) {
				raw, err := s.readRecordObject(ctx, "inventory-evidence-", ref)
				if err != nil {
					return WorkManifest{}, err
				}
				var header struct{ Schema string }
				if json.Unmarshal(raw, &header) != nil {
					return WorkManifest{}, ErrDurableInventory
				}
				if h.usesRetainedDescribeV4() && !retainedDescribeEvidenceMatchesV4(h, header.Schema) {
					return WorkManifest{}, ErrDurableInventory
				}
				if header.Schema == sc.RetainedWorkspaceEvidenceVersionV3 || header.Schema == sc.RetainedWorkspaceEvidenceVersionV4 {
					if !retainedDescribeEvidenceMatchesV4(h, header.Schema) {
						return WorkManifest{}, ErrDurableInventory
					}
					if _, err = sc.ParseRetainedWorkspaceReferenceEvidence(raw, run, r.LeadID); err != nil {
						return WorkManifest{}, err
					}
					r.Operations["record_read"] = []string{"lsp-trace", "census", "durable", "record-read", run, task.TaskID, "shared-context", "OFFSET", "LIMIT"}
				}
			}
		}
		out.Records[i] = r
	}
	return out, nil
}
func (s DurableStore) RecordPacket(ctx context.Context, binding RecordBinding) (RecordEvidencePacket, error) {
	var out RecordEvidencePacket
	h, _, e := s.headContext(ctx, binding.RunID)
	if e != nil {
		return out, e
	}
	v, e := s.recordState(ctx, h, binding, false)
	if e != nil {
		return out, e
	}
	raw, e := s.readRecordObject(ctx, "inventory-evidence-", v.Prepared[binding.Index])
	if e != nil {
		return out, e
	}
	var identity struct{ Schema, RunID, LeadID string }
	if e = json.Unmarshal(raw, &identity); e != nil {
		return out, e
	}
	if identity.RunID != binding.RunID || identity.LeadID != binding.LeadID {
		return out, ErrDurableInventory
	}
	if h.usesRetainedDescribeV4() && !retainedDescribeEvidenceMatchesV4(h, identity.Schema) {
		return out, ErrDurableInventory
	}
	switch identity.Schema {
	case "lsp-trace.inventory-evidence.v1", "lsp-trace.inventory-evidence.v2", "lsp-trace.mixed-folder-describe.v1":
	case sc.RetainedWorkspaceEvidenceVersionV3, sc.RetainedWorkspaceEvidenceVersionV4:
		if !retainedDescribeEvidenceMatchesV4(h, identity.Schema) {
			return out, ErrDurableInventory
		}
		if _, e = sc.ParseRetainedWorkspaceReferenceEvidence(raw, binding.RunID, binding.LeadID); e != nil {
			return out, e
		}
	default:
		return out, ErrDurableInventory
	}
	return RecordEvidencePacket{Binding: binding, Evidence: raw}, ctx.Err()
}
func (s DurableStore) SubmitRecord(ctx context.Context, task string, binding RecordBinding, answer []byte) (DurableTask, error) {
	if ctx == nil {
		return DurableTask{}, ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return DurableTask{}, e
	}
	return s.submitRecordOrTask(ctx, binding.RunID, task, "interpreter", answer, &binding, nil)
}
func insertRecordCompletion(v *durableInventoryState, index int, ref publication.StoredObject) {
	at := sort.SearchInts(v.Completed, index)
	v.Completed = append(v.Completed, 0)
	copy(v.Completed[at+1:], v.Completed[at:])
	v.Completed[at] = index
	v.Descriptions = append(v.Descriptions, publication.StoredObject{})
	copy(v.Descriptions[at+1:], v.Descriptions[at:])
	v.Descriptions[at] = ref
}
func validateRecordCompletions(ctx context.Context, v durableInventoryState, b *sc.CallerBudgetV3) error {
	n := len(v.Prepared)
	if v.RecordsVersion != RecordsVersionV1 || !validDurableID(v.RunID) || len(v.Report.Census) != n || len(v.Report.Dispositions) != n || len(v.Completed) != len(v.Descriptions) || v.Report.SuccessfulDescriptions != len(v.Completed) || v.Cursor < 0 || v.Cursor > n {
		return ErrDurableInventory
	}
	if uint64(n) > (^uint64(0)-4096)/1024 {
		return ErrDurableInventory
	}
	if e := b.Reserve(ctx, uint64(n)*1024+4096); e != nil {
		return e
	}
	seen := make(map[string]bool, n)
	seenDescriptions := make(map[string]bool, len(v.Descriptions))
	count := 0
	first := n
	for i, d := range v.Report.Dispositions {
		if e := ctx.Err(); e != nil {
			return e
		}
		lead := v.Report.Census[i].ID
		if lead == "" || seen[lead] || d.LeadID != lead {
			return ErrDurableInventory
		}
		seen[lead] = true
		switch d.Status {
		case "DESCRIBED_UNMATCHED", "DESCRIBED_WITH_MEMBERSHIP":
			if !v.Prepared[i].Valid() || count >= len(v.Completed) || v.Completed[count] != i || !v.Descriptions[count].Valid() {
				return ErrDurableInventory
			}
			if seenDescriptions[v.Descriptions[count].ID] {
				return ErrDurableInventory
			}
			seenDescriptions[v.Descriptions[count].ID] = true
			count++
		case "PREPARED":
			if !v.Prepared[i].Valid() {
				return ErrDurableInventory
			}
			if first == n {
				first = i
			}
		case "UNTOUCHED", "OBSERVED_EMPTY", "UNAVAILABLE", "PREPARATION_FAILED":
			if v.Prepared[i] != (publication.StoredObject{}) {
				return ErrDurableInventory
			}
		default:
			return ErrDurableInventory
		}
	}
	if count != len(v.Completed) || first != v.Cursor {
		return ErrDurableInventory
	}
	return nil
}

// Preserve cancellation identity when returning errors from legacy helpers.
func recordError(ctx context.Context, e error) error {
	if ctx != nil && ctx.Err() != nil {
		return errors.Join(e, ctx.Err())
	}
	return e
}
