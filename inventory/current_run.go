package inventory

import ()

// CurrentRun returns the saved identity of this already-admitted owner. It does
// not start acquisition or authorize another snapshot. Directory-oriented CLI
// read uses it when recovering an unknown/ambiguous startup output.
func (o *Owner) CurrentRun() RunID {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.state.Run
}
