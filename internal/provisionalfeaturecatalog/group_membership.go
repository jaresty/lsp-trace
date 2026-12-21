package provisionalfeaturecatalog

import "unicode/utf8"

// ValidateGroupMembership is the data-only membership invariant shared by the
// native catalog and common inventory API. It confers no semantic authority.
func ValidateGroupMembership(groups []NativeGroupV3, eligible map[string]bool) error {
	return validateGroupMembership(groups, eligible, true)
}

// ValidateGroupMembershipUnbounded retains exact membership and UTF-8 validation
// without imposing presentation or answer-size quotas.
func ValidateGroupMembershipUnbounded(groups []NativeGroupV3, eligible map[string]bool) error {
	return validateGroupMembership(groups, eligible, false)
}
func validateGroupMembership(groups []NativeGroupV3, eligible map[string]bool, bounded bool) error {
	if groups == nil || bounded && len(groups) > 100 {
		return ErrNativeCatalogV3
	}
	ids, members := map[string]bool{}, map[string]bool{}
	for _, g := range groups {
		if len(g.ID) == 0 || ids[g.ID] || len(g.Label) == 0 || len(g.Reason) == 0 || len(g.Members) == 0 || !utf8.ValidString(g.ID) || !utf8.ValidString(g.Label) || !utf8.ValidString(g.Reason) || bounded && (len(g.ID) > 256 || len(g.Label) > 4096 || len(g.Reason) > 4096 || len(g.Members) > 100) {
			return ErrNativeCatalogV3
		}
		ids[g.ID] = true
		for _, m := range g.Members {
			if !eligible[m] || members[m] {
				return ErrNativeCatalogV3
			}
			members[m] = true
		}
	}
	return nil
}
