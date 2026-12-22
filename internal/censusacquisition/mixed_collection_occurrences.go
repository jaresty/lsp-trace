package censusacquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisitionmanifest"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	sg "lsp-trace/internal/structuralgrouping"
)

type MixedOccurrenceKey = sg.MixedOccurrenceKey
type MixedOccurrence = sg.MixedOccurrence
type MixedMass = sg.MixedMass
type MixedFacet = sg.MixedFacet
type MixedRootRef = sg.MixedRootRef
type MixedRootProjection = sg.MixedRootProjection
type MixedOccurrenceInput = sg.MixedOccurrenceInput

func relationMethod(m string) bool                                     { return sg.RelationMethod(m) }
func callDirection(m string) ac.Direction                              { return sg.CallDirection(m) }
func occurrenceUnit(k MixedOccurrenceKey) string                       { return sg.OccurrenceUnit(k) }
func occurrenceLess(a, b MixedOccurrenceKey) bool                      { return sg.OccurrenceLess(a, b) }
func orderedKeys(set map[MixedOccurrenceKey]bool) []MixedOccurrenceKey { return sg.OrderedKeys(set) }
func addMass(m *MixedMass, k MixedOccurrenceKey) error                 { return sg.AddMass(m, k) }
func nativeEntries(raw []byte) ([][]byte, error)                       { return sg.NativeEntries(raw) }

// ConsumeMixedOccurrences takes an immutable strict seal, including one returned
// by ReopenMixedSeal. Revalidation remains pure: no Manager or filesystem exists
// in this path. Unknown facets are retained distinctly from observed emptiness.
func ConsumeMixedOccurrences(ctx context.Context, seal MixedSeal) (MixedOccurrenceInput, error) {
	var out MixedOccurrenceInput
	if _, err := OpenMixedSeal(ctx, seal.raw, seal.digest); err != nil {
		return out, err
	}
	c, err := decodeMixed(seal.raw)
	if err != nil {
		return out, err
	}
	out.SealDigest = seal.digest
	facts, err := nativeGroupingFacts(c)
	if err != nil {
		return out, err
	}
	parsed, err := groupingOccurrences(ctx, facts.Executions)
	if err != nil {
		return out, err
	}
	out.Occurrences, out.Facets = parsed.Occurrences, parsed.Facets
	// Independent ordinal/count/raw-token verifier catches dropped equal-location
	// occurrences, use-as-weight, body deduplication and invented empty-call sites.
	if err := verifyMixedOccurrences(ctx, c, out.Occurrences); err != nil {
		return out, err
	}
	byExecution := map[string][]MixedOccurrenceKey{}
	for _, o := range out.Occurrences {
		byExecution[o.Key.ExecutionID] = append(byExecution[o.Key.ExecutionID], o.Key)
		if err := addMass(&out.Mass, o.Key); err != nil {
			return out, err
		}
	}
	for _, b := range c.Batches {
		manifest := b.AcquisitionManifest(acquisitionmanifest.Limits{})
		ids := []string{manifest.Root.ID}
		for _, t := range manifest.RequiredTargets {
			ids = append(ids, t.ID)
		}
		for i, t := range b.Targets {
			root := MixedRootProjection{Root: MixedRootRef{BatchID: b.BatchID, TargetID: ids[i]}, CensusOrdinal: t.CensusOrdinal, SymbolIdentity: t.SymbolIdentity}
			executions := map[string]bool{}
			for _, u := range c.NativeUses {
				if u.Scheduled.Context.ID == root.Root.BatchID && u.Scheduled.TargetID == root.Root.TargetID {
					executions[u.Binding.ExecutionID] = true
				}
			}
			for _, u := range c.LocalUses {
				if u.Use.Context.ID == root.Root.BatchID && u.Use.TargetID == root.Root.TargetID {
					executions[u.Binding.ExecutionID] = true
				}
			}
			union := map[MixedOccurrenceKey]bool{}
			for id := range executions {
				root.ExecutionIDs = append(root.ExecutionIDs, id)
				for _, key := range byExecution[id] {
					union[key] = true
				}
			}
			sort.Strings(root.ExecutionIDs)
			root.Occurrences = orderedKeys(union)
			out.Roots = append(out.Roots, root)
		}
	}
	return out, ctx.Err()
}

// Independently enumerate native tokens using encoding/json and the D/R parser,
// rather than the extractor's span iteration. A bad extractor cannot bless its
// own result by recomputing its own list or merely checking a total mass.
func verifyMixedOccurrences(ctx context.Context, c MixedCollection, got []MixedOccurrence) error {
	observed := map[MixedOccurrenceKey]MixedOccurrence{}
	for _, o := range got {
		if _, ok := observed[o.Key]; ok || o.Multiplicity != 1 || o.Unit != occurrenceUnit(o.Key) {
			return errors.New("occurrence identity/unit/use-as-weight mismatch")
		}
		observed[o.Key] = o
	}
	expected := 0
	check := func(k MixedOccurrenceKey, raw []byte) error {
		o, ok := observed[k]
		if !ok || !bytes.Equal(o.Raw, raw) {
			return errors.New("native occurrence ordinal/raw token missing or substituted")
		}
		if expected == math.MaxInt {
			return errors.New("occurrence denominator overflow")
		}
		expected++
		return nil
	}
	for _, e := range c.Executions {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !relationMethod(e.Query.Method) || e.Result.Outcome != "SUCCESS" {
			continue
		}
		direction := callDirection(e.Query.Method)
		var entries []json.RawMessage
		raw := bytes.TrimSpace(e.Pair.Result)
		if len(raw) > 0 && raw[0] == '{' {
			entries = []json.RawMessage{raw}
		} else if err := json.Unmarshal(raw, &entries); err != nil {
			return err
		}
		if direction == "" {
			if len(raw) == math.MaxInt {
				return errors.New("native result overflow")
			}
			parsed, err := syntax.ParseRaw(e.Query.Method, raw, len(raw)+1)
			if err != nil {
				return err
			}
			if len(parsed.Items) != len(entries) {
				return errors.New("D/R raw denominator mismatch")
			}
			for i, item := range parsed.Items {
				if item.Ordinal != i {
					return errors.New("D/R ordinal order mismatch")
				}
			}
		}
		for i, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			k := MixedOccurrenceKey{ExecutionID: e.ID, Method: e.Query.Method, Direction: direction, EntryOrdinal: i, SiteOrdinal: -1}
			if err := check(k, entry); err != nil {
				return err
			}
			if direction != "" {
				var call struct {
					FromRanges []json.RawMessage `json:"fromRanges"`
				}
				if err := json.Unmarshal(entry, &call); err != nil {
					return err
				}
				for j, site := range call.FromRanges {
					k.SiteOrdinal = j
					if err := check(k, site); err != nil {
						return err
					}
				}
			}
		}
	}
	if expected != len(observed) {
		return errors.New("phantom native occurrence")
	}
	return nil
}

type MixedReviewGroup struct {
	ID    string
	Roots []MixedRootRef
}
type MixedReviewGroupProjection struct {
	ID          string
	Roots       []MixedRootRef
	Occurrences []MixedOccurrenceKey
	Mass        MixedMass
}
type MixedReviewProjection struct {
	SealDigest string
	Groups     []MixedReviewGroupProjection
	Union      []MixedOccurrenceKey
	Mass       MixedMass
}

// RepartitionMixed changes review membership only. Original batch/root provenance
// stays in RootRef. Group sets may overlap in native evidence; Union/Mass are
// computed from identities, never sums of group weights or scheduling uses.
func RepartitionMixed(ctx context.Context, seal MixedSeal, groups []MixedReviewGroup) (MixedReviewProjection, error) {
	var out MixedReviewProjection
	input, err := ConsumeMixedOccurrences(ctx, seal)
	if err != nil {
		return out, err
	}
	roots := map[MixedRootRef]MixedRootProjection{}
	for _, r := range input.Roots {
		roots[r.Root] = r
	}
	seen := map[MixedRootRef]bool{}
	groupIDs := map[string]bool{}
	union := map[MixedOccurrenceKey]bool{}
	out.SealDigest = seal.digest
	for _, g := range groups {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if strings.TrimSpace(g.ID) == "" || strings.TrimSpace(g.ID) != g.ID || groupIDs[g.ID] || len(g.Roots) == 0 {
			return out, errors.New("review group identity/empty membership")
		}
		groupIDs[g.ID] = true
		p := MixedReviewGroupProjection{ID: g.ID, Roots: append([]MixedRootRef(nil), g.Roots...)}
		keys := map[MixedOccurrenceKey]bool{}
		for _, ref := range g.Roots {
			root, ok := roots[ref]
			if !ok || seen[ref] {
				return out, errors.New("missing/duplicate/phantom canonical root membership")
			}
			seen[ref] = true
			for _, key := range root.Occurrences {
				keys[key] = true
				union[key] = true
			}
		}
		p.Occurrences = orderedKeys(keys)
		for _, key := range p.Occurrences {
			if err := addMass(&p.Mass, key); err != nil {
				return out, err
			}
		}
		out.Groups = append(out.Groups, p)
	}
	if len(seen) != len(roots) {
		return out, errors.New("review arrangement omits canonical roots")
	}
	out.Union = orderedKeys(union)
	if len(out.Union) != len(input.Occurrences) {
		return out, errors.New("review occurrence union incomplete")
	}
	for i, key := range out.Union {
		if key != input.Occurrences[i].Key {
			return out, fmt.Errorf("review native identity mismatch at %d", i)
		}
		if err := addMass(&out.Mass, key); err != nil {
			return out, err
		}
	}
	if out.Mass != input.Mass {
		return out, errors.New("review unit mass mismatch")
	}
	return out, ctx.Err()
}
