package inventorysuccessor

import (
	"testing"
	"time"
)

// Metadata admission supplies no timer. The later native boundary may restrict
// verification, but must never extend or clear an existing restriction.
func TestMetadataHandoffNativeRestrictionDoesNotRenew(t *testing.T) {
	p := PendingIndexedFolder(nil, "", nil, &FolderMembershipIndex{stream: true}, time.Time{})
	if !p.claimDeadline.IsZero() {
		t.Fatal("metadata handoff invented a timer")
	}
	expired := time.Now().Add(-time.Second)
	p.RestrictVerificationDeadline(expired)
	if !p.claimDeadline.Equal(expired) {
		t.Fatal("native restriction lost")
	}
	p.RestrictVerificationDeadline(time.Now().Add(time.Hour))
	p.RestrictVerificationDeadline(time.Time{})
	if !p.claimDeadline.Equal(expired) {
		t.Fatal("native restriction renewed")
	}
}
