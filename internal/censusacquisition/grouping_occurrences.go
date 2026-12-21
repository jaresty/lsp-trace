package censusacquisition

import (
	"bytes"
	"context"
	"errors"
	"lsp-trace/internal/directionalraw"
	"math"
	"sort"
)

func groupingOccurrences(ctx context.Context, executions []GroupingExecution) (MixedOccurrenceInput, error) {
	var out MixedOccurrenceInput
	for _, e := range executions {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if !relationMethod(e.Query.Method) {
			continue
		}
		facet := MixedFacet{ExecutionID: e.ID, Method: e.Query.Method, State: "UNAVAILABLE"}
		if e.Outcome != "SUCCESS" {
			out.Facets = append(out.Facets, facet)
			continue
		}
		entries, err := nativeEntries(e.Payload.Result)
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
	for _, o := range out.Occurrences {
		if err := addMass(&out.Mass, o.Key); err != nil {
			return out, err
		}
	}
	return out, ctx.Err()
}
