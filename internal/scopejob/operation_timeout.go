package scopejob

import "time"

// historicalOperationDeadline reconstructs retained claim meaning only. Fresh
// enumeration rejects product timeouts and runs under its caller context.
func historicalOperationDeadline(start time.Time, timeout time.Duration) (time.Time, error) {
	if timeout < 0 {
		return time.Time{}, ErrInvalid
	}
	if timeout == 0 {
		return time.Time{}, nil
	}
	end := start.Add(timeout)
	if !end.After(start) || end.Sub(start) != timeout {
		return time.Time{}, ErrInvalid
	}
	if _, err := end.MarshalJSON(); err != nil {
		return time.Time{}, ErrInvalid
	}
	return end, nil
}
