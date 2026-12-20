//go:build darwin || linux

package applicationinventory

// Retained creation claims with positive windows keep their historical meaning.
// Fresh metadata enumeration admits only zero and stores no product deadline.
func creationDeadlineValid(h durableInventoryHead) bool {
	c := h.Creation.Config
	if c.Enumeration != nil && c.OperationWindow == 0 {
		return h.Deadline == 0
	}
	return h.Deadline > h.Issued && h.Deadline-h.Issued <= int64(c.OperationWindow)
}
