package inventorysuccessor

// RangePreclaimRefusal describes a rejected check before a durable range claim.
// It is diagnostic only; it does not establish whether a range can be retried.
type RangePreclaimRefusal struct {
	Cause         error  `json:"-"`
	Reason        string `json:"reason"`
	ComputedBytes uint64 `json:"computed_bytes,omitempty"`
	LimitBytes    uint64 `json:"limit_bytes,omitempty"`
}

func (r *RangePreclaimRefusal) Error() string { return r.Cause.Error() }
func (r *RangePreclaimRefusal) Unwrap() error { return r.Cause }
