package programcpresentation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/groupingv5"
	"lsp-trace/internal/schema"
	sg "lsp-trace/internal/structuralgrouping"
	"reflect"
)

const MixedVersion = "lsp-trace.community-presentation.v2"

// MixedArtifact deliberately has no cross_community_calls slot. Typed relation
// dispositions and raw occurrence keys stay in the shared result. Evidence is
// the original envelope, including its mixed profile, not a graph-only rewrite.
type MixedArtifact struct {
	SchemaVersion      string      `json:"schema_version"`
	Authority          string      `json:"authority"`
	Disclaimer         string      `json:"disclaimer"`
	CrossSeedStability string      `json:"cross_seed_stability"`
	Result             sg.Document `json:"result"`
}

func handleMixed(ctx context.Context, r Request) (Artifact, error) {
	adapted, err := groupingv5.ProjectMixedV5GroupingInput(ctx, r.Input)
	if err != nil {
		return Artifact{}, err
	}
	result, err := sg.Compute(ctx, adapted.Input, "GRAPH_PROVENANCE_MIXED_V5", adapted.Envelope, sg.Parameters{Seed: r.Seed, Resolution: 1, PageRankTopK: r.PageRankTopK, HubTopK: r.HubTopK})
	if err != nil {
		return Artifact{}, err
	}
	return buildMixed(result), nil
}
func buildMixed(result sg.Result) Artifact {
	d := result.Document()
	a := Artifact{SchemaVersion: MixedVersion, Authority: Authority, Seed: d.Parameters.Seed, PartitionSHA256: d.Math.Partition.LogicalDigest, Outcome: d.Math.Partition.Outcome, Disclaimer: Disclaimer, CrossSeedStability: Stability, mixed: &MixedArtifact{MixedVersion, Authority, Disclaimer, Stability, d}, machineNodes: map[string]graph.Node{}}
	for _, n := range d.Input.Nodes {
		native := n.Node
		native.ID = n.ID
		a.machineNodes[n.ID] = native
	}
	return a
}
func validateMixed(m MixedArtifact) error { return validateMixedContext(context.Background(), m) }
func validateMixedContext(ctx context.Context, m MixedArtifact) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.SchemaVersion != MixedVersion || m.Authority != Authority || m.Disclaimer != Disclaimer || m.CrossSeedStability != Stability {
		return fmt.Errorf("mixed presentation constants")
	}
	if m.Result.Parameters.PageRankTopK < 1 || m.Result.Parameters.HubTopK < 1 {
		return fmt.Errorf("positive public boundary top-k required")
	}
	if m.Result.Parameters.Resolution != 1 {
		return fmt.Errorf("public presentation resolution must be explicit policy resolution 1")
	}
	a, err := groupingv5.ProjectMixedV5GroupingInput(ctx, m.Result.Evidence)
	if err != nil {
		return err
	}
	r, err := sg.Compute(ctx, a.Input, "GRAPH_PROVENANCE_MIXED_V5", a.Envelope, m.Result.Parameters)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(m.Result, r.Document()) {
		return fmt.Errorf("mixed presentation evidence/result mismatch")
	}
	return nil
}
func validateMixedJSON(ctx context.Context, raw []byte) error {
	if _, err := schema.ValidateFor(raw, schema.FamilyCommunityPresentation, "v2"); err != nil {
		return err
	}
	var m MixedArtifact
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return err
	}
	if d.Decode(&struct{}{}) != io.EOF {
		return fmt.Errorf("one presentation required")
	}
	return validateMixedContext(ctx, m)
}
func mixedText(w io.Writer, m MixedArtifact) error {
	d := m.Result
	fmt.Fprintf(w, "%s\n%s\n%s\nstatus: %s; authority: %d; accepted: %t; source: %s; completeness: %s; absence: %s\nevidence: %s\nseed: %d resolution: %g bounds(nodes/occurrences): %d/%d\n\nCOMMUNITIES\n", m.SchemaVersion, m.Disclaimer, m.CrossSeedStability, d.Status, d.Authority, d.Accepted, d.SourceCeiling, d.Completeness, d.Absence, d.EvidenceSHA256, d.Parameters.Seed, d.Parameters.Resolution, d.Parameters.MaxNodes, d.Parameters.MaxOccurrences)
	for _, c := range d.Math.Partition.Communities {
		fmt.Fprintf(w, "  %v\n", c.Members)
	}
	fmt.Fprintln(w, "\nTYPED RELATION OCCURRENCES (excluded evidence retained)")
	for _, r := range d.Input.Dispositions {
		fmt.Fprintf(w, "  %s %s -> %s %s request=%s entry=%d site=%d\n", r.Kind, r.From, r.To, r.Disposition, r.Key.ExecutionID, r.Key.EntryOrdinal, r.Key.SiteOrdinal)
	}
	fmt.Fprintf(w, "\nBOUNDARY %s\n", d.BoundaryStatus)
	if d.Boundary != nil {
		fmt.Fprintf(w, "PAGERANK %s; accounted relation units=%d\n", d.Boundary.PageRank.Status, d.Boundary.Accounting.AccountedOccurrences)
	}
	return nil
}
