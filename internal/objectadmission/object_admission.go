package objectadmission

import ()

// ObjectAdmitter reserves one logical-object admission before invoking fn.
// Implementations commit the admission only when fn returns nil and otherwise
// roll the reservation back. The callback must run without owner locks held.
type ObjectAdmitter interface {
	WithObjectAdmission(func() error) error
}
