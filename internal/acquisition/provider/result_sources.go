package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/source"
	sg "lsp-trace/internal/structuralgrouping"
)

const ResultSourceVersion = "lsp-trace.result-source-binding.v1"
const returnedSourceKind = "RETURNED_ABSOLUTE_FILE_V1"

// ReturnedIdentity is rederived from the original result token. Ordinal is the
// original result ordinal, never a reordered/deduplicated source ordinal.
type ReturnedIdentity struct {
	Ordinal               int
	Role, URI, NodeID     string
	Range, SelectionRange graph.Range
	Invalid               bool `json:",omitempty"`
}

// ResultSourceReceipt records completion AFTER the originating response. Source
// is a content identity, not proof that the provider analyzed those exact bytes.
// It grants neither graph-query authority nor independent endpoint resolution.
type ResultSourceReceipt struct {
	Version, OperationID, Method, Phase, Encoding string
	Identity                                      ReturnedIdentity
	Outcome, Reason                               string
	Source                                        *RetainedSource `json:",omitempty"`
}

func returnedIdentities(v ac.OperationValue) []ReturnedIdentity {
	out := []ReturnedIdentity{}
	add := func(item lsp.CallHierarchyItem, ordinal int, role string, sites []lsp.Range) {
		n := sg.NativeNode(item)
		r := ReturnedIdentity{Ordinal: ordinal, Role: role, URI: item.URI, NodeID: n.ID, Range: n.Range, SelectionRange: n.SelectionRange}
		r.Invalid = graph.ValidateItem(n.Item) != nil || item.Kind < 1 || item.Kind > 26
		for _, site := range sites {
			if graph.ValidateRange(graph.Range{Start: graph.Position(site.Start), End: graph.Position(site.End)}) != nil {
				r.Invalid = true
			}
		}
		out = append(out, r)
	}
	if v.Prepared != nil {
		for i, item := range *v.Prepared {
			add(item, i, "PREPARED", nil)
		}
	}
	if v.Outgoing != nil {
		for i, item := range *v.Outgoing {
			add(item.To, i, "OUTGOING_TO", item.FromRanges)
		}
	}
	if v.Incoming != nil {
		for i, item := range *v.Incoming {
			add(item.From, i, "INCOMING_FROM", item.FromRanges)
		}
	}
	if v.Locations != nil {
		for _, item := range v.Locations.Locations.Items {
			rg := graph.Range{Start: graph.Position(item.Range.Start), End: graph.Position(item.Range.End)}
			outer := rg
			if item.TargetRange != nil {
				outer = graph.Range{Start: graph.Position(item.TargetRange.Start), End: graph.Position(item.TargetRange.End)}
			}
			out = append(out, ReturnedIdentity{Ordinal: item.Ordinal, Role: string(item.Kind), URI: item.URI, Range: outer, SelectionRange: rg})
		}
	}
	return out
}

// returnedAdmission is portable and filesystem-free. Outside-workspace relative
// glob semantics are not guessed; ambiguous exclusions/associations refuse reads.
func returnedAdmission(scope Scope, id ReturnedIdentity) (descriptor, language, reason string) {
	if id.Invalid {
		return "", "", "INVALID_RETURNED_IDENTITY"
	}
	p, err := fileuri.RetainedURIPath(id.URI)
	if err != nil {
		return "", "", "NONLOCAL_OR_NONCANONICAL_URI"
	}
	rel, err := fileuri.RetainedRelative(scope.Workspace, id.URI)
	if err != nil {
		for _, pattern := range scope.Filters.Excludes {
			if strings.Contains(strings.ReplaceAll(pattern, "\\", "/"), "/") {
				return "", "", "EXTERNAL_EXCLUSION_AMBIGUOUS"
			}
		}
		if len(scope.PrunedDirectories) > 0 {
			return "", "", "EXTERNAL_PRUNING_AMBIGUOUS"
		}
		if scope.LanguagePolicy != nil {
			for _, a := range scope.LanguagePolicy.Overrides {
				if strings.Contains(a.Pattern, "/") {
					return "", "", "EXTERNAL_LANGUAGE_PATTERN_AMBIGUOUS"
				}
			}
		}
		rel = path.Base(p)
	}
	allowed, err := censusacquisition.ReferencedPathAllowed(rel, scope.Filters.Excludes)
	if err != nil {
		return "", "", "INVALID_EXCLUSION_POLICY"
	}
	if !allowed {
		return "", "", "PATH_EXCLUDED"
	}
	for _, dir := range scope.PrunedDirectories {
		for _, part := range strings.Split(path.Dir(rel), "/") {
			if part == dir {
				return "", "", "PATH_PRUNED"
			}
		}
	}
	language = source.LanguageID(rel)
	if scope.LanguagePolicy != nil {
		var eligible bool
		language, eligible, err = scope.LanguagePolicy.Resolve(rel)
		if err != nil {
			return "", "", "LANGUAGE_POLICY_INVALID"
		}
		if !eligible {
			return "", "", "LANGUAGE_EXCLUDED"
		}
	}
	if language == "" {
		return "", "", "LANGUAGE_UNRESOLVED"
	}
	return p, language, ""
}

func nativeReturnedPath(uri string) (string, error) {
	p, err := fileuri.RetainedURIPath(uri)
	if err != nil {
		return "", err
	}
	local := filepath.FromSlash(p)
	// A local drive URI is native only when the host recognizes its volume.
	if len(p) > 3 && p[0] == '/' && p[2] == ':' {
		local = filepath.FromSlash(p[1:])
		if filepath.VolumeName(local) == "" {
			return "", errors.New("foreign volume")
		}
	}
	if !filepath.IsAbs(local) || filepath.Clean(local) != local || fileuri.FromPath(local) != uri {
		return "", errors.New("non-native local path")
	}
	return local, nil
}

// readStableSource checks identity before opening, on the open handle, and after
// two equal reads. This is an observation of stability, not an atomic snapshot.
// afterRead is a bounded test seam; production always passes nil.
func readStableSource(ctx context.Context, name string, afterRead func()) ([]byte, os.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		return nil, nil, err
	}
	if resolved != name {
		return nil, nil, errors.New("SOURCE_ALIAS")
	}
	before, err := os.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New("SOURCE_NOT_REGULAR")
	}
	if before.Mode().Perm()&0444 == 0 {
		return nil, nil, errors.New("SOURCE_UNREADABLE")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	held, err := f.Stat()
	if err != nil || !os.SameFile(before, held) || !held.Mode().IsRegular() {
		return nil, nil, errors.New("SOURCE_CHANGED")
	}
	first, err := io.ReadAll(f)
	if err != nil {
		return nil, nil, err
	}
	if afterRead != nil {
		afterRead()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, err
	}
	second, err := io.ReadAll(f)
	if err != nil {
		return nil, nil, err
	}
	after, err := os.Lstat(name)
	if err != nil {
		return nil, nil, errors.New("SOURCE_CHANGED")
	}
	resolved, resolveErr := filepath.EvalSymlinks(name)
	if resolveErr != nil || resolved != name || !after.Mode().IsRegular() || !os.SameFile(held, after) || held.Size() != after.Size() || !held.ModTime().Equal(after.ModTime()) || !bytes.Equal(first, second) {
		return nil, nil, errors.New("SOURCE_CHANGED")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := f.Close(); err != nil {
		return nil, nil, err
	}
	return first, after, nil
}

func (o *owner) captureReturned(ctx context.Context, ob Observation, v ac.OperationValue) []ResultSourceReceipt {
	var receipts []ResultSourceReceipt
	cache := map[string]ResultSourceReceipt{}
	for _, identity := range returnedIdentities(v) {
		receipt := ResultSourceReceipt{Version: ResultSourceVersion, OperationID: ob.ID, Method: ob.Method, Phase: "AFTER_RESULT", Encoding: o.out.Scope.Context.PositionEncoding, Identity: identity}
		descriptor, language, reason := returnedAdmission(o.out.Scope, identity)
		if reason != "" {
			receipt.Outcome, receipt.Reason = "REFUSED", reason
		} else if previous, ok := cache[identity.URI]; ok {
			receipt.Outcome, receipt.Reason, receipt.Source = previous.Outcome, previous.Reason, previous.Source
		} else {
			receipt.Outcome = "UNAVAILABLE"
			local, err := nativeReturnedPath(identity.URI)
			if err != nil {
				receipt.Reason = "NON_NATIVE_PATH"
			} else {
				// Check observed aliases before reading bytes, including selected files.
				alias := false
				if info, err := os.Stat(local); err == nil {
					for uri, known := range o.sources {
						if uri == identity.URI {
							continue
						}
						knownPath := filepath.Join(o.out.Scope.Workspace, filepath.FromSlash(known.Path))
						if known.Kind == returnedSourceKind {
							knownPath, _ = nativeReturnedPath(known.URI)
						}
						other, e := os.Stat(knownPath)
						if e == nil && os.SameFile(info, other) {
							alias = true
							break
						}
					}
				}
				if alias {
					receipt.Reason = "SOURCE_ALIAS"
				} else {
					content, _, err := readStableSource(ctx, local, nil)
					if err != nil {
						receipt.Reason = "SOURCE_UNAVAILABLE"
						if ctx.Err() != nil {
							receipt.Reason = "CONTEXT_STOP"
						} else {
							switch err.Error() {
							case "SOURCE_ALIAS", "SOURCE_NOT_REGULAR", "SOURCE_UNREADABLE", "SOURCE_CHANGED":
								receipt.Reason = err.Error()
							}
						}
					} else {
						s := Source{Kind: returnedSourceKind, Path: descriptor, URI: identity.URI, LanguageID: language, Digest: digest(content), Content: content}
						if prior, ok := o.sources[identity.URI]; ok {
							if prior.Digest != s.Digest || prior.LanguageID != s.LanguageID {
								receipt.Reason = "SOURCE_CHANGED"
							} else {
								s = prior
							}
						}
						if receipt.Reason == "" {
							if o.sources == nil {
								o.sources = map[string]Source{}
							}
							if _, ok := o.sources[s.URI]; !ok {
								o.sources[s.URI] = s
								o.out.Sources = append(o.out.Sources, s)
							}
							ref := sourceDescriptor(s)
							receipt.Source = &ref
							receipt.Outcome = "CAPTURED"
						}
					}
				}
			}
			cache[identity.URI] = receipt
		}
		receipts = append(receipts, receipt)
	}
	return receipts
}

func (e Evidence) validateReturnedSources(sourceCheck sourceValidation) error {
	if e.BindingVersion != "" && e.BindingVersion != ResultSourceVersion {
		return errors.New("result-source version")
	}
	if e.Files != nil || len(e.Sources) > 0 || len(e.Observations) > 0 {
		if len(e.Scope.ExplorationRoots) > 0 && e.BindingVersion != ResultSourceVersion {
			return errors.New("exploration requires result-source binding")
		}
		if err := ValidateExplorationPolicy(e.Scope); err != nil {
			return err
		}
	}
	allowed := map[string]censusacquisition.SourceFile{}
	if e.BindingVersion != "" && (len(e.Sources) > 0 || len(e.Observations) > 0) {
		selected, err := censusacquisition.SelectedSourceFiles(e.Scope.Workspace, e.Files, e.Scope.Filters)
		if err != nil {
			return err
		}
		for _, f := range selected {
			allowed[f.URI] = f
		}
	}
	sources := map[string]RetainedSource{}
	for _, s := range e.Sources {
		if s.Kind != "" && s.Kind != returnedSourceKind {
			return errors.New("source descriptor kind")
		}
		if s.Kind != "" && e.BindingVersion == "" {
			return errors.New("returned source in legacy evidence")
		}
		if e.BindingVersion != "" && s.Kind == "" {
			f, ok := allowed[s.URI]
			if !ok || s.Path != f.Path || s.LanguageID != f.LanguageID {
				return errors.New("selected source identity outside selection")
			}
		}
		sources[s.URI] = sourceDescriptor(s)
		if retained, ok := sourceCheck.(referencedSources); ok {
			sources[s.URI] = retained[s.URI]
		}
	}
	referenced := map[string]bool{}
	for _, ob := range e.Observations {
		if e.BindingVersion == "" {
			if len(ob.ReturnedSources) != 0 {
				return errors.New("legacy result receipts")
			}
			continue
		}
		if ob.Phase != "discovery" && ob.Phase != "execution" {
			return errors.New("result-source observation phase")
		}
		if ob.Error == "" {
			var address struct {
				URI          string
				TextDocument lsp.TextDocumentIdentifier
				Item         *lsp.CallHierarchyItem
			}
			if json.Unmarshal(ob.Params, &address) != nil {
				return errors.New("result-source query params")
			}
			uri := address.URI
			if address.TextDocument.URI != "" {
				uri = address.TextDocument.URI
			}
			if address.Item != nil {
				uri = address.Item.URI
			}
			if _, err := queryAdmission(e.Scope, allowed, ob.Phase, uri); err != nil {
				return errors.New("successful query outside source policy: " + err.Error())
			}
			if ob.Method == "source/prepareDocument" {
				if s, ok := sources[uri]; ok && s.Kind == returnedSourceKind && !referenced[uri] {
					return errors.New("explored supply lacks prior returned source receipt")
				}
			}
		}
		var identities []ReturnedIdentity
		if ob.Error == "" && ob.Method != "source/prepareDocument" {
			value, err := ac.DecodeOperationPayload(ob.Method, ob.Result)
			if err != nil {
				return err
			}
			identities = returnedIdentities(value)
		}
		if len(identities) != len(ob.ReturnedSources) {
			return errors.New("result-source receipt coverage")
		}
		for i, r := range ob.ReturnedSources {
			if r.Version != ResultSourceVersion || r.OperationID != ob.ID || r.Method != ob.Method || r.Phase != "AFTER_RESULT" || r.Encoding != e.Scope.Context.PositionEncoding || r.Identity != identities[i] {
				return errors.New("result-source receipt identity")
			}
			descriptor, language, reason := returnedAdmission(e.Scope, r.Identity)
			if reason != "" {
				if r.Outcome != "REFUSED" || r.Reason != reason || r.Source != nil {
					return errors.New("result-source policy refusal")
				}
				continue
			}
			switch r.Outcome {
			case "CAPTURED":
				bound, exists := sources[r.Identity.URI]
				if r.Reason != "" || r.Source == nil || !exists || r.Source.URI != r.Identity.URI || r.Source.LanguageID != language || r.Source.URI != bound.URI || r.Source.LanguageID != bound.LanguageID || r.Source.Object != bound.Object {
					return errors.New("result-source content binding")
				}
				// A later selected supply may change only the storage descriptor,
				// not the earlier receipt or its exact content/language identity.
				if r.Source.Kind != returnedSourceKind && *r.Source != bound {
					return errors.New("result-source descriptor binding")
				}
				if r.Source.Kind == returnedSourceKind {
					if r.Source.Path != descriptor {
						return errors.New("returned absolute descriptor")
					}
				} else {
					relative, err := fileuri.RetainedRelative(e.Scope.Workspace, r.Identity.URI)
					if err != nil || r.Source.Path != relative {
						return errors.New("selected source descriptor")
					}
				}
				referenced[r.Source.URI] = true
			case "UNAVAILABLE":
				if r.Source != nil {
					return errors.New("unavailable source binding")
				}
				switch r.Reason {
				case "SOURCE_UNAVAILABLE", "SOURCE_ALIAS", "SOURCE_NOT_REGULAR", "SOURCE_UNREADABLE", "SOURCE_CHANGED", "CONTEXT_STOP", "NON_NATIVE_PATH":
				default:
					return errors.New("unavailable source reason")
				}
			default:
				return errors.New("result-source outcome")
			}
		}
	}
	for _, s := range e.Sources {
		if s.Kind == returnedSourceKind && !referenced[s.URI] {
			return errors.New("unattached returned source")
		}
	}
	return nil
}
