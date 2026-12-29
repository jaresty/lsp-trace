// Package structure owns provisional numerical partitions of retained census
// evidence. It does not create inventory tasks or make semantic acceptance claims.
package structure

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"lsp-trace/census"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/strictjson"
	sg "lsp-trace/internal/structuralgrouping"
)

const Version = "lsp-trace.structure.v1"
const DetailPrefix = "structure-detail-"

var ErrInvalid = errors.New("structure: invalid result or census correspondence")

type Root struct{ Target, Root, Endpoint, Disposition string }
type Community struct {
	ID               string
	Members, Targets []string
}
type Member struct {
	NodeID                string `json:",omitempty"`
	PositionEncoding      string `json:",omitempty"`
	LanguageID            string `json:",omitempty"`
	ID, URI, RangeSource  string
	Range, SelectionRange graph.Range
	Source                *sourceobject.Identity `json:",omitempty"`
	Status, Gap           string
}
type Result struct {
	Qualification   string
	Version         string
	Census          census.Reference
	Detail          publication.StoredObject
	StructureSHA256 string
	Roots           []Root
	Communities     []Community
	Members         []Member
}
type Numerical struct {
	Structure   json.RawMessage
	Roots       []Root
	Communities []Community
}
type detail struct {
	Version   string
	Structure json.RawMessage
}

func digest(raw []byte) string { h := sha256.Sum256(raw); return "sha256:" + hex.EncodeToString(h[:]) }
func canonical(v any) []byte   { raw, _ := json.Marshal(v); return raw }
func strict(raw []byte, v any) error {
	if !utf8.Valid(raw) {
		return ErrInvalid
	}
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var x any
	if d.Decode(&x) != io.EOF {
		return ErrInvalid
	}
	return nil
}

// Compute uses exactly the existing numerical policy and default parameters.
func Compute(ctx context.Context, in sg.MixedGroupingInput, ex ac.MixedExecutionResult, retained []byte) (Numerical, error) {
	var n Numerical
	if ctx == nil || in.EndpointPolicy != sg.MixedEndpointPolicy {
		return n, ErrInvalid
	}
	got, err := sg.Compute(ctx, in, "PROVIDER_NATIVE_REFERENCES", retained, sg.Parameters{Seed: 1, Resolution: 1})
	if err != nil {
		return n, err
	}
	n.Structure = got.Bytes()
	n.Roots, err = Roots(ctx, in, ex)
	if err != nil {
		return Numerical{}, err
	}
	var doc sg.Document
	if err = json.Unmarshal(n.Structure, &doc); err != nil {
		return Numerical{}, err
	}
	n.Communities, err = Communities(doc, n.Roots)
	return n, err
}
func Roots(ctx context.Context, in sg.MixedGroupingInput, ex ac.MixedExecutionResult) ([]Root, error) {
	if ctx == nil {
		return nil, ErrInvalid
	}
	roots := []Root{}
	targets := map[string]bool{}
	for _, t := range ex.Targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if t.Requested.ID == "" || targets[t.Requested.ID] {
			return nil, ErrInvalid
		}
		targets[t.Requested.ID] = true
		b := Root{Target: t.Requested.ID, Disposition: "UNRESOLVED"}
		if t.Resolution.Identity != nil {
			b.Root = t.Resolution.Identity.ID
			b.Disposition = "ENDPOINT_EXCLUDED"
			matches := map[string]bool{}
			for _, endpoint := range in.Nodes {
				if !graph.SameNodeIdentity(endpoint.Node, *t.Resolution.Identity) {
					continue
				}
				for _, w := range endpoint.Witnesses {
					if w.Role != "RETURNED" {
						continue
					}
					for _, request := range t.Resolution.RequestIDs {
						if request == w.ExecutionID {
							matches[endpoint.ID] = true
						}
					}
				}
			}
			if len(matches) > 1 {
				b.Disposition = "AMBIGUOUS_ENDPOINT"
			} else {
				for id := range matches {
					b.Endpoint = id
					b.Disposition = "BOUND"
				}
			}
		}
		roots = append(roots, b)
	}
	return roots, nil
}
func Communities(doc sg.Document, roots []Root) ([]Community, error) {
	nodes := map[string]bool{}
	native := map[string]string{}
	for _, n := range doc.Input.Nodes {
		if n.ID == "" || nodes[n.ID] {
			return nil, ErrInvalid
		}
		nodes[n.ID] = true
		native[n.ID] = n.Node.ID
	}
	targets := map[string]bool{}
	bound := map[string][]string{}
	for _, r := range roots {
		if r.Target == "" || targets[r.Target] {
			return nil, ErrInvalid
		}
		targets[r.Target] = true
		switch r.Disposition {
		case "BOUND":
			if r.Root == "" || !nodes[r.Endpoint] || native[r.Endpoint] != r.Root {
				return nil, ErrInvalid
			}
			bound[r.Endpoint] = append(bound[r.Endpoint], r.Target)
		case "UNRESOLVED":
			if r.Root != "" || r.Endpoint != "" {
				return nil, ErrInvalid
			}
		case "ENDPOINT_EXCLUDED", "AMBIGUOUS_ENDPOINT":
			if r.Root == "" || r.Endpoint != "" {
				return nil, ErrInvalid
			}
		default:
			return nil, ErrInvalid
		}
	}
	out := []Community{}
	seen := map[string]bool{}
	for _, c := range doc.Math.Partition.Communities {
		if len(c.Members) == 0 {
			return nil, ErrInvalid
		}
		g := Community{Members: append([]string(nil), c.Members...), Targets: []string{}}
		for i, id := range g.Members {
			if !nodes[id] || seen[id] || i > 0 && g.Members[i-1] >= id {
				return nil, ErrInvalid
			}
			seen[id] = true
			g.Targets = append(g.Targets, bound[id]...)
		}
		sort.Strings(g.Targets)
		g.ID = digest(canonical(struct {
			Version, Structure string
			Members            []string
		}{Version, digest(canonical(doc)), g.Members}))
		out = append(out, g)
	}
	if len(seen) != len(nodes) {
		return nil, ErrInvalid
	}
	return out, nil
}

// BindMembers joins qualified endpoints to exact retained source identities. The
// native node and policy endpoint remain separate; source bodies are not fetched.
func BindMembers(doc sg.Document, encoding string, sources []Source, members []Member) []Member {
	out := []Member{}
	for _, n := range doc.Input.Nodes {
		m := Member{ID: n.ID, NodeID: n.Node.ID, URI: n.Node.URI, Range: n.Node.Range, SelectionRange: n.Node.SelectionRange, RangeSource: "SERVER_REPORTED_CALL_HIERARCHY_ITEM", PositionEncoding: encoding, LanguageID: n.Source.LanguageID, Status: "UNAVAILABLE", Gap: "qualified source object not retained"}
		for _, old := range members {
			if old.ID == n.Node.ID {
				m.Range, m.RangeSource = old.Range, old.RangeSource
				break
			}
		}
		for _, src := range sources {
			if src.URI == n.Source.URI && strings.TrimPrefix(src.Object.Digest, "sha256:") == strings.TrimPrefix(n.Source.ContentSHA256, "sha256:") {
				id := src.Object
				m.Source = &id
				m.Status = "CONTENT_DEFERRED"
				m.Gap = ""
				break
			}
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type Source struct {
	URI    string
	Object sourceobject.Identity
}

func derive(ctx context.Context, ref census.Reference, deps census.Dependencies) (Result, []byte, error) {
	var out Result
	retained, e, err := census.OpenReady(ctx, ref, deps)
	if err != nil {
		return out, nil, err
	}
	in, err := e.GroupingInput(ctx)
	if err != nil {
		return out, nil, err
	}
	n, err := Compute(ctx, in, e.Projection(), canonical(retained))
	if err != nil {
		return out, nil, err
	}
	var doc sg.Document
	_ = json.Unmarshal(n.Structure, &doc)
	sources := []Source{}
	for _, s := range e.Sources() {
		sources = append(sources, Source{s.URI, s.Object})
	}
	native := []Member{}
	discovery := e.Discovery()
	for i, t := range e.Projection().Targets {
		if t.Resolution.Identity != nil && i < len(discovery.Targets) {
			r := discovery.Targets[i].Range
			native = append(native, Member{ID: t.Resolution.Identity.ID, Range: graph.Range{Start: graph.Position(r.Start), End: graph.Position(r.End)}, RangeSource: "SERVER_REPORTED_DOCUMENT_SYMBOL"})
		}
	}
	out = Result{Qualification: census.Qualification + " Numerical communities are provisional structural context, not semantic features or accepted abstractions.", Version: Version, Census: ref, StructureSHA256: digest(n.Structure), Roots: n.Roots, Communities: n.Communities, Members: BindMembers(doc, e.Scope().Context.PositionEncoding, sources, native)}
	return out, n.Structure, nil
}

// Derive retains numerical detail in the same host-owned artifact store. It does
// not write or modify the selected census, even when derivation fails.
func Derive(ctx context.Context, ref census.Reference, deps census.Dependencies) (Result, error) {
	out, raw, err := derive(ctx, ref, deps)
	if err != nil {
		return out, err
	}
	out.Detail, err = RetainDetail(ctx, raw, deps.Artifacts)
	return out, err
}

// Open independently replays the original census then compares exact input,
// evidence, numerical output, roots and source/member bindings. No verdict cache.
func Open(ctx context.Context, r Result, deps census.Dependencies) (sg.Document, error) {
	var doc sg.Document
	if ctx == nil {
		return doc, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return doc, err
	}
	if err := deps.Validate(); err != nil {
		return doc, err
	}
	restored, err := ReadDetail(ctx, r.Detail, deps.Artifacts)
	if err != nil {
		return doc, err
	}
	expected, numerical, err := derive(ctx, r.Census, deps)
	if err != nil {
		return doc, err
	}
	expected.Detail = r.Detail
	if !reflect.DeepEqual(expected, r) || !bytes.Equal(restored, numerical) {
		return doc, ErrInvalid
	}
	err = strict(restored, &doc)
	return doc, err
}
func Save(ctx context.Context, path string, r Result, deps census.Dependencies) error {
	if _, err := Open(ctx, r, deps); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(canonical(r))
	return errors.Join(err, f.Close())
}
func Read(ctx context.Context, path string, deps census.Dependencies) (Result, error) {
	var r Result
	if ctx == nil {
		return r, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if err := deps.Validate(); err != nil {
		return r, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return r, err
	}
	if !info.Mode().IsRegular() {
		return r, ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err = strict(raw, &r); err != nil {
		return r, err
	}
	_, err = Open(ctx, r, deps)
	return r, err
}
