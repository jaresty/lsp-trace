package provider

import (
	json "encoding/json"
	errors "errors"
	reflect "reflect"
)

// Strings detach the observations from caller-owned slices and pointers. This
// small invocation binding is neither a native seal nor new execution authority.
// Root containment/normalization remains owned by source.DiscoverContext via
// EnumerateWorkspaceContext (Abs/Clean/Rel, not string-prefix membership).
// Files is its actual full returned denominator, not a later selection replay.
type invocationBinding struct{ scope, files, request string }

func cloneScope(s Scope) Scope {
	s.LanguagePolicy = s.LanguagePolicy.Clone()
	s.Roots = append([]string(nil), s.Roots...)
	s.ExplorationRoots = append([]string(nil), s.ExplorationRoots...)
	s.PrunedDirectories = append([]string(nil), s.PrunedDirectories...)
	s.Filters.Includes = append([]string(nil), s.Filters.Includes...)
	s.Filters.Excludes = append([]string(nil), s.Filters.Excludes...)
	if s.Limits.MaxRequests != nil {
		n := *s.Limits.MaxRequests
		s.Limits.MaxRequests = &n
	}
	return s
}

func (e Evidence) validateInvocation() error {
	if e.invocation == nil {
		return errors.New("original in-memory invocation required")
	}
	for _, p := range []struct {
		value    any
		observed string
	}{{e.Scope, e.invocation.scope}, {e.Files, e.invocation.files}, {e.Execution.Request, e.invocation.request}} {
		raw, err := json.Marshal(p.value)
		if err != nil {
			return err
		}
		if p.observed == "" || string(raw) != p.observed {
			return errors.New("invocation scope, enumeration or request mismatch")
		}
	}
	if !reflect.DeepEqual(e.Scope.Limits, e.Execution.Request.Limits) {
		return errors.New("execution settings mismatch")
	}
	if e.Discovery.Workspace != e.Scope.Workspace || e.Discovery.Session.SessionID != e.Scope.Context.SessionID || e.Discovery.Session.Generation != e.Scope.Context.Generation {
		return errors.New("discovery invocation mismatch")
	}
	return nil
}
