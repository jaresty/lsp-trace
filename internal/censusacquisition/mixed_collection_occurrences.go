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
	"lsp-trace/internal/directionalraw"
)

// Native occurrence identity never contains a root, use ID, location/body hash,
// or review-group ID. SiteOrdinal=-1 denotes an entry (or a D/R occurrence).
type MixedOccurrenceKey struct {
	ExecutionID  string
	Method       string
	Direction    ac.Direction
	EntryOrdinal int
	SiteOrdinal  int
}
type MixedOccurrence struct {
	Key          MixedOccurrenceKey
	Unit         string // CALL_ENTRY | CALL_SITE | DEFINITION | REFERENCE
	Multiplicity uint64 // always one native occurrence, never number of root uses
	Raw          []byte
}

// CALL_ENTRY and CALL_SITE are separate dimensions. They must NOT be summed to
// derive a single graph weight. Empty-site entries have entry mass but no site.
// These are observed units, not completeness totals; consult Facets for unavailable data.
type MixedMass struct{ CallEntries, CallSites, Definitions, References uint64 }
type MixedFacet struct {
	ExecutionID, Method, State string // OBSERVED_EMPTY | OBSERVED_NONEMPTY | UNAVAILABLE
	EntryCount                 *int
	SiteCount                  *int // nil for unavailable/missing/null sites or not a CALLS facet
}
type MixedRootRef struct{ BatchID, TargetID string }
type MixedRootProjection struct {
	Root           MixedRootRef
	CensusOrdinal  int
	SymbolIdentity string
	ExecutionIDs   []string
	Occurrences    []MixedOccurrenceKey
}
type MixedOccurrenceInput struct {
	SealDigest  string
	Occurrences []MixedOccurrence
	Facets      []MixedFacet
	Roots       []MixedRootProjection
	Mass        MixedMass
}

func relationMethod(m string) bool {
	switch m {
	case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls", "textDocument/definition", "textDocument/references":
		return true
	}
	return false
}
func callDirection(m string) ac.Direction {
	if m == "callHierarchy/incomingCalls" {
		return ac.IncomingDirection
	}
	if m == "callHierarchy/outgoingCalls" {
		return ac.Outgoing
	}
	return ""
}
func occurrenceUnit(k MixedOccurrenceKey) string {
	if k.Direction != "" {
		if k.SiteOrdinal >= 0 {
			return "CALL_SITE"
		}
		return "CALL_ENTRY"
	}
	if k.Method == "textDocument/definition" {
		return "DEFINITION"
	}
	return "REFERENCE"
}
func occurrenceLess(a, b MixedOccurrenceKey) bool {
	if a.ExecutionID != b.ExecutionID {
		return a.ExecutionID < b.ExecutionID
	}
	if a.Method != b.Method {
		return a.Method < b.Method
	}
	if a.Direction != b.Direction {
		return a.Direction < b.Direction
	}
	if a.EntryOrdinal != b.EntryOrdinal {
		return a.EntryOrdinal < b.EntryOrdinal
	}
	return a.SiteOrdinal < b.SiteOrdinal
}
func orderedKeys(set map[MixedOccurrenceKey]bool) []MixedOccurrenceKey {
	out := make([]MixedOccurrenceKey, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return occurrenceLess(out[i], out[j]) })
	return out
}
func addMass(m *MixedMass, k MixedOccurrenceKey) error {
	var n *uint64
	switch occurrenceUnit(k) {
	case "CALL_ENTRY":
		n = &m.CallEntries
	case "CALL_SITE":
		n = &m.CallSites
	case "DEFINITION":
		n = &m.Definitions
	case "REFERENCE":
		n = &m.References
	default:
		return errors.New("unknown occurrence unit")
	}
	if *n == math.MaxUint64 {
		return errors.New("occurrence mass overflow")
	}
	*n++
	return nil
}
func nativeEntries(raw []byte) ([][]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if len(trimmed) == 0 {
		return nil, errors.New("absent native result")
	}
	if trimmed[0] != '[' {
		return [][]byte{bytes.Clone(trimmed)}, nil
	}
	spans, err := directionalraw.Elements(raw)
	if err != nil {
		return nil, err
	}
	out := make([][]byte, len(spans))
	for i, s := range spans {
		out[i] = bytes.Clone(raw[s[0]:s[1]])
	}
	return out, nil
}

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
	for _, e := range c.Executions {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if !relationMethod(e.Query.Method) {
			continue
		}
		facet := MixedFacet{ExecutionID: e.ID, Method: e.Query.Method, State: "UNAVAILABLE"}
		if e.Result.Outcome != "SUCCESS" {
			out.Facets = append(out.Facets, facet)
			continue
		}
		entries, err := nativeEntries(e.Pair.Result)
		if err != nil {
			return out, err
		}
		n, sites := len(entries), 0
		sitesKnown := true
		facet.EntryCount = &n
		facet.State = "OBSERVED_EMPTY"
		if n > 0 {
			facet.State = "OBSERVED_NONEMPTY"
		}
		direction := callDirection(e.Query.Method)
		for i, entry := range entries {
			if err := ctx.Err(); err != nil {
				return out, err
			}
			key := MixedOccurrenceKey{e.ID, e.Query.Method, direction, i, -1}
			out.Occurrences = append(out.Occurrences, MixedOccurrence{key, occurrenceUnit(key), 1, bytes.Clone(entry)})
			if direction != "" {
				fields, err := directionalraw.Fields(entry)
				if err != nil {
					return out, err
				}
				if token := bytes.TrimSpace(fields["fromRanges"]); len(token) == 0 || bytes.Equal(token, []byte("null")) {
					sitesKnown = false
					continue
				}
				ranges, err := nativeEntries(fields["fromRanges"])
				if err != nil {
					return out, err
				}
				for j, site := range ranges {
					if sites == math.MaxInt {
						return out, errors.New("site counter overflow")
					}
					sites++
					k := key
					k.SiteOrdinal = j
					out.Occurrences = append(out.Occurrences, MixedOccurrence{k, "CALL_SITE", 1, bytes.Clone(site)})
				}
			}
		}
		if direction != "" && sitesKnown {
			facet.SiteCount = &sites
		}
		out.Facets = append(out.Facets, facet)
	}
	sort.Slice(out.Occurrences, func(i, j int) bool { return occurrenceLess(out.Occurrences[i].Key, out.Occurrences[j].Key) })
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
			root := MixedRootProjection{Root: MixedRootRef{b.BatchID, ids[i]}, CensusOrdinal: t.CensusOrdinal, SymbolIdentity: t.SymbolIdentity}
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
			k := MixedOccurrenceKey{e.ID, e.Query.Method, direction, i, -1}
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
