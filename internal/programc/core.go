package programc

import (
	sha256 "crypto/sha256"
	binary "encoding/binary"
	hex "encoding/hex"
	fmt "fmt"
	community "gonum.org/v1/gonum/graph/community"
	lgraph "lsp-trace/internal/graph"
	graphkernel "lsp-trace/internal/graphkernel"
	manageddiagnostic "lsp-trace/internal/manageddiagnostic"
	programcadmission "lsp-trace/internal/programcadmission"
	"math/rand/v2"
	sort "sort"
)

const (
	ProfileID      = "calls-v1"
	ProfileDigest  = "sha256:f4fb309c6e849b5a8e6057f355b1db6ee3c53414c3c430b67be17f68fe9e97f9"
	MaxNodes       = 10000
	MaxOccurrences = 100000
	ClaimCeiling   = "Structural communities inherit the exact Graph Provenance V5 source claim ceiling; they do not establish runtime execution, feature identity, whole-source completeness, independent source confirmation, provider authentication, permission, or production authority."
	// The identity binds the approved API, pin and raw-gain numerical policy.
	GonumVersion      = "v0.17.1-0.20260426204603-69ca49f456a7"
	NumericalPolicyID = "UPSTREAM_DIRECTED_SINGLE_LAYER_UNIT_ALL_FALSE_RAW_GAIN_V1"
	AlgorithmVersion  = GonumVersion + ";" + NumericalPolicyID
	AlgorithmID       = "gonum.org/v1/gonum/graph/community.LeidenMultiplex@" + GonumVersion + ";single-directed-unit-layer;all=false;raw-gain-tol-1e-14;policy-v1"
	algorithm         = AlgorithmID
)

type FailureCode string

const (
	CodeInvalidProvenance FailureCode = "INVALID_PROVENANCE"
	CodeInvalidCalls      FailureCode = "INVALID_CALLS"
	CodeResourceLimit     FailureCode = "RESOURCE_LIMIT"
	CodeComputation       FailureCode = "COMPUTATION_FAILED"
)

type Failure struct {
	Code    FailureCode
	Message string
}

func (f *Failure) Error() string { return string(f.Code) + ": " + f.Message }

type Pair struct{ From, To int64 }

type Occurrence struct {
	Identity, RelationID, Provider, ProviderVersion, Language string
	From, To                                                  int64
	CallSite                                                  lgraph.Range
	Weight                                                    float64
}

type Projection struct {
	NodeIdentities  []string
	NodeIDs         map[string]int64
	Occurrences     []Occurrence
	PairWeights     map[Pair]float64
	Source          SourceBinding
	CompositeSource programcadmission.CompositeSourceBinding
}

type Community struct{ Members []string }

type Outcome struct {
	Outcome, ProfileID, ProfileDigest, Algorithm, LogicalDigest, ClaimCeiling string
	Resolution                                                                float64
	Seed                                                                      uint64
	Communities                                                               []Community
	Projection                                                                Projection
	Source                                                                    SourceBinding
	CompositeSource                                                           programcadmission.CompositeSourceBinding
}

// SemanticReceipt identifies the validated native Graph V5 semantic commitment.
type SemanticReceipt struct {
	ReceiptVersion, SemanticCommitmentDigest, DigestScope string
}

// SourceCompleteness retains the native graph's validated completeness ceiling.
type SourceCompleteness struct {
	TraversalComplete   bool
	SourceGraphComplete string
	CompletenessScope   string
	Truncated           bool
}

// SourceBinding is the immutable admission record for a Program C projection.
// Graph Provenance V5 has no graph-wide custody or separate qualification field:
// CustodyAvailable and QualificationIdentityAvailable therefore remain false.
// CallEvidenceClass and CallEvidenceRole are evidence labels, not custody.
type SourceBinding struct {
	inputBytes, graphV5Bytes                                 []byte
	sensitivity                                              lgraph.SensitivityPolicy
	replayManifest                                           lgraph.ReplayInputManifest
	semantics                                                lgraph.EvidenceSemantics
	admissionReceipt                                         lgraph.EvidenceReceipt
	bundleIdentity                                           lgraph.BundleIdentity
	InputLength, GraphV5Length                               int
	InputSHA256, GraphV5SHA256                               string
	EnvelopeSchemaVersion, GraphSchemaID, GraphSchemaVersion string
	EnvelopeSchemaID                                         string
	EnvelopeSchemaIDAvailable                                bool
	SessionID                                                string
	Generation                                               uint64
	ExecutionBundleID                                        string
	SemanticReceipt                                          SemanticReceipt
	DiagnosticsStatus                                        manageddiagnostic.QueryStatus
	DiagnosticsOmittedRecords, DiagnosticsEvictedRecords     uint64
	Completeness                                             SourceCompleteness
	CustodyAvailable, QualificationIdentityAvailable         bool
	CustodyClass, CallEvidenceClass, CallEvidenceRole        string
}

func (s SourceBinding) InputBytes() []byte { return append([]byte(nil), s.inputBytes...) }

func partitionMathWitnessAtResolution(p Projection, seed uint64, resolution float64, witness *[]graphkernel.Arc) (PartitionMathPrivate, *Failure) {
	outcome := "COMPLETE"
	canonical := make([]Community, 0, len(p.NodeIdentities))
	seen := make(map[string]bool, len(p.NodeIdentities))
	if len(p.Occurrences) == 0 {
		outcome = "EMPTY"
	} else {
		g, err := projectionGraph(p)
		if err != nil {
			return PartitionMathPrivate{}, &Failure{Code: CodeComputation, Message: err.Error()}
		}
		// No contributing weight means singleton numerical coverage, not invented
		// epsilon edges. Original occurrences remain untouched in the projection.
		positive := false
		for _, weight := range p.PairWeights {
			if weight > 0 {
				positive = true
				break
			}
		}
		if positive {
			layers, err := community.NewDirectedLayers(g)
			if err != nil {
				return PartitionMathPrivate{}, &Failure{Code: CodeComputation, Message: err.Error()}
			}
			var reduced community.ReducedMultiplex
			func() {
				defer func() {
					if recover() != nil {
						reduced = nil
					}
				}()
				if witness != nil {
					ids := g.NodeIdentities()
					ns := g.Nodes()
					for ns.Next() {
						from := ns.Node().ID()
						neighbors := g.From(from)
						for neighbors.Next() {
							to := neighbors.Node().ID()
							weight, _ := g.Weight(from, to)
							*witness = append(*witness, graphkernel.Arc{From: ids[from], To: ids[to], Weight: weight})
						}
					}
				}
				reduced = community.LeidenMultiplex(layers, []float64{1}, []float64{resolution}, false, rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
			}()
			if reduced == nil {
				return PartitionMathPrivate{}, &Failure{Code: CodeComputation, Message: "Gonum Leiden computation failed"}
			}
			for _, members := range reduced.Communities() {
				if len(members) == 0 {
					continue
				}
				c := Community{Members: make([]string, 0, len(members))}
				for _, n := range members {
					id := n.ID()
					if id < 0 || int(id) >= len(p.NodeIdentities) || seen[p.NodeIdentities[id]] {
						return PartitionMathPrivate{}, &Failure{Code: CodeComputation, Message: "Gonum Leiden returned invalid partition"}
					}
					member := p.NodeIdentities[id]
					seen[member] = true
					c.Members = append(c.Members, member)
				}
				sort.Strings(c.Members)
				canonical = append(canonical, c)
			}
		}
	}
	for _, id := range p.NodeIdentities {
		if !seen[id] {
			canonical = append(canonical, Community{Members: []string{id}})
		}
	}
	sort.Slice(canonical, func(i, j int) bool { return compareStrings(canonical[i].Members, canonical[j].Members) < 0 })
	return PartitionMathPrivate{Outcome: outcome, Algorithm: algorithm, Resolution: resolution, Seed: seed, Communities: canonical, LogicalDigest: logicalDigest(canonical)}, nil
}

func logicalDigest(c []Community) string {
	h := sha256.New()
	h.Write([]byte("lsp-trace:program-c:canonical-communities:v1\x00"))
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(c)))
	h.Write(size[:])
	for _, community := range c {
		binary.BigEndian.PutUint64(size[:], uint64(len(community.Members)))
		h.Write(size[:])
		for _, member := range community.Members {
			binary.BigEndian.PutUint64(size[:], uint64(len(member)))
			h.Write(size[:])
			h.Write([]byte(member))
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func compareStrings(a, b []string) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

func projectionGraph(p Projection) (*graphkernel.DirectedWeighted, error) {
	arcs := make([]graphkernel.Arc, 0, len(p.PairWeights))
	for pair, weight := range p.PairWeights {
		if pair.From < 0 || pair.To < 0 || int(pair.From) >= len(p.NodeIdentities) || int(pair.To) >= len(p.NodeIdentities) {
			return nil, fmt.Errorf("projection arc endpoint missing")
		}
		// Zero numerical contribution is not an edge. Keep its original evidence
		// in p; the shared graph adapter continues to require positive arc weights.
		if weight == 0 {
			continue
		}
		arcs = append(arcs, graphkernel.Arc{
			From:   p.NodeIdentities[pair.From],
			To:     p.NodeIdentities[pair.To],
			Weight: weight,
		})
	}
	return graphkernel.NewDirectedWeighted(p.NodeIdentities, arcs)
}
