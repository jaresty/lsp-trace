package describerequest

import (
	"errors"
	"unicode/utf8"
)

// Group is a semantic grouping proposal over exact eligible description IDs.
// Membership confers no semantic authority and need not cover every eligible ID.
type Group struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Reason  string   `json:"reason"`
	Members []string `json:"members"`
}

var ErrGroupMembership = errors.New("group membership refused")

// ValidateGroupMembership applies the bounded catalog membership contract.
func ValidateGroupMembership(groups []Group, eligible map[string]bool) error {
	return validateGroupMembership(groups, eligible, true)
}

// ValidateGroupMembershipUnbounded retains exact membership and UTF-8 validation
// without imposing presentation or answer-size quotas.
func ValidateGroupMembershipUnbounded(groups []Group, eligible map[string]bool) error {
	return validateGroupMembership(groups, eligible, false)
}

func validateGroupMembership(groups []Group, eligible map[string]bool, bounded bool) error {
	if groups == nil || bounded && len(groups) > 100 {
		return ErrGroupMembership
	}
	ids, members := map[string]bool{}, map[string]bool{}
	for _, g := range groups {
		if len(g.ID) == 0 || ids[g.ID] || len(g.Label) == 0 || len(g.Reason) == 0 || len(g.Members) == 0 || !utf8.ValidString(g.ID) || !utf8.ValidString(g.Label) || !utf8.ValidString(g.Reason) || bounded && (len(g.ID) > 256 || len(g.Label) > 4096 || len(g.Reason) > 4096 || len(g.Members) > 100) {
			return ErrGroupMembership
		}
		ids[g.ID] = true
		for _, m := range g.Members {
			if !eligible[m] || members[m] {
				return ErrGroupMembership
			}
			members[m] = true
		}
	}
	return nil
}
