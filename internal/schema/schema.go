package schema

import (
	"embed"
	"fmt"
	"sort"
	"strings"

	"lsp-trace/internal/graph"
)

//go:embed schemas/*.json
var files embed.FS

const (
	FamilyReviewerRecoveryDiagnostic  = "reviewer-recovery-diagnostic"
	FamilyReviewerRecoveryBinding     = "reviewer-recovery-binding"
	FamilyGraph                       = "graph"
	FamilyInspect                     = "inspect"
	FamilyInspectAncillary            = "inspect-ancillary"
	FamilyFilter                      = "filter"
	FamilySourceManifest              = "source-manifest"
	FamilyTrustProvisioningReceipt    = "trust-provisioning-receipt"
	FamilySourceDenominator           = "source-denominator"
	FamilyOperationalCustody          = "operational-custody"
	FamilyGraphProvenance             = "graph-provenance"
	FamilyRetainedCalls               = "retained-calls"
	FamilyRetainedRelations           = "retained-relations"
	FamilyRetainedAvailability        = "native-retained-manifest"
	FamilyNativeAcquisition           = "native-acquisition-record"
	FamilyNativeCommunity             = "native-community-presentation"
	FamilyMixedSourceProjection       = "mixed-source-projection"
	FamilyGraphV5SourceSnapshot       = "graph-v5-source-snapshot"
	FamilyBoundedAnalysis             = "bounded-retained-analysis"
	FamilyBoundedMetrics              = "bounded-retained-metrics"
	FamilyBoundedRanking              = "bounded-retained-ranking"
	FamilyBoundedGraphV2              = "bounded-retained-graph-v2"
	FamilyBoundedAnalysisV2           = "bounded-retained-analysis-v2"
	FamilyBoundedMetricsV2            = "bounded-retained-metrics-v2"
	FamilyBoundedRankingV2            = "bounded-retained-ranking-v2"
	FamilyCommunity                   = "community"
	FamilyCommunityBoundary           = "community-boundary"
	FamilyCommunityInstability        = "community-instability"
	FamilyCommunityPresentation       = "community-presentation"
	FamilyTechnicalCommunityRegister  = "technical-community-register"
	FamilyPassageVerification         = "passage-verification"
	FamilyVCSSymbolChurn              = "vcs-symbol-churn-sidecar"
	FamilyCensusCapacityDiagnostic    = "census-capacity-diagnostic"
	FamilyCensusFeatureCatalog        = "census-feature-catalog-result"
	FamilyCensusRequestReceipt        = "census-request-receipt"
	FamilyCensusDiscoveryDiagnostic   = "census-discovery-diagnostic"
	FamilyCensusEnumerationPreflight  = "census-enumeration-preflight-result"
	FamilyCensusEnumerationDiagnostic = "census-enumeration-diagnostic"

	SourceDenominatorVersionV1 = "lsp-trace.source-denominator.v1"
)

var familyVersions = map[string]map[string]string{
	FamilyReviewerRecoveryDiagnostic:  {"v1": "lsp-trace.reviewer-recovery-diagnostic.v1", "v2": "lsp-trace.reviewer-recovery-diagnostic.v2"},
	FamilyReviewerRecoveryBinding:     {"v1": "lsp-trace.reviewer-recovery-binding.v1", "v2": "lsp-trace.reviewer-recovery-binding.v2", "v3": "lsp-trace.reviewer-recovery-binding.v3"},
	FamilyGraph:                       {"v1": graph.SchemaVersionV1, "v2": graph.SchemaVersionV2, "v3": graph.SchemaVersionV3, "v4": "lsp-trace.graph.v4", "v5": graph.SchemaVersionV5},
	FamilyInspect:                     {"v1": "lsp-trace.inspect.v1"},
	FamilyInspectAncillary:            {"v1": "lsp-trace.inspect-ancillary.v1"},
	FamilyFilter:                      {"v1": "lsp-trace.filter.v1"},
	FamilySourceManifest:              {"v1": "lsp-trace.source-manifest.v1"},
	FamilyTrustProvisioningReceipt:    {"v1": "lsp-trace.trust-provisioning-receipt.v1"},
	FamilySourceDenominator:           {"v1": SourceDenominatorVersionV1},
	FamilyOperationalCustody:          {"v1": "lsp-trace.operational-custody.v1"},
	FamilyGraphProvenance:             {"v1": "lsp-trace.graph-provenance.v1", "v2": "lsp-trace.graph-provenance.v2", "v3": "lsp-trace.graph-provenance.v3", "v4": "lsp-trace.graph-provenance.v4", "v5": "lsp-trace.graph-provenance.v5"},
	FamilyRetainedCalls:               {"v1": "lsp-trace.retained-calls.v1", "v2": "lsp-trace.retained-calls.v2"},
	FamilyRetainedRelations:           {"v1": "lsp-trace.retained-relations.v1"},
	FamilyRetainedAvailability:        {"v1": "lsp-trace.native-retained-manifest.v1"},
	FamilyNativeAcquisition:           {"v1": "lsp-trace.native-acquisition-record.v1"},
	FamilyNativeCommunity:             {"v1": "lsp-trace.native-community-presentation.v1"},
	FamilyMixedSourceProjection:       {"v1": "lsp-trace.mixed-source-projection.v1"},
	FamilyGraphV5SourceSnapshot:       {"v1": "lsp-trace.graph-v5-source-snapshot.v1", "v2": "lsp-trace.graph-v5-source-snapshot.v2", "v3": "lsp-trace.graph-v5-source-snapshot.v3", "v4": "lsp-trace.graph-v5-source-snapshot.v4", "v5": "lsp-trace.graph-v5-source-snapshot.v5", "v6": "lsp-trace.graph-v5-source-snapshot.v6"},
	FamilyBoundedAnalysis:             {"v1": "lsp-trace.bounded-retained-analysis.v1"},
	FamilyBoundedMetrics:              {"v1": "lsp-trace.bounded-retained-metrics.v1"},
	FamilyBoundedRanking:              {"v1": "lsp-trace.bounded-retained-ranking.v1"},
	FamilyBoundedGraphV2:              {"v2": "lsp-trace.normative-retained-graph.v1"},
	FamilyBoundedAnalysisV2:           {"v2": "lsp-trace.local-normative-analysis.v1", "local-v1": "lsp-trace.local-normative-analysis.v1"},
	FamilyBoundedMetricsV2:            {"v2": "lsp-trace.local-normative-metrics.v1", "local-v1": "lsp-trace.local-normative-metrics.v1"},
	FamilyBoundedRankingV2:            {"v2": "lsp-trace.local-normative-ranking.v1", "local-v1": "lsp-trace.local-normative-ranking.v1"},
	FamilyCommunity:                   {"v1": "lsp-trace.community.v1"},
	FamilyCommunityBoundary:           {"v1": "lsp-trace.community-boundary.v1"},
	FamilyCommunityInstability:        {"v1": "lsp-trace.community-instability.v1", "v2": "lsp-trace.community-instability.v2", "v3": "lsp-trace.community-instability.v3"},
	FamilyCommunityPresentation:       {"v1": "lsp-trace.community-presentation.v1"},
	FamilyTechnicalCommunityRegister:  {"v1": "lsp-trace.technical-community-register.v1"},
	FamilyPassageVerification:         {"v1": "lsp-trace.passage-verification.v1"},
	FamilyVCSSymbolChurn:              {"v2": "lsp-trace.vcs-symbol-churn-sidecar.v2", "v3": "lsp-trace.vcs-symbol-churn-sidecar.v3"},
	FamilyCensusCapacityDiagnostic:    {"v3": "lsp-trace.census-operation-diagnostic.v3"},
	FamilyCensusFeatureCatalog:        {"v2": "lsp-trace.census-feature-catalog-result.v2"},
	FamilyCensusRequestReceipt:        {"v1": "lsp-trace.census-request-receipt.v1", "v2": "lsp-trace.census-request-receipt.v2"},
	FamilyCensusDiscoveryDiagnostic:   {"v2": "lsp-trace.census-discovery-diagnostic.v2"},
	FamilyCensusEnumerationPreflight:  {"v1": "lsp-trace.census-enumeration-preflight-result.v1"},
	FamilyCensusEnumerationDiagnostic: {"v1": "lsp-trace.census-enumeration-diagnostic.v1"},
}

var versionFields = map[string]string{
	FamilyReviewerRecoveryDiagnostic:  "schema_version",
	FamilyReviewerRecoveryBinding:     "Schema",
	FamilyGraph:                       "schema_version",
	FamilyInspect:                     "inspection_schema_version",
	FamilyInspectAncillary:            "schema_version",
	FamilyFilter:                      "filter_schema_version",
	FamilySourceManifest:              "source_manifest_schema_version",
	FamilyTrustProvisioningReceipt:    "trust_provisioning_receipt_schema_version",
	FamilySourceDenominator:           "denominator_schema_version",
	FamilyOperationalCustody:          "schema_version",
	FamilyGraphProvenance:             "schema_version",
	FamilyRetainedCalls:               "schema_version",
	FamilyRetainedRelations:           "schema_version",
	FamilyRetainedAvailability:        "schema_version",
	FamilyNativeAcquisition:           "format",
	FamilyNativeCommunity:             "schema_version",
	FamilyMixedSourceProjection:       "schema_version",
	FamilyGraphV5SourceSnapshot:       "schema_version",
	FamilyBoundedAnalysis:             "schema_version",
	FamilyBoundedMetrics:              "schema_version",
	FamilyBoundedRanking:              "schema_version",
	FamilyBoundedGraphV2:              "schema_version",
	FamilyBoundedAnalysisV2:           "Version",
	FamilyBoundedMetricsV2:            "Version",
	FamilyBoundedRankingV2:            "Version",
	FamilyCommunity:                   "schema_version",
	FamilyCommunityBoundary:           "schema_version",
	FamilyCommunityInstability:        "schema_version",
	FamilyCommunityPresentation:       "schema_version",
	FamilyTechnicalCommunityRegister:  "schema_version",
	FamilyPassageVerification:         "schema_version",
	FamilyVCSSymbolChurn:              "schema_version",
	FamilyCensusCapacityDiagnostic:    "schema_version",
	FamilyCensusFeatureCatalog:        "schema_version",
	FamilyCensusRequestReceipt:        "schema_version",
	FamilyCensusDiscoveryDiagnostic:   "schema_version",
	FamilyCensusEnumerationPreflight:  "schema_version",
	FamilyCensusEnumerationDiagnostic: "schema_version",
}

// RegisteredFamilies returns a detached, lexically ordered snapshot of the
// family and version aliases accepted by the schema registry.
func RegisteredFamilies() map[string][]string {
	families := make(map[string][]string, len(familyVersions))
	for family, versions := range familyVersions {
		aliases := make([]string, 0, len(versions))
		for alias := range versions {
			aliases = append(aliases, alias)
		}
		sort.Strings(aliases)
		families[family] = aliases
	}
	return families
}

func normalizeFamily(family, version string) (string, string, error) {
	family, version = strings.TrimSpace(family), strings.TrimSpace(version)
	versions, ok := familyVersions[family]
	if !ok {
		return "", "", fmt.Errorf("unsupported schema family %q", family)
	}
	if full, ok := versions[version]; ok {
		return version, full, nil
	}
	for short, full := range versions {
		if version == full {
			return short, full, nil
		}
	}
	return "", "", fmt.Errorf("unsupported schema version %q for family %q", version, family)
}

// BytesFor returns the exact committed Draft 2020-12 schema bytes for a family and version.
func BytesFor(family, version string) ([]byte, error) {
	_, full, err := normalizeFamily(family, version)
	if err != nil {
		return nil, err
	}
	return files.ReadFile("schemas/" + full + ".schema.json")
}

// Bytes preserves the graph-family schema lookup compatibility alias.
func Bytes(version string) ([]byte, error) { return BytesFor(FamilyGraph, version) }

// ValidateFor runs structural validation before family-specific semantics.
func ValidateFor(data []byte, family, requested string) (string, error) {
	structural, err := ValidateStructure(data, family, requested)
	if err != nil {
		return "", err
	}
	if err := ValidateSemantics(data, structural); err != nil {
		return "", err
	}
	return structural.Version, nil
}

// Validate preserves the graph-family validation compatibility alias.
func Validate(data []byte, requested string) (string, error) {
	return ValidateFor(data, FamilyGraph, requested)
}
