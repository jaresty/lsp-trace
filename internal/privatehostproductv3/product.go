//go:build darwin || linux

// Package privatehostproductv3 supplies shared private host configuration,
// transport, and retained-publication checks. It does not run inference.
package privatehostproductv3

import (
	"encoding/json"
	"errors"

	pilot "lsp-trace/internal/censuslineagepilot"
	prep "lsp-trace/internal/privatedescribeprep"
)

const Profile = "PRIVATE_EXISTING_HOST_PAGED_INVENTORY_V3_1"
const Protocol = "PRIVATE_V3_OWN_AST_EVIDENCE_CAPSULE_1"

var ErrUnavailable = errors.New("UNAVAILABLE_PRIVATE_HOST_PRODUCT_V3")
var ErrInvalid = errors.New("INVALID_PRIVATE_HOST_PRODUCT_V3")
var ErrPaused = errors.New("PAUSED_BUDGET")
var ErrItemEvidence = errors.New("ITEM_EVIDENCE_BINDING_REFUSED")

type budgetBoundary struct {
	Resource        string
	Observed, Limit uint64
}

func (e *budgetBoundary) Error() string { return "PAUSED_BUDGET" }
func (e *budgetBoundary) Unwrap() error { return ErrPaused }

type EvidenceReference struct{ Family, Ref, InputID string }

// ApprovalSHA256 hashes this exact canonical Go JSON with ApprovalSHA256 empty.
// HumanReceiptSHA256 is a distinct caller observation, not authentication.
// All allowances are explicit. Config history may increase semantic allowance
// only through a new revision bound to the exact prior configuration digest.
type Config struct {
	Profile, Application, ScopeSHA256, ProducerConfigSHA256    string
	ApprovalSHA256, HumanReceiptSHA256, PreviousConfigSHA256   string
	AllowanceRevision                                          uint64
	RolePromptSHA256                                           [2]string
	Store                                                      string
	Requested, StartBatch                                      int
	Exchange                                                   pilot.PageCostPrivateV3
	Preparation                                                prep.Limits
	Seeds                                                      []uint64
	MaxCalls, MaxRequestBytes, MaxResponseBytes, MaxTotalBytes int
}

func ConfigDigest(c Config) string {
	c.ApprovalSHA256 = ""
	b, _ := json.Marshal(c)
	return pilot.Digest(b)
}
func ValidateConfig(c Config) error {
	if c.RolePromptSHA256 != [2]string{PromptDigest("interpreter"), PromptDigest("reviewer")} {
		return ErrInvalid
	}
	l := c.Preparation
	if l.MaxTargets <= 0 || l.MaxTargets > 64 || l.MaxPartBytes < 2048 || l.MaxPartBytes > 2<<20 || l.MaxTotalBytes < l.MaxPartBytes || l.MaxTotalBytes > 8<<20 || l.MaxParts <= 0 || l.MaxParts > 256 || l.MaxSourceBytes <= 0 || l.MaxSourceBytes > 2<<20 {
		return ErrInvalid
	}
	if c.Profile != Profile || c.Application == "" || c.ScopeSHA256 == "" || c.ProducerConfigSHA256 == "" || c.ApprovalSHA256 != ConfigDigest(c) || c.AllowanceRevision == 0 || c.Requested < 1 || c.StartBatch < 0 || c.StartBatch > c.Requested || len(c.Seeds) < 2 || c.MaxCalls < 1 || c.MaxRequestBytes < 1 || c.MaxRequestBytes > 1<<20 || c.MaxResponseBytes < 1 || c.MaxResponseBytes > 64<<10 || c.MaxTotalBytes < 1 || c.MaxTotalBytes > 64<<20 || c.Exchange.LogicalBytes == 0 || c.Exchange.ReadHashBytes == 0 || c.Exchange.WriteBytes == 0 || c.Exchange.Work == 0 {
		return ErrInvalid
	}
	return nil
}

type Task struct {
	Application, ConfigSHA256, ScopeSHA256         string
	Revision                                       uint64
	MaxRequestBytes, MaxResponseBytes              int
	Protocol, Role, InputID, Target, RequestDigest string
	Sequence                                       uint64
	Attempt, Predecessor                           string
	InputFamily, PreparedSHA256, CheckpointSHA256  string
	OriginalRawReferences                          [4]string
	// Body is the complete own AST body, not the original raw graph. Raw originals
	// stay byte-exact in paired page retention. No statement claims they were read.
	Body, OwnBodySHA256 string
	StructuralFacts     string
	Proposal            *Response `json:",omitempty"`
}
type Response struct {
	Protocol, RequestDigest, Label, Explanation, Alternative, RejectionCondition, Quote string
	Start, End                                                                          int
	Supported                                                                           bool
}
type TargetGap struct{ Target, Phase, Class string }

type Candidate struct {
	ID, InputID, Target, Status, WorkingLabel, Explanation string
	Revision                                               int
	Predecessors                                           []string
	InventoryStateDelta                                    string
	EvidenceRefs                                           []string
	Evidence                                               []EvidenceReference
	Alternatives, Gaps                                     []string
	RejectionCondition, Quote                              string
	QuoteStart, QuoteEnd                                   int
}
type Failure struct {
	Phase, Class, Resource string
	Observed, Limit        uint64
	ExactOriginalError     string
}
type Spend struct {
	Calls, RequestBytes, ResponseBytes int
	PolicyReservation                  pilot.PageCostPrivateV3
	Excluded                           []string
}
type Lifecycle struct {
	OriginalStopCalls, OriginalJoinCalls      int
	InnerGraceful, OuterOriginalProcessWaited bool
	RoleCleanup                               string
}

// AdmissionObservation is report DATA, never an owner or a validation seal.
// UNKNOWN means no successful current check is asserted, even if some earlier
// admission steps completed before a later refusal.
type AdmissionObservation struct {
	CurrentValidation, LedgerValidation, SourceValidation string
	Coverage, Counts, LedgerObservation, ResourceCounts   string
	PriorMachinePaths, PriorHumanPaths                    [2]string
	PriorPublicationValidation                            string `json:",omitempty"`
	UnadmittedPublications                                bool   `json:",omitempty"`
}

type Report struct {
	Schema, Profile, Status, Application, ConfigSHA256    string
	Authority                                             uint8
	Accepted                                              bool
	FeatureIdentity, SourceCompleteness, AbsenceInference string
	Requested, Completed, Gaps, Pending                   int
	Candidates                                            []Candidate
	Unassigned                                            []string
	NavigationHypotheses                                  []string
	TargetGaps                                            []TargetGap
	Spend                                                 Spend
	Failure                                               *Failure `json:",omitempty"`
	FirstFailure                                          *Failure `json:",omitempty"`
	CheckpointSHA256, LedgerTip                           string
	LedgerGeneration                                      uint64
	Resume                                                string
	MachinePaths, HumanPaths                              [2]string
	ReportRevision                                        int
	NextBatch                                             int
	Lifecycle                                             Lifecycle
	Admission                                             *AdmissionObservation `json:",omitempty"`
}
type ownBody struct{ Target, NodeID, SourceURI, OwnBodySHA256, Body string }

type preparedObservation struct {
	Batch               int
	InputID, Checkpoint string
	References          [3]string
	RawReferences       [4]string
	Bodies              []ownBody
}
type progress struct {
	Config                             Config
	Calls, RequestBytes, ResponseBytes int
	Candidates                         []Candidate
	Observations                       []preparedObservation
	CompletedBatches                   int
	LastCheckpoint                     []byte
	LastStatus                         string
	Inflight                           bool
}

func mustJSON(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil {
		panic("private concrete DTO serialization")
	}
	return b
}
