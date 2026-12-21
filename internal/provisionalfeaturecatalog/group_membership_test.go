package provisionalfeaturecatalog

import (
	"errors"
	"strings"
	"testing"

	"lsp-trace/internal/describerequest"
)

func TestGroupMembershipCatalogBoundary(t *testing.T) {
	// Assignment in both directions pins the alias rather than a second wire DTO.
	var group NativeGroupV3 = describerequest.Group{ID: "g", Label: "l", Reason: "r", Members: []string{"a"}}
	var _ describerequest.Group = group
	for _, tc := range []struct {
		name               string
		groups             []NativeGroupV3
		bounded, unbounded bool
	}{
		{"nil", nil, false, false},
		{"empty", []NativeGroupV3{}, true, true},
		{"valid", []NativeGroupV3{group}, true, true},
		{"unknown", []NativeGroupV3{{ID: "g", Label: "l", Reason: "r", Members: []string{"unknown"}}}, false, false},
		{"oversize", []NativeGroupV3{{ID: "g", Label: "l", Reason: strings.Repeat("x", 4097), Members: []string{"a"}}}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, check := range []struct {
				validate func([]NativeGroupV3, map[string]bool) error
				valid    bool
			}{{ValidateGroupMembership, tc.bounded}, {ValidateGroupMembershipUnbounded, tc.unbounded}} {
				err := check.validate(tc.groups, map[string]bool{"a": true})
				if check.valid {
					if err != nil {
						t.Fatal(err)
					}
				} else if err != ErrNativeCatalogV3 || !errors.Is(err, ErrNativeCatalogV3) || errors.Is(err, describerequest.ErrGroupMembership) {
					t.Fatalf("catalog sentinel not preserved: %v", err)
				}
			}
		})
	}
}
