//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"reflect"
	"time"
)

// Only the reference returned by this invocation's validated producer is used.
// Reading it neither restores scheduling metadata nor takes a live acquisition.
func (c *FolderRangeCapture) openRangeOriginals(ctx context.Context, ref publication.StoredObject, ordinal int, run, plan, obs, members string, ownerDeadline time.Time) (rangeOriginalSeal, acquisition.Result, error) {
	var s rangeOriginalSeal
	var r acquisition.Result
	read := func(prefix string, v publication.StoredObject, dst any) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if !v.Valid() {
			return ErrDurableInventory
		}
		n := uint64(v.Bytes)
		if e := c.checkTransferBytes(ordinal, n); e != nil {
			return e
		}
		c.used += n
		raw, e := publication.ReadObjectContext(ctx, c.Root, prefix, v)
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		return json.Unmarshal(raw, dst)
	}
	if e := read("folder-original-seal-", ref, &s); e != nil {
		return rangeOriginalSeal{}, acquisition.Result{}, e
	}
	if s.Schema != "lsp-trace.range-originals.v1" || s.Run != run || s.Plan != plan || s.Observation != obs || s.Membership != members || s.Ordinal != ordinal || s.OwnerDeadline != rangeTimeMetadata(ownerDeadline) || s.Deadline != rangeTimeMetadata(c.Deadline) || s.Session.SessionID == "" || s.Session.Generation == 0 || s.Session.Workspace == "" {
		return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
	}
	if e := read("folder-result-", s.Result, &r); e != nil {
		return rangeOriginalSeal{}, acquisition.Result{}, e
	}
	if r.Policy != acquisition.MixedRelationPolicy || r.Request.Context.SessionID != s.Session.SessionID || r.Request.Context.Generation != s.Session.Generation || len(r.Targets) == 0 || len(r.Targets) != 1+len(r.Request.RequiredTargets) {
		return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
	}
	leads := make([]string, 0, len(r.Targets))
	seen := map[string]bool{}
	queries := make(map[string]rangeQueryOriginal)
	ambiguous := make(map[string]bool)
	for _, q := range s.Queries {
		if q.Query.Method == "textDocument/documentSymbol" {
			uri := q.Query.URI
			if _, exists := queries[uri]; exists {
				ambiguous[uri] = true
			}
			queries[uri] = q
		}
	}
	// Walk the authenticated request stream, not the seal's claimed supply list.
	type predecessor struct {
		id     string
		digest [32]byte
	}
	priors := map[string]predecessor{}
	bindings := map[string]rangeCompactBinding{}
	for _, v := range s.Compact {
		if _, dup := bindings[v.Request]; dup {
			return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
		}
		bindings[v.Request] = v
	}
	for _, rec := range r.Requests {
		if ctx.Err() != nil {
			return rangeOriginalSeal{}, acquisition.Result{}, ctx.Err()
		}
		if rec.Outcome != "SUCCESS" || !rec.CaptureComplete {
			continue
		}
		if rec.Method == "source/prepareDocument" {
			var supply acquisition.Supply
			if json.Unmarshal(rec.Response, &supply) != nil {
				return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
			}
			if len(supply.Observation) > 0 {
				priors[supply.URI] = predecessor{rec.ID, sha256.Sum256(supply.Observation)}
			}
			continue
		}
		if rec.Method != "textDocument/documentSymbol" || len(rec.Response) == 0 || rec.Response[0] != '"' {
			continue
		}
		var params struct{ TextDocument struct{ URI string } }
		if json.Unmarshal(rec.Params, &params) != nil {
			return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
		}
		uri := params.TextDocument.URI
		v, ok := bindings[rec.ID]
		p, found := priors[uri]
		q, has := queries[uri]
		if !ok || !found || !has || ambiguous[uri] || v.Supply != p.id || v.Observation != p.digest || !v.Original.Valid() {
			return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
		}
		var doc struct {
			Pair sessionruntime.OwnedMethodPair
		}
		if e := read("folder-original-", q.Original, &doc); e != nil {
			return rangeOriginalSeal{}, acquisition.Result{}, e
		}
		if doc.Pair.Source == nil || doc.Pair.Source.URI != uri || doc.Pair.Method != rec.Method || doc.Pair.SessionID != s.Session.SessionID || doc.Pair.Key.Generation != s.Session.Generation || int64(doc.Pair.Key.ID) != q.Wire || !bytes.Equal(doc.Pair.Params, rec.Params) || len(doc.Pair.Result) != v.Original.Bytes || fmt.Sprintf("%x", sha256.Sum256(doc.Pair.Result)) != v.Original.ID {
			return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
		}
		if e := c.checkTransferBytes(ordinal, uint64(v.Original.Bytes)); e != nil {
			return rangeOriginalSeal{}, acquisition.Result{}, e
		}
		c.used += uint64(v.Original.Bytes)
		original, e := publication.ReadObject(c.Root, "folder-original-", v.Original)
		if e != nil || !bytes.Equal(original, doc.Pair.Result) {
			return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
		}
		delete(bindings, rec.ID)
	}
	if len(bindings) != 0 {
		return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
	}
	documents := make(map[string]sessionruntime.DocumentSupply)
	for i, t := range r.Targets {
		want := r.Request.Root
		if i > 0 {
			want = r.Request.RequiredTargets[i-1]
		}
		if want.ID == "" || t.Requested.ID != want.ID || seen[want.ID] {
			return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
		}
		if t.Admission == acquisition.Admitted && t.Resolution.Identity != nil && t.Resolution.Position != nil {
			uri := t.Resolution.Identity.URI
			q, ok := queries[uri]
			if !ok || ambiguous[uri] || i >= len(r.Supplies) || !reflect.DeepEqual(t.Requested.Locator, want.Locator) {
				return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
			}
			d, cached := documents[uri]
			if !cached {
				var original struct {
					Supply sessionruntime.DocumentSupply
					Pair   sessionruntime.OwnedMethodPair
				}
				if e := read("folder-original-", q.Original, &original); e != nil {
					return rangeOriginalSeal{}, acquisition.Result{}, e
				}
				if q.Wire <= 0 || int64(original.Pair.Key.ID) != q.Wire || original.Pair.Key.Generation != s.Session.Generation || original.Pair.Method != q.Query.Method {
					return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
				}
				d = original.Supply
				documents[uri] = d
			}
			if ctx.Err() != nil || !sessionruntime.MatchesArchivedSupply(r.Request.Context, want.Locator, r.Supplies[i], d) {
				return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
			}
		}
		seen[want.ID] = true
		leads = append(leads, is.PartitionLeadID(ordinal, want.ID))
	}
	raw, e := json.Marshal(leads)
	if e != nil || cat.NativeDigestV3(raw) != members || ctx.Err() != nil {
		return rangeOriginalSeal{}, acquisition.Result{}, ErrDurableInventory
	}
	return s, r, nil
}
