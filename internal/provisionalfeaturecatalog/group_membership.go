package provisionalfeaturecatalog

import "lsp-trace/internal/describerequest"

// ValidateGroupMembership translates the shared bounded contract's refusal at
// the catalog boundary. Membership confers no semantic authority.
func ValidateGroupMembership(groups []NativeGroupV3, eligible map[string]bool) error {
	if describerequest.ValidateGroupMembership(groups, eligible) != nil {
		return ErrNativeCatalogV3
	}
	return nil
}

// ValidateGroupMembershipUnbounded translates the shared unbounded contract's
// refusal without imposing presentation or answer-size quotas.
func ValidateGroupMembershipUnbounded(groups []NativeGroupV3, eligible map[string]bool) error {
	if describerequest.ValidateGroupMembershipUnbounded(groups, eligible) != nil {
		return ErrNativeCatalogV3
	}
	return nil
}
