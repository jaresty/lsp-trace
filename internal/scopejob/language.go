package scopejob

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// LanguagePolicy freezes explicit-profile eligibility and associations. Nil keeps
// legacy extension-only behavior; DefaultLanguage is never a per-file fallback.
type LanguagePolicy struct {
	Defaults  SelectionPolicy `json:"defaults"`
	Overrides []Association   `json:"overrides"`
}

func FreezeLanguagePolicy(ids []string, overrides map[string]string) (*LanguagePolicy, error) {
	if _, err := FreezeSelection(ids, overrides); err != nil {
		return nil, err
	}
	defaults, err := FreezeSelection(ids, nil)
	if err != nil {
		return nil, err
	}
	p := &LanguagePolicy{Defaults: *defaults}
	for pattern, id := range overrides {
		p.Overrides = append(p.Overrides, Association{pattern, id})
	}
	slices.SortFunc(p.Overrides, func(a, b Association) int { return strings.Compare(a.Pattern, b.Pattern) })
	return p, nil
}
func (p *LanguagePolicy) Validate() error {
	if p == nil || !p.Defaults.valid() || len(p.Overrides) > MaxAssociations {
		return ErrInvalid
	}
	for i, a := range p.Overrides {
		if !validAssociationPattern(a.Pattern) || !ValidLanguageID(a.Language) || i > 0 && a.Pattern <= p.Overrides[i-1].Pattern {
			return ErrInvalid
		}
	}
	return nil
}
func (p *LanguagePolicy) Clone() *LanguagePolicy {
	if p == nil {
		return nil
	}
	c := *p
	c.Defaults.LanguageIDs = slices.Clone(p.Defaults.LanguageIDs)
	c.Defaults.Associations = slices.Clone(p.Defaults.Associations)
	c.Overrides = slices.Clone(p.Overrides)
	return &c
}
func (p *LanguagePolicy) Resolve(file string) (id string, eligible bool, err error) {
	if err = p.Validate(); err != nil {
		return "", false, err
	}
	if file == "" || path.IsAbs(file) || path.Clean(file) != file || strings.ContainsAny(file, "\\\x00") || file == ".." || strings.HasPrefix(file, "../") {
		return "", false, ErrInvalid
	}
	match := func(rules []Association, candidate string) (string, error) {
		id := ""
		for _, a := range rules {
			name := candidate
			if !strings.Contains(a.Pattern, "/") {
				name = path.Base(candidate)
			}
			ok, _ := path.Match(a.Pattern, name)
			if ok {
				if id != "" && id != a.Language {
					return "", fmt.Errorf("ambiguous language associations for %q", file)
				}
				id = a.Language
			}
		}
		return id, nil
	}
	id, err = match(p.Overrides, file)
	if err != nil {
		return "", false, err
	}
	if id == "" {
		id, err = match(p.Defaults.Associations, strings.ToLower(file))
	}
	return id, id != "" && slices.Contains(p.Defaults.LanguageIDs, id), err
}
