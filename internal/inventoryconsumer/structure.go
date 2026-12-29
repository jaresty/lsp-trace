// Package inventoryconsumer collects explicit inventory pages for native
// correspondence consumers. It is not an Owner, admission cache or CLI command.
package inventoryconsumer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/readablejson"
	"lsp-trace/internal/strictjson"
	st "lsp-trace/structure"
)

// RestoreDetail keeps nested numeric lexemes and Go escaping intact; foreign
// consumers must pass the exact typed bytes rather than reserialize its document.
func RestoreDetail(ctx context.Context, raw []byte) ([]byte, error) {
	var detail struct {
		Version   string
		Structure json.RawMessage
	}
	if strictjson.RejectDuplicates(raw) != nil || json.Unmarshal(raw, &detail) != nil || detail.Version != st.Version {
		return nil, fmt.Errorf("consumer: invalid typed detail")
	}
	canonical, err := json.Marshal(detail)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("consumer: noncanonical typed detail")
	}
	return readablejson.Restore(ctx, detail.Structure)
}

type Read func(selection []byte) ([]byte, error)
type part struct {
	Section, MemberID, Status, SHA256 string
	Offset, Total                     int
	Content                           []byte
}
type page struct {
	Revision string
	Total    int
	Next     string
}
type structure struct {
	Partition, Kind    string
	Proposal           json.RawMessage
	Communities, Roots []json.RawMessage
	Parts              []part
}
type view struct {
	Run, Status               string
	Coverage                  json.RawMessage
	Structure                 *structure
	Page                      *page
	ReferenceEvidence, Source json.RawMessage
}

func digest(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }

// CollectStructure explicitly reads every community/root row and detail/evidence
// part. Its locally materialized result feeds existing exact native assertions;
// the public product response remains bounded and never implicitly expanded.
func CollectStructure(ctx context.Context, read Read) ([]byte, error) {
	if ctx == nil || read == nil {
		return nil, fmt.Errorf("consumer: missing context/reader")
	}
	var base map[string]json.RawMessage
	var baseStructure map[string]json.RawMessage
	var identity view
	streams := map[string][]byte{}
	for _, kind := range []string{"communities", "roots", "detail", "evidence"} {
		cursor, revision := "", ""
		total, count := -1, 0
		seen := map[string]bool{}
		rows := []json.RawMessage{}
		var content []byte
		wholeDigest := ""
		wholeBytes := -1
		for {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			selection, _ := json.Marshal(map[string]any{"StructureRead": map[string]any{"Kind": kind, "Page": map[string]any{"Size": 2, "After": cursor}}})
			raw, err := read(selection)
			if err != nil {
				return nil, err
			}
			var v view
			if json.Unmarshal(raw, &v) != nil || v.Structure == nil || v.Page == nil || v.Structure.Kind != kind || v.Structure.Partition == "" || v.Page.Total < 0 || v.Page.Revision == "" {
				return nil, fmt.Errorf("consumer: invalid %s page", kind)
			}
			if len(v.Structure.Proposal) != 0 || len(v.ReferenceEvidence) != 0 || len(v.Source) != 0 {
				return nil, fmt.Errorf("consumer: implicit expanded evidence")
			}
			if base == nil {
				identity = v
				if err = json.Unmarshal(raw, &base); err != nil {
					return nil, err
				}
				if err = json.Unmarshal(base["Structure"], &baseStructure); err != nil {
					return nil, err
				}
			} else if v.Run != identity.Run || v.Status != identity.Status || v.Structure.Partition != identity.Structure.Partition || !bytes.Equal(v.Coverage, identity.Coverage) {
				return nil, fmt.Errorf("consumer: changed run/partition/coverage")
			}
			if total < 0 {
				total, revision = v.Page.Total, v.Page.Revision
			}
			if total != v.Page.Total || revision != v.Page.Revision {
				return nil, fmt.Errorf("consumer: changed %s page", kind)
			}
			switch kind {
			case "communities":
				rows = append(rows, v.Structure.Communities...)
				count += len(v.Structure.Communities)
			case "roots":
				rows = append(rows, v.Structure.Roots...)
				count += len(v.Structure.Roots)
			default:
				for _, p := range v.Structure.Parts {
					if p.Section != kind || p.MemberID != "" || p.Status != "COMPLETE" || p.Offset != len(content) {
						return nil, fmt.Errorf("consumer: wrong part/offset")
					}
					if wholeBytes < 0 {
						wholeBytes, wholeDigest = p.Total, p.SHA256
					}
					if p.Total != wholeBytes || p.SHA256 != wholeDigest {
						return nil, fmt.Errorf("consumer: changed part binding")
					}
					content = append(content, p.Content...)
					count++
				}
			}
			if count > total {
				return nil, fmt.Errorf("consumer: excess %s rows/parts", kind)
			}
			cursor = v.Page.Next
			if cursor == "" {
				break
			}
			if seen[cursor] {
				return nil, fmt.Errorf("consumer: repeated cursor")
			}
			seen[cursor] = true
		}
		if count != total {
			return nil, fmt.Errorf("consumer: incomplete %s", kind)
		}
		if kind == "communities" || kind == "roots" {
			streams[kind], _ = json.Marshal(rows)
		} else {
			if len(content) != wholeBytes || digest(content) != wholeDigest {
				return nil, fmt.Errorf("consumer: incomplete/corrupt %s bytes", kind)
			}
			streams[kind] = content
		}
	}
	proposal, err := RestoreDetail(ctx, streams["detail"])
	if err != nil {
		return nil, err
	}
	if digest(proposal) != identity.Structure.Partition {
		return nil, fmt.Errorf("consumer: detail/partition mismatch")
	}
	evidence, err := readablejson.Restore(ctx, streams["evidence"])
	if err != nil {
		return nil, err
	}
	baseStructure["Communities"], baseStructure["Roots"], baseStructure["Proposal"] = streams["communities"], streams["roots"], proposal
	base["Structure"], err = json.Marshal(baseStructure)
	if err != nil {
		return nil, err
	}
	base["ReferenceEvidence"] = evidence
	delete(base, "Page") // No single public cursor describes this explicit collection.
	return json.Marshal(base)
}
