//go:build darwin || linux

package main

import (
	"errors"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/scopejob"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Only the user file supplies launch fields. Project associations stay useful
// without ever resolving a project environment reference or command.
func censusTrustedSelection(workspace string) ([]ai.OrdinaryLanguageRoute, *scopejob.SelectionPolicy, error) {
	return censusTrustedRoutes(workspace, "")
}

func censusTrustedRoutes(workspace, selected string) ([]ai.OrdinaryLanguageRoute, *scopejob.SelectionPolicy, error) {
	bad := ordinaryProfileErrorV1()
	project, _, err := readOrdinaryProfileV1(filepath.Join(workspace, ".lsp-trace.toml"), 32768, parseOrdinaryProfileV1)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range project.Profiles {
		if p.Command != nil || p.Args != nil || p.Environment != nil {
			return nil, nil, errors.New("workspace launch fields are not authorized for ordinary acquisition")
		}
	}
	path, err := userProfileConfigPath()
	if err != nil || !filepath.IsAbs(path) {
		return nil, nil, bad
	}
	f, _, err := readOrdinaryProfileV1(path, 32768, parseOrdinaryProfileV1)
	if err != nil {
		return nil, nil, err
	}
	if len(f.Profiles) > 32 {
		return nil, nil, bad
	}
	if selected != "" {
		p, ok := f.Profiles[selected]
		if !ok {
			return nil, nil, bad
		}
		if p.Environment != nil && len(*p.Environment) != 0 {
			return nil, nil, bad
		}
		f.Profiles = map[string]serverProfile{selected: p}
	}
	if len(f.Profiles) == 0 {
		if len(project.Profiles) > 0 {
			return nil, nil, bad
		}
		return nil, nil, nil
	}
	var routes []ai.OrdinaryLanguageRoute
	languages := map[string]bool{}
	for name, p := range f.Profiles {
		if name == "gopls" && p.LanguageIDs == nil {
			ids := []string{"go"}
			p.LanguageIDs = &ids
		}
		// Compare against effective trusted IDs: an omitted gopls declaration
		// already means Go and is not a slot for a workspace override.
		if selected != "" {
			if ids := project.Profiles[name].LanguageIDs; ids != nil {
				if p.LanguageIDs != nil && !slices.Equal(*p.LanguageIDs, *ids) {
					return nil, nil, bad
				}
				p.LanguageIDs = ids
			}
		}
		if !ordinaryProfileShapeV1(p) || p.Command == nil || !filepath.IsAbs(*p.Command) || p.LanguageIDs == nil {
			return nil, nil, bad
		}
		if _, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: workspace, Profile: name, EnvironmentReference: "cli"}); err != nil {
			return nil, nil, bad
		}
		policy, err := scopejob.FreezeSelection(*p.LanguageIDs, nil)
		if err != nil {
			return nil, nil, bad
		}
		r := ai.OrdinaryLanguageRoute{Provider: ai.OrdinaryProviderRoute{Name: name, Executable: *p.Command, IsolatedEnvironment: true}, Languages: policy.LanguageIDs}
		if p.Args != nil {
			r.Provider.Args = *p.Args
		}
		if p.Environment != nil {
			for _, d := range *p.Environment {
				if !validCensusEnvironmentReference(d) {
					return nil, nil, bad
				}
			}
			r.Provider.Environment = *p.Environment
		}
		routes = append(routes, r)
		for _, id := range policy.LanguageIDs {
			languages[id] = true
		}
	}
	sort.Slice(routes, func(i, j int) bool { return routes[i].Provider.Name < routes[j].Provider.Name })
	var ids []string
	for id := range languages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	policy, err := scopejob.FreezeSelection(ids, project.FileAssociations)
	return routes, policy, err
}
func validCensusEnvironmentReference(s string) bool {
	key, ref, ok := strings.Cut(s, "=")
	return environmentName.MatchString(key) && (!ok || ref == key || exactEnvironmentReference.MatchString(ref))
}
