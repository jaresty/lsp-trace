//go:build darwin || linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"

	"lsp-trace/internal/aggregateview"
	ai "lsp-trace/internal/applicationinventory"
)

const aggregatePageLimit = 32768

type aggregatePage struct {
	Schema               string
	RunID                string
	TaskID               string
	InputSHA256          string
	InputBytes           int
	RepresentationSHA256 string
	Offset               int
	Next                 int
	Total                int
	Content              string
	NextOperation        []string
	Qualification        string
}

func censusAggregateView(ctx context.Context, s censusSemanticStore, run, id, inputPin, viewPin string, offset int, store string) (json.RawMessage, error) {
	if offset < 0 || id == "" || inputPin == "" || viewPin == "" || viewPin == "-" && offset != 0 {
		return nil, ai.ErrDurableInventory
	}
	t, e := s.Task(ctx, run, id)
	if e != nil {
		return nil, e
	}
	if t.RunID != run || t.TaskID != id || t.Status != "PENDING" || (t.Phase != "GroupDecision" && t.Phase != "Reviewer") || t.InputSHA256 != inputPin {
		return nil, ai.ErrDurableInventory
	}
	raw, e := censusSemanticPacket(ctx, s, run, id)
	if e != nil {
		return nil, e
	}
	if fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != inputPin {
		return nil, ai.ErrDurableInventory
	}
	compact, e := aggregateview.Build(ctx, raw)
	if e != nil {
		return nil, e
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(compact))
	if viewPin != "-" && viewPin != digest {
		return nil, ai.ErrDurableInventory
	}
	final, e := s.Task(ctx, run, id)
	if e != nil {
		return nil, e
	}
	if final.RunID != run || final.TaskID != id || final.Status != "PENDING" || final.Phase != t.Phase || final.InputSHA256 != inputPin {
		return nil, ai.ErrDurableInventory
	}
	if offset > len(compact) || offset < len(compact) && !utf8.RuneStart(compact[offset]) {
		return nil, ai.ErrDurableInventory
	}
	p := aggregatePage{Schema: "lsp-trace.aggregate-view-page.v1", RunID: run, TaskID: id, InputSHA256: inputPin, InputBytes: len(raw), RepresentationSHA256: digest, Offset: offset, Total: len(compact), Qualification: "PRESENTATION_ONLY;AUTHORITY_0;ACCEPTED_FALSE;PROVISIONAL;COMPLETENESS_UNKNOWN;ABSENCE_PROHIBITED;FEATURE_CONSUMER_UNRESOLVED;ANALYZED_VERSION_UNVERIFIED;NO_READING_CLAIM;FULL_ACCOUNTED_INPUT_READ_PER_PAGE"}
	end := offset + min(12000, len(compact)-offset)
	for end > offset && !utf8.Valid(compact[offset:end]) {
		end--
	}
	for {
		p.Next = end
		p.Content = string(compact[offset:end])
		p.NextOperation = nil
		if end < len(compact) {
			p.NextOperation = []string{"lsp-trace", "census", "durable", "aggregate-view", run, id, inputPin, digest, strconv.Itoa(end), "--store", store}
		}
		b, e := json.Marshal(p)
		if e != nil {
			return nil, e
		}
		if len(b)+1 <= aggregatePageLimit {
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			return json.RawMessage(b), nil
		}
		if end == offset {
			return nil, ai.ErrDurableInventory
		}
		end = offset + (end-offset)/2
		for end > offset && !utf8.RuneStart(compact[end]) {
			end--
		}
		if end == offset {
			return nil, ai.ErrDurableInventory
		}
	}
}
