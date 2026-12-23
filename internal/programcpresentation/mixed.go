package programcpresentation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/groupingv5"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/schema"
	sg "lsp-trace/internal/structuralgrouping"
	"reflect"
)

const MixedVersion = "lsp-trace.native-community-presentation.v1"

// MixedArtifact deliberately has no cross_community_calls slot. Typed relation
// dispositions and raw occurrence keys stay in the shared result. Evidence is
// the exact persisted native record, not a graph-only rewrite or legacy carrier.
type MixedArtifact struct {
	SchemaVersion      string      `json:"schema_version"`
	Authority          string      `json:"authority"`
	Disclaimer         string      `json:"disclaimer"`
	CrossSeedStability string      `json:"cross_seed_stability"`
	Result             sg.Document `json:"result"`
}

func handleMixed(ctx context.Context, r Request) (Artifact, error) {
	adapted, err := groupingv5.ProjectNativeGroupingInput(ctx, r.ArtifactStore, r.Input)
	if err != nil {
		return Artifact{}, err
	}
	result, err := sg.Compute(ctx, adapted.Input, "NATIVE_ACQUISITION_RECORD_V1", adapted.Record, sg.Parameters{Seed: r.Seed, Resolution: 1, PageRankTopK: r.PageRankTopK, HubTopK: r.HubTopK})
	if err != nil {
		return Artifact{}, err
	}
	out := buildMixed(result)
	out.artifactStore = r.ArtifactStore
	return out, nil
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
func validateMixedContext(ctx context.Context, m MixedArtifact, roots ...*publication.Root) error {
	var root *publication.Root
	if len(roots) == 1 {
		root = roots[0]
	}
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
	a, err := groupingv5.ProjectNativeGroupingInput(ctx, root, m.Result.Evidence)
	if err != nil {
		return err
	}
	r, err := sg.Compute(ctx, a.Input, "NATIVE_ACQUISITION_RECORD_V1", a.Record, m.Result.Parameters)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(m.Result, r.Document()) {
		return fmt.Errorf("mixed presentation evidence/result mismatch")
	}
	return nil
}
func validateMixedJSON(ctx context.Context, raw []byte, roots ...*publication.Root) error {
	if _, err := schema.ValidateFor(raw, schema.FamilyNativeCommunity, "v1"); err != nil {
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
	return validateMixedContext(ctx, m, roots...)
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
